package main

import (
	"testing"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
)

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
