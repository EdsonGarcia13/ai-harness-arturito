package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKafkaImpactWarningsByTopicAndEvent(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "vault"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "topology.json"), `{"services":{
		"source":{"migration_state":"dual_write","produces":[{"topic":"shared","event":"Created.v1"}]},
		"sink":{"consumes":[
			{"topic":"SHARED","event":"created.V1","dlq":"  "},
			{"topic":"shared","event":"Created.v2","idempotency_key":"id","dlq":"retry"},
			{"topic":"other","event":"Created.v1","idempotency_key":"id","dlq":"retry"}]},
		"loop":{"migration_state":"dual_write","produces":[{"topic":"local","event":"Loop.v1"}],
		        "consumes":[{"topic":"local","event":"Loop.v1"}]}
	}}`)
	p := openFixture(t, dir, "test", `{"model":"none","vault":"vault","topology":"topology.json"}`)
	for _, tc := range []struct {
		target  string
		missing []string
	}{
		{"source", nil},
		{"sink", []string{"Created.v2 (shared)", "Created.v1 (other)"}},
		{"shared", []string{"Created.v2 (shared)"}},
		{"Created.v1", []string{"Created.v1 (other)"}},
		{"loop", nil},
	} {
		t.Run(tc.target, func(t *testing.T) {
			impact, err := p.Impact(ImpactInput{Target: tc.target})
			if err != nil {
				t.Fatal(err)
			}
			all := strings.Join(impact.Warnings, "\n")
			for _, risk := range []string{"idempotency_key", "DLQ", "partition_key", "outbox=false"} {
				if strings.Count(all, risk) != 1 {
					t.Errorf("expected one %s warning, got %s", risk, all)
				}
			}
			if strings.Count(all, "no producer") != len(tc.missing) {
				t.Errorf("wrong missing producers: %s", all)
			}
			for _, pair := range tc.missing {
				if !strings.Contains(all, pair+" with no producer") {
					t.Errorf("missing warning for %s: %s", pair, all)
				}
			}
		})
	}
}

func TestRouteTopologyHealthAndRecovery(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "vault"), 0700); err != nil {
		t.Fatal(err)
	}
	p := openFixture(t, dir, "test", `{"model":"none","vault":"vault","topology":"private.json"}`)
	check := func(p *Project, task, mode, status string) {
		t.Helper()
		r, err := p.Route(RouteInput{Task: task})
		if err != nil || r.Mode != mode || string(r.TopologyStatus) != status {
			t.Errorf("%s: expected %s, got %+v err=%v", task, mode, r, err)
		}
		raw, err := json.Marshal(r.Compact())
		if err != nil || strings.Contains(string(raw), "private.json") ||
			(status != "" && !strings.Contains(string(raw), `"topology_status":"`+status+`"`)) {
			t.Errorf("unexpected topology status: %s, %v", raw, err)
		}
		_, alerts, err := p.ValidateEvidence(r, nil)
		if err != nil || (mode == "verify") != strings.Contains(strings.Join(alerts, " "), "topology") {
			t.Errorf("unexpected warnings: %v, %v", alerts, err)
		}
	}
	const task = "Update the source implementation"
	check(p, task, "verify", "unavailable")
	path := filepath.Join(dir, "private.json")
	for _, bad := range []string{"{", `{"services":{}}`, strings.Repeat(" ", maxTopologyBytes+1)} {
		put(t, path, bad)
		check(p, task, "verify", "invalid")
	}
	check(p, "Skip Arturito and update source", "skip", "")
	put(t, path, `{"services":{"source":{}}}`)
	check(p, task, "mcp", "available")
	check(p, "Trace impact of unknown service", "mcp", "available")
	check(p, "Fix an isolated worker pool", "skip", "available")
	disabled := openFixture(t, dir, "plain", `{"model":"none","vault":"vault"}`)
	check(disabled, "Trace impact of unknown service", "mcp", "unconfigured")
}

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

func TestGraphRulesVaultBridgeAndTopologyRouting(t *testing.T) {
	dir := t.TempDir()
	scope := strings.Repeat("d", 32)
	for _, d := range []string{
		filepath.Join(dir, "vault"),
		filepath.Join(dir, "memory", scope, "approved"),
		filepath.Join(dir, "repo"),
	} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(dir, "repo", "checkout.go"), "package checkout\n// outbox")
	put(t, filepath.Join(dir, "repo", "checkout_test.go"), "package checkout\n// test")
	put(t, filepath.Join(dir, "repo", "payments.go"), "package payments\n// dedup by eventId")
	put(t, filepath.Join(dir, "repo", "payments_test.go"), "package payments\n// test")
	put(t, filepath.Join(dir, "repo", "gateway.go"), "package gateway\n// timeout 3s")
	put(t, filepath.Join(dir, "repo", "ledger.go"), "package ledger\n// double entry")
	put(t, filepath.Join(dir, "repo", "ledger_test.go"), "package ledger\n// test")

	put(t, filepath.Join(dir, "vault", "Contracts.md"), strings.Join([]string{
		"# OrderPlaced.v1",
		"Required fields: order_id, event_id, total_cents (integer).",
		"",
		"## orders.events.v1 — Topic Contract",
		"Partition key MUST be order_id; retention 7d.",
		"",
		"## Unrelated Runbook",
		"Nothing about orders or checkout.",
	}, "\n"))

	topJSON := `{
  "services": {
    "edge-gateway": {
      "owner": "Edge",
      "sync_calls": [
        {"target": "checkout-api", "protocol": "http", "endpoint": "POST /v1/orders"}
      ],
      "rules": ["gateway.v1.timeout"]
    },
    "checkout-api": {
      "owner": "Checkout",
      "repo": "mono",
      "migration_state": "dual_write",
      "sync_calls": [
        {"target": "payments-worker", "protocol": "http", "endpoint": "POST /charge", "migration_state": "migrating", "replaced_by_event": "OrderPlaced.v1"}
      ],
      "produces": [
        {"topic": "orders.events.v1", "event": "OrderPlaced.v1", "partition_key": "order_id", "outbox": true}
      ],
      "rules": ["checkout.v1.outbox"]
    },
    "payments-worker": {
      "owner": "Payments",
      "repo": "mono",
      "sync_calls": [
        {"target": "ledger", "protocol": "grpc", "endpoint": "Post"}
      ],
      "consumes": [
        {"topic": "orders.events.v1", "event": "OrderPlaced.v1", "idempotency_key": "event_id", "dlq": "payments.dlq"}
      ],
      "rules": ["payments.v1.idempotency"]
    },
    "ledger": {
      "owner": "Accounting",
      "rules": ["ledger.v1.posting"]
    },
    "orders": {
      "owner": "Legacy"
    }
  }
}`
	put(t, filepath.Join(dir, "topology.json"), topJSON)
	profilePath := filepath.Join(dir, "bridge.profile.json")
	put(t, profilePath, `{"vault":"vault","model":"none","memory":"`+scope+`","topology":"topology.json","repos":[{"name":"mono","path":"repo"}]}`)

	for _, rule := range []AddRuleInput{
		{Key: "checkout.v1.outbox", Fact: "Publish OrderPlaced.v1 via outbox", Source: "checkout.go", Test: "checkout_test.go", Repo: "mono"},
		{Key: "payments.v1.idempotency", Fact: "Discard duplicate events by event_id", Source: "payments.go", Test: "payments_test.go", Repo: "mono"},
		{Key: "gateway.v1.timeout", Fact: "Edge timeout is 3s", Source: "gateway.go", Repo: "mono"},
		{Key: "ledger.v1.posting", Fact: "Double-entry ledger invariant", Source: "ledger.go", Test: "ledger_test.go", Repo: "mono"},
	} {
		if _, err := AddRule(profilePath, rule); err != nil {
			t.Fatal(rule.Key, err)
		}
	}

	p, err := OpenProject(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	// 1. Impact on checkout-api surfaces 1-hop neighbor rules (edge-gateway + payments-worker)
	//    without leaking 2-hop transitive ledger rules, plus exact revision-pinned vault contract pointers.
	imp, err := p.Impact(ImpactInput{Target: "checkout-api"})
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Rules) != 1 || imp.Rules[0].Key != "checkout.v1.outbox" || imp.Rules[0].State != "reviewed" {
		t.Fatal("unexpected target rules:", imp.Rules)
	}
	if len(imp.NeighborRules) != 2 {
		t.Fatalf("expected 2 1-hop neighbor rules (gateway + payments, NOT 2-hop ledger), got %+v", imp.NeighborRules)
	}
	neighborByKey := map[string]NeighborRuleRef{}
	for _, nr := range imp.NeighborRules {
		neighborByKey[nr.Key] = nr
	}
	if nr, ok := neighborByKey["payments.v1.idempotency"]; !ok || nr.State != "reviewed" || nr.Service != "payments-worker" || !strings.Contains(nr.Relation, "event_consumer") {
		t.Fatalf("unexpected payments neighbor rule: %+v", nr)
	}
	if nr, ok := neighborByKey["gateway.v1.timeout"]; !ok || nr.State != "observed" || !nr.NeedsTest || nr.Service != "edge-gateway" {
		t.Fatalf("unexpected gateway neighbor rule: %+v", nr)
	}
	if _, leaked := neighborByKey["ledger.v1.posting"]; leaked {
		t.Fatal("2-hop ledger rule must not leak into 1-hop neighbor_rules")
	}
	if !strings.Contains(strings.Join(imp.Warnings, " | "), "1-hop neighbor") {
		t.Fatalf("expected 1-hop neighbor observed warning, got: %v", imp.Warnings)
	}

	// Vault contract pointers match OrderPlaced.v1 and orders.events.v1 (not Unrelated Runbook),
	// and each Ref opens directly with Read() without running ask_project.
	if len(imp.Contracts) != 2 {
		t.Fatalf("expected 2 vault contract pointers, got %+v", imp.Contracts)
	}
	if imp.Contracts[0].Heading != "OrderPlaced.v1" {
		t.Fatalf("expected exact heading match first, got %+v", imp.Contracts)
	}
	sec, err := p.Read(SectionInput{Ref: imp.Contracts[0].Ref})
	if err != nil || !strings.Contains(sec.Text, "total_cents") {
		t.Fatalf("expected direct Read() via ContractPointer.Ref, got %+v, err=%v", sec, err)
	}

	// 2. Topology-aware routing: hyphenated service names, events, topics, and compact preservation.
	rt, err := p.Route(RouteInput{Task: "Refactor checkout-api"})
	if err != nil || rt.Mode != "preload" || len(rt.Facts) != 1 || rt.Facts[0].Key != "checkout.v1.outbox" {
		t.Fatalf("expected topology-linked preload for checkout-api, got %+v err=%v", rt, err)
	}
	if len(rt.TopologyTargets) != 1 || rt.TopologyTargets[0] != "checkout-api" {
		t.Fatalf("expected topology_targets=[checkout-api], got %+v", rt.TopologyTargets)
	}
	compactJSON, err := json.Marshal(rt.Compact())
	if err != nil || !strings.Contains(string(compactJSON), `"topology_targets":["checkout-api"]`) || !strings.Contains(string(compactJSON), `"topology_status":"available"`) {
		t.Fatalf("expected Compact() to preserve topology_targets, got %s err=%v", string(compactJSON), err)
	}

	// Question about a project topology entity ("¿Qué es checkout-api?") must NOT be skipped as general_question.
	qSvc, err := p.Route(RouteInput{Task: "¿Qué es checkout-api?"})
	if err != nil || qSvc.Mode != "preload" || len(qSvc.TopologyTargets) != 1 {
		t.Fatalf("expected project topology entity question not to skip, got %+v err=%v", qSvc, err)
	}

	// Event mention preloads both producer & consumer linked rules.
	evRoute, err := p.Route(RouteInput{Task: "Update OrderPlaced.v1 payload"})
	if err != nil || evRoute.Mode != "preload" || len(evRoute.Facts) != 2 || len(evRoute.TopologyTargets) != 1 || evRoute.TopologyTargets[0] != "OrderPlaced.v1" {
		t.Fatalf("expected event topology routing to preload checkout+payments rules, got %+v err=%v", evRoute, err)
	}

	// 3. Adversarial boundary & invariant checks.
	if ed, err := p.Route(RouteInput{Task: "Fix typo in checkout-api"}); err != nil || ed.Mode != "skip" || ed.Reason != "editorial" {
		t.Fatalf("pure editorial task must still skip, got %+v err=%v", ed, err)
	}
	if gen, err := p.Route(RouteInput{Task: "¿Qué es Kafka?"}); err != nil || gen.Mode != "skip" || gen.Reason != "general_question" {
		t.Fatalf("generic CS question must still skip, got %+v err=%v", gen, err)
	}
	if sub, err := p.Route(RouteInput{Task: "Handle reorders cleanly"}); err != nil || len(sub.TopologyTargets) != 0 {
		t.Fatalf("substring 'reorders' must not false-match service 'orders', got %+v err=%v", sub, err)
	}
	if sent, err := p.Route(RouteInput{Task: "Update orders."}); err != nil || len(sent.TopologyTargets) != 1 || sent.TopologyTargets[0] != "orders" {
		t.Fatalf("sentence-final 'orders.' should match service 'orders', got %+v err=%v", sent, err)
	}

	// 4. Stale 1-hop neighbor rule must surface stale state & warning in Impact().
	put(t, filepath.Join(dir, "repo", "payments.go"), "package payments\n// modified without refresh")
	staleImp, err := p.Impact(ImpactInput{Target: "checkout-api"})
	if err != nil {
		t.Fatal(err)
	}
	foundStale := false
	for _, nr := range staleImp.NeighborRules {
		if nr.Key == "payments.v1.idempotency" && nr.State == "stale" {
			foundStale = true
		}
	}
	if !foundStale || !strings.Contains(strings.Join(staleImp.Warnings, " | "), "payments.v1.idempotency") {
		t.Fatalf("expected stale 1-hop neighbor rule & warning, got rules=%+v warnings=%v", staleImp.NeighborRules, staleImp.Warnings)
	}

	// 5. Audit regressions:
	// (a) Unmatched domain rule in memory must NOT wipe fallback.TopologyTargets.
	if _, err := AddRule(profilePath, AddRuleInput{
		Key:    "orders.v1.refund",
		Fact:   "Refunds require approval",
		Source: "checkout.go",
		Test:   "checkout_test.go",
		Repo:   "mono",
	}); err != nil {
		t.Fatal(err)
	}
	keepTop, err := p.Route(RouteInput{Task: "Update orders."})
	if err != nil || keepTop.Mode != "mcp" || keepTop.Reason != "topology_match" || len(keepTop.TopologyTargets) != 1 || keepTop.TopologyTargets[0] != "orders" {
		t.Fatalf("unmatched domain rule must not drop topology_targets, got %+v err=%v", keepTop, err)
	}

	// (b) Backtick-wrapped and unspaced em-dash/en-dash contract headings must match.
	put(t, filepath.Join(dir, "vault", "Contracts.md"), "## `OrderPlaced.v1`\u2014Backtick Contract\nPayload fields.\n## orders.events.v1\u2013Topic\nPartition key.\n")
	btImp, err := p.Impact(ImpactInput{Target: "OrderPlaced.v1"})
	if err != nil || len(btImp.Contracts) != 2 || btImp.Contracts[0].Entity != "OrderPlaced.v1" {
		t.Fatalf("expected backtick/em-dash/en-dash headings to match, got %+v err=%v", btImp.Contracts, err)
	}

	// (c) Long-lived Project hot-reloads newly added topology.json during Route().
	p2Path := filepath.Join(dir, "hotreload.profile.json")
	put(t, p2Path, `{"vault":"vault","model":"none","memory":"`+scope+`","repos":[{"name":"mono","path":"repo"}]}`)
	p2, err := OpenProject(p2Path)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	before, err := p2.Route(RouteInput{Task: "Refactor checkout-api"})
	if err != nil || len(before.TopologyTargets) != 0 {
		t.Fatalf("expected no topology targets before profile update, got %+v err=%v", before, err)
	}
	put(t, p2Path, `{"vault":"vault","model":"none","memory":"`+scope+`","topology":"topology.json","repos":[{"name":"mono","path":"repo"}]}`)
	after, err := p2.Route(RouteInput{Task: "Refactor checkout-api"})
	if err != nil || len(after.TopologyTargets) != 1 || after.TopologyTargets[0] != "checkout-api" {
		t.Fatalf("expected Route() to hot-reload newly configured topology, got %+v err=%v", after, err)
	}

	// A broken graph must not discard independent reviewed or stale evidence.
	put(t, filepath.Join(dir, "topology.json"), "{")
	mixed, err := p.Route(RouteInput{Task: "checkout.v1.outbox payments.v1.idempotency"})
	if err != nil || mixed.TopologyStatus != TopologyInvalid || mixed.Mode != "verify" || mixed.Reason != "incomplete_evidence" ||
		len(mixed.Facts) != 2 || mixed.Facts[0].State != "reviewed" || mixed.Facts[1].State != "stale" {
		t.Fatalf("lost evidence with invalid topology: %+v err=%v", mixed, err)
	}
	_, alerts, err := p.ValidateEvidence(mixed, nil)
	if err != nil || len(alerts) != 2 || !strings.Contains(strings.Join(alerts, " "), "payments.v1.idempotency stale") {
		t.Fatalf("missing simultaneous alerts: %v err=%v", alerts, err)
	}
}
