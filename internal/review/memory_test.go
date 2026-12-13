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

func TestReviewedFacts(t *testing.T) {
	dir := t.TempDir()
	scope := strings.Repeat("a", 32)
	approved := filepath.Join(dir, "memory", scope, "approved")
	for _, folder := range []string{approved, filepath.Join(dir, "vault"), filepath.Join(dir, "memory", scope, "pending")} {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	profile := fmt.Sprintf("{\"vault\":\"vault\",\"memory\":%q}", scope)
	p := openFixture(t, dir, "orders", profile)
	key := "orders.v1.retry"
	put(t, filepath.Join(dir, "vault", "draft.md"), "# "+key+"\nDraft: try seven times.")
	put(t, filepath.Join(dir, "memory", scope, "pending", key+".json"), "{}")
	check := func(name string) SourceCheck {
		file := filepath.Join(dir, name)
		put(t, file, name)
		return SourceCheck{name, file, fmt.Sprintf("%x", sha256.Sum256([]byte(name)))}
	}
	r := memoryRecord{
		Scope:     scope,
		Key:       key,
		Fact:      "Three retries",
		Exception: "Except during replay",
		Source:    check("source"),
		Test:      check("test"),
		Reviewed:  "2026-12-12T01:00:00Z",
	}
	save := func() {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(approved, key+".json"), string(b))
	}
	verify := func(state string) {
		t.Helper()
		out, err := p.Recall(RecallInput{Keys: key + ",orders.v2.retry"})
		if err != nil || len(out.Facts) != 2 || out.Facts[0].State != state || out.Facts[1].State != "missing" {
			t.Fatal(out, err)
		}
		if state == "reviewed" {
			if out.Facts[0].Fact != r.Fact || out.Facts[0].Exception != r.Exception || out.Facts[0].Source != "source" {
				t.Fatal(out)
			}
		} else if out.Facts[0] != (ReviewedFact{Key: key, State: state}) {
			t.Fatal("unreviewed claim leaked")
		}
	}
	verify("missing")
	r.Scope = strings.Repeat("b", 32)
	save()
	verify("unverified")
	r.Scope = scope
	save()
	verify("reviewed")
	list, err := p.Recall(RecallInput{Keys: "orders.*"})
	if err != nil || len(list.Facts) != 1 || list.Facts[0] != (ReviewedFact{Key: key, State: "key_only"}) {
		t.Fatal(list, err)
	}
	put(t, r.Source.File, "changed")
	verify("stale")
	put(t, r.Source.File, "source")
	put(t, r.Test.File, "changed")
	verify("stale")
	for _, bad := range []string{"../private", "con", "x,x", "a,b,c,d,e,f,g", "", "UPPER"} {
		if _, err := p.Recall(RecallInput{Keys: bad}); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := openFixture(t, dir, "other", "{\"vault\":\"vault\"}").Recall(RecallInput{Keys: key}); err == nil {
		t.Fatal("unexpected access")
	}
	for i := 0; i < 24; i++ {
		r.Key = fmt.Sprintf("orders.v1.rule%02d", i)
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(approved, r.Key+".json"), string(b))
	}
	after := ""
	seen := map[string]bool{}
	for _, want := range []int{12, 12, 1} {
		page, err := p.Recall(RecallInput{Keys: "orders.*", After: after})
		if err != nil || len(page.Facts) != want || page.More != (want == 12) || page.More != (page.NextAfter != "") {
			t.Fatal(page, err)
		}
		for _, item := range page.Facts {
			if seen[item.Key] || item.State != "key_only" || item.Fact != "" {
				t.Fatal(item)
			}
			seen[item.Key] = true
		}
		after = page.NextAfter
	}
	for _, q := range []RecallInput{{Keys: key, After: key}, {Keys: "orders.*", After: "other.client"}, {Keys: "orders.*", After: "../bad"}} {
		if _, err := p.Recall(q); err == nil {
			t.Fatal(q)
		}
	}
}
