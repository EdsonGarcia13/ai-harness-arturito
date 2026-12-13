package review

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdaptiveRouting(t *testing.T) {
	dir := t.TempDir()
	scope := strings.Repeat("a", 32)
	approved := filepath.Join(dir, "memory", scope, "approved")
	for _, d := range []string{approved, filepath.Join(dir, "vault")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	p := openFixture(t, dir, "orders", fmt.Sprintf(`{"vault":"vault","memory":%q}`, scope))
	proof := func(name string) SourceCheck {
		path := filepath.Join(dir, name)
		put(t, path, name)
		return SourceCheck{name, path, fmt.Sprintf("%x", sha256.Sum256([]byte(name)))}
	}
	source, test := proof("policy"), proof("test")
	save := func(key, id, body string) {
		r := memoryRecord{
			Scope:     id,
			Key:       key,
			Fact:      body,
			Exception: body,
			Source:    source,
			Test:      test,
			Reviewed:  "2026-12-12T00:00:00Z",
		}
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(approved, key+".json"), string(b))
	}
	expect := func(task, mode string, n int) RouteResult {
		t.Helper()
		out, err := p.Route(RouteInput{task})
		if err != nil || out.Mode != mode || len(out.Facts) != n {
			t.Fatal(task, out, err)
		}
		return out
	}
	key := "orders.v1.retry"
	expect("¿Qué es Kafka?", "skip", 0)
	expect("What is our Kafka policy?", "mcp", 0)
	save("refund.v1.routing", scope, "Per refund")
	save("refund.v1.duplicate", scope, "Deduplicate")
	expect("Refund router and dedup", "preload", 2)
	save("orders.v1.eu.retry", scope, "Regional exception")
	save(key, scope, "Three attempts")
	for _, s := range []string{"Fix typo in orders.v1.retry", "Corrige la ortografía de pedidos", "Skip Arturito for order retry", "Escribe un poema"} {
		expect(s, "skip", 0)
	}
	for _, s := range []string{"Check Kafka outbox", "orders.v2.retry", "Orders retry version 1.2", "Compara pedidos v1 y v2", "Replay orders"} {
		expect(s, "mcp", 0)
	}
	for _, s := range []string{"Cambia los reintentos de pedidos", "Order retries", "ORDERS.V1.RETRY", "Reintentos de pedidos versión 1", "Corrige un typo y cambia los reintentos de pedidos v1", "What is the order retry limit?"} {
		if row := expect(s, "preload", 1).Facts[0]; row.Key != key || row.Fact != "Three attempts" {
			t.Fatal(s, row)
		}
	}
	put(t, test.File, "changed")
	if row := expect(key, "verify", 1).Facts[0]; row != (ReviewedFact{Key: key, State: "stale"}) {
		t.Fatal(row)
	}
	put(t, test.File, "test")
	save(key, strings.Repeat("b", 32), "Different project")
	if row := expect(key, "verify", 1).Facts[0]; row != (ReviewedFact{Key: key, State: "unverified"}) {
		t.Fatal(row)
	}
	save(key, scope, "Three attempts")
	save("orders.v2.retry", scope, "Two attempts")
	expect("Reintentos de pedidos", "mcp", 0)
	if row := expect("Order retries v2", "preload", 1).Facts[0]; row.Fact != "Two attempts" {
		t.Fatal(row)
	}
	for _, k := range []string{"retry", "delay", "delivery", "replay", "duplicate"} {
		save("orders.v1."+k, scope, strings.Repeat("x", 490))
	}
	if out := expect("Orders v1 retry delay replay delivery", "mcp", 0); !out.More {
		t.Fatal(out)
	}
	expect("Orders v1 retry delay replay delivery duplicate", "mcp", 0)
	save("orders.v1.retry", strings.Repeat("b", 32), "Other scope")
	budget := expect("Fix a typo and reduce orders v1 retry delay replay delivery", "verify", 1)
	if !budget.More || budget.Facts[0] != (ReviewedFact{Key: key, State: "unverified"}) {
		t.Fatal(budget)
	}
	for _, s := range []string{"", strings.Repeat("x", 32769)} {
		if _, err := p.Route(RouteInput{s}); err == nil {
			t.Fatal("invalid task accepted")
		}
	}
}

func TestBilingualKeywordSearchAndRouting(t *testing.T) {
	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	if err := os.MkdirAll(vault, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(vault, "kafka.md"), "# Política de partición y reintentos\nParticionar siempre por account_id.\n# Kafka consumer deduplication\nDeduplicate events by event_id before writing.")
	p := openFixture(t, dir, "bilingual", `{"vault":"vault","model":"none"}`)

	// Query Spanish accented note using English terms.
	esFromEn, stats, err := p.Ask(t.Context(), ProjectQuery{Query: "partition retry policy"})
	if err != nil || !stats.Keywords || len(esFromEn.Matches) == 0 || esFromEn.Matches[0].Heading != "Política de partición y reintentos" {
		t.Fatal("expected English query to match Spanish note:", esFromEn, stats, err)
	}
	// Query English note using Spanish terms.
	enFromEs, stats, err := p.Ask(t.Context(), ProjectQuery{Query: "duplicados del consumidor"})
	if err != nil || !stats.Keywords || len(enFromEs.Matches) == 0 || enFromEs.Matches[0].Heading != "Kafka consumer deduplication" {
		t.Fatal("expected Spanish query to match English note:", enFromEs, stats, err)
	}
	// Bilingual & Spanglish routing triggers.
	for _, task := range []string{
		"Migrar llamada síncrona a cola asíncrona",
		"Revisar idempotency del consumidor",
		"Check política de redondeo y facturación",
	} {
		out, err := p.Route(RouteInput{Task: task})
		if err != nil || out.Mode != "mcp" {
			t.Fatal("expected bilingual project routing:", task, out, err)
		}
	}
}

func TestCompactContextAndRevalidatedEvidence(t *testing.T) {
	r := RouteResult{Mode: "preload", Facts: []ReviewedFact{
		{Key: "billing.v1.rounding", State: "reviewed", Fact: "Round to cents", Exception: "Tax is separate", Source: "policy.go", Test: "policy_test.go", Reviewed: "today", Refs: "ADR-4"},
		{Key: "billing.v1.limit", State: "reviewed", Fact: "Twenty", Exception: "Flagged", Source: "limit.go", Test: "limit_test.go", Reviewed: "yesterday"},
	}}
	raw, err := json.Marshal(r.Compact())
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Fields   []string
		Reviewed [][]string
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if strings.Join(table.Fields, ",") != "key,fact,exception,source,test,reviewed_at,refs" || len(table.Reviewed) != 2 || strings.Join(table.Reviewed[0], "|") != "billing.v1.rounding|Round to cents|Tax is separate|policy.go|policy_test.go|today|ADR-4" || table.Reviewed[1][5] != "yesterday" {
		t.Fatal(string(raw))
	}
	p := &Project{}
	prior, alerts, err := p.ValidateEvidence(r, nil)
	if err != nil || len(alerts) > 0 {
		t.Fatal(alerts, err)
	}
	r.Facts[0].Exception = "New exception"
	_, alerts, err = p.ValidateEvidence(r, prior)
	if err != nil || len(alerts) != 1 || alerts[0] != "billing.v1.rounding changed" {
		t.Fatal(alerts, err)
	}
	r.Facts[0] = ReviewedFact{Key: r.Facts[0].Key, State: "stale"}
	if _, ok := r.Compact().(RouteResult); !ok {
		t.Fatal("flattened stale claim")
	}
}
