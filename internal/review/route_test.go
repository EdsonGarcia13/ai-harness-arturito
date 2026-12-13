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
	for _, s := range []string{"Cambia los reintentos de pedidos", "Order retries", "ORDERS.V1.RETRY", "Reintentos de pedidos versión 1"} {
		if row := expect(s, "preload", 1).Facts[0]; row.Key != key || row.Fact != "Three attempts" {
			t.Fatal(row)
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
	for _, s := range []string{"", strings.Repeat("x", 32769)} {
		if _, err := p.Route(RouteInput{s}); err == nil {
			t.Fatal("invalid task accepted")
		}
	}
}
