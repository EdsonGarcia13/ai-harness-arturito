package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
)

// Compare the optional section preview with the same checkout-v1 searches.
// Count the full response for non-search calls so totals remain comparable.
func TestPreviewComparison(t *testing.T) {
	c, err := review.Load()
	if err != nil {
		t.Fatal(err)
	}
	base, err := evaluate(c, suite())
	if err != nil || base.Failed != 0 {
		t.Fatal("invalid baseline", err)
	}
	total := base.Bytes
	for _, r := range base.Results {
		for _, call := range r.Calls {
			q, ok := call.Input.(review.SearchInput)
			if !ok || call.Actual.Error != "" {
				continue
			}
			found, err := review.EmbeddedNotes().Find(q)
			if err != nil {
				t.Fatal(err)
			}
			sources := []string{}
			for _, hit := range found.Matches {
				sources = append(sources, hit.Source)
			}
			if !reflect.DeepEqual(sources, call.Actual.Sources) {
				t.Fatalf("%s: sources changed: %v", r.ID, sources)
			}
			b, err := json.Marshal(found)
			if err != nil {
				t.Fatal(err)
			}
			total += len(b) - call.Bytes
		}
	}
	t.Logf("checkout-v1: full %d bytes, previews with references %d bytes", base.Bytes, total)
}

func TestSuite(t *testing.T) {
	c, err := review.Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := suite()
	r, err := evaluate(c, cases)
	if err != nil {
		t.Fatal(err)
	}
	if r.Passed != len(cases) || r.Failed != 0 || r.Calls != 14 || r.Bytes == 0 {
		t.Fatalf("unexpected baseline: %+v", r)
	}
	// A wrong expected decision must fail the case and preserve the actual result.
	cases[1].steps[0].want.Route = "second_reviewer_required"
	r, err = evaluate(c, cases)
	if err != nil {
		t.Fatal(err)
	}
	x := r.Results[1].Calls[0]
	if r.Failed != 1 || r.Results[1].Passed || x.Mismatch == nil || x.Actual.Route != "standard_review" {
		t.Fatalf("missed disagreement: %+v", r)
	}
}

func TestProjectSecuritySuite(t *testing.T) {
	r, err := evaluateProjectSecurity()
	if err != nil {
		t.Fatal(err)
	}
	if r.Failed != 0 || r.Passed != 6 {
		t.Fatalf("project-security-v1 failed: %+v", r)
	}
}
