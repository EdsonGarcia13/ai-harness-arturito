package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDistributedKafkaTopologyImpact(t *testing.T) {
	dir := t.TempDir()
	scope := strings.Repeat("c", 32)
	for _, d := range []string{filepath.Join(dir, "vault"), filepath.Join(dir, "memory", scope, "approved"), filepath.Join(dir, "orders-repo")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	srcFile := filepath.Join(dir, "orders-repo", "outbox.go")
	put(t, srcFile, "package orders\n// outbox relay")
	topJSON := `{
  "services": {
    "gateway": {
      "owner": "Edge",
      "migration_state": "legacy_sync",
      "sync_calls": [
        {"target": "orders", "protocol": "http", "endpoint": "POST /v1/orders", "migration_state": "active"}
      ]
    },
    "orders": {
      "owner": "Checkout",
      "repo": "orders",
      "language": "java",
      "migration_state": "dual_write",
      "sync_calls": [
        {"target": "payments", "protocol": "http", "endpoint": "POST /v1/charge", "migration_state": "migrating", "replaced_by_event": "OrderPlaced.v1"}
      ],
      "produces": [
        {"topic": "orders.events.v1", "event": "OrderPlaced.v1", "schema": "schemas/OrderPlaced.v1.avsc", "partition_key": "order_id", "outbox": true, "delivery": "at_least_once"}
      ],
      "rules": ["orders.v1.outbox"],
      "external_refs": ["JIRA-101"]
    },
    "payments": {
      "owner": "Transactions",
      "migration_state": "shadow_consume",
      "sync_calls": [
        {"target": "ledger", "protocol": "grpc", "endpoint": "PostEntry"}
      ],
      "consumes": [
        {"topic": "orders.events.v1", "event": "OrderPlaced.v1", "consumer_group": "payments-orders-cg", "idempotency_key": "event_id", "dlq": "payments.orders.dlq", "ordering": "per_order_id"}
      ]
    },
    "notifications": {
      "owner": "Comms",
      "consumes": [
        {"topic": "orders.events.v1", "event": "OrderPlaced.v1", "consumer_group": "comms-cg"}
      ]
    },
    "ledger": {
      "owner": "Accounting"
    }
  }
}`
	put(t, filepath.Join(dir, "topology.json"), topJSON)
	profilePath := filepath.Join(dir, "pilot.profile.json")
	put(t, profilePath, `{"vault":"vault","model":"none","memory":"`+scope+`","topology":"topology.json","repos":[{"name":"orders","path":"orders-repo"}]}`)

	if _, err := AddRule(profilePath, AddRuleInput{
		Key:          "orders.v1.outbox",
		Fact:         "Publish OrderPlaced.v1 only through transactional outbox",
		Source:       "outbox.go",
		Repo:         "orders",
		ExternalRefs: []string{"ADR-12"},
	}); err != nil {
		t.Fatal(err)
	}

	p, err := OpenProject(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	// 1. Service impact: upstream callers, downstream BFS, produced event consumers, observed rule warning.
	svc, err := p.Impact(ImpactInput{Target: "orders"})
	if err != nil {
		t.Fatal(err)
	}
	if svc.Kind != "service" || svc.Owner != "Checkout" || len(svc.SyncUpstream) != 1 || svc.SyncUpstream[0].Service != "gateway" {
		t.Fatal("unexpected upstream:", svc)
	}
	if len(svc.SyncDownstream) != 2 || svc.SyncDownstream[0].Path[1] != "payments" || svc.SyncDownstream[1].Path[2] != "ledger" {
		t.Fatal("unexpected downstream:", svc.SyncDownstream)
	}
	if len(svc.Produces) != 1 || len(svc.Produces[0].Consumers) != 2 {
		t.Fatal("unexpected consumers on produced event:", svc.Produces)
	}
	if len(svc.Rules) != 1 || svc.Rules[0].State != "observed" || !svc.Rules[0].NeedsTest {
		t.Fatal("unexpected linked rule:", svc.Rules)
	}
	if len(svc.Warnings) == 0 || !strings.Contains(strings.Join(svc.Warnings, " "), "characterization test") {
		t.Fatal("expected observed-rule warning:", svc.Warnings)
	}

	// 2. Event version impact: exact producers, consumers, replaced sync calls, and missing idempotency/DLQ warnings on notifications.
	ev, err := p.Impact(ImpactInput{Target: "OrderPlaced.v1"})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != "event" || len(ev.Producers) != 1 || len(ev.Consumers) != 2 || len(ev.ReplacedSyncCalls) != 1 {
		t.Fatal("unexpected event impact:", ev)
	}
	joined := strings.Join(ev.Warnings, " | ")
	if !strings.Contains(joined, "idempotency_key") || !strings.Contains(joined, "DLQ") {
		t.Fatal("expected missing idempotency/DLQ warnings:", ev.Warnings)
	}

	// 3. Topic impact.
	topic, err := p.Impact(ImpactInput{Target: "orders.events.v1"})
	if err != nil || topic.Kind != "topic" || len(topic.Producers) != 1 || len(topic.Consumers) != 2 {
		t.Fatal("unexpected topic impact:", topic, err)
	}

	// 4. Never silently substitute another version.
	if _, err := p.Impact(ImpactInput{Target: "OrderPlaced.v2"}); err == nil {
		t.Fatal("expected error for missing event version")
	}
}
