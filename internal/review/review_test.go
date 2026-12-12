package review

import (
	"strings"
	"testing"
)

func fixture(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func TestReview(t *testing.T) {
	c := fixture(t)
	for _, tc := range []struct {
		amount int64
		want   string
	}{{-1, ""}, {0, ""}, {1, "standard_review"}, {49999, "standard_review"}, {50000, "standard_review"}, {50001, "second_reviewer_required"}} {
		r, err := c.Refund(RefundInput{tc.amount})
		if (err != nil) != (tc.want == "") || r.Route != tc.want {
			t.Errorf("amount %d: route %q, error %v", tc.amount, r.Route, err)
		}
		if tc.want != "" && (!strings.Contains(r.Rule.Text, "50,000") || !strings.HasSuffix(r.Rule.Source, "policy.md")) {
			t.Error("missing threshold evidence")
		}
	}
}
func TestTraceCycle(t *testing.T) {
	c := fixture(t)
	c.services["ledger"] = Service{"Accounting", []string{"payments"}}
	result, err := c.Trace(GraphInput{"Refunds"})
	if err != nil || len(result.Nodes) != 3 || strings.Join(result.Nodes[2].Path, "/") != "refunds/payments/ledger" {
		t.Fatalf("%+v %v", result, err)
	}
	if _, err := c.Trace(GraphInput{"unknown"}); err == nil {
		t.Error("unknown service accepted")
	}
}
func TestSearch(t *testing.T) {
	c := fixture(t)
	r, err := c.Search(SearchInput{"LEDGER idempotency"})
	if err != nil || len(r.Matches) != 2 || !strings.HasSuffix(r.Matches[0].Source, "retries.md") {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = c.Search(SearchInput{"unrelated"})
	if err != nil || r.Matches == nil || len(r.Matches) > 0 {
		t.Error("expected empty list")
	}
	if _, err := c.Search(SearchInput{"   "}); err == nil {
		t.Error("blank query accepted")
	}
}
