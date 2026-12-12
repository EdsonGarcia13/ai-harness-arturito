package main

import "github.com/EdsonGarcia13/ai-harness-arturito/internal/review"

type step struct {
	input any
	want  observation
}
type scenario struct {
	id    string
	steps []step
}

// These expectations are independent of the policy renderer and service catalog.
func suite() []scenario {
	const dir = "internal/review/data/"
	const graph = dir + "services.json"
	nodes := []review.Node{
		{Path: []string{"refunds"}, Owner: "Checkout"},
		{Path: []string{"refunds", "payments"}, Owner: "Transactions"},
		{Path: []string{"refunds", "payments", "ledger"}, Owner: "Accounting"},
	}
	refund := func(n int64, route string) step {
		return step{review.RefundInput{Cents: n}, observation{Route: route, Sources: []string{dir + "policy.md", graph}, Nodes: nodes}}
	}
	search := func(q, file string) step {
		paths := []string{}
		if file != "" {
			paths = append(paths, dir+file)
		}
		return step{review.SearchInput{Query: q}, observation{Sources: paths}}
	}
	rejected := func(input any, message string) step {
		return step{input, observation{Error: message, Sources: []string{}}}
	}
	return []scenario{
		{"below-limit", []step{refund(49999, "standard_review")}},
		{"at-limit", []step{refund(50000, "standard_review")}},
		{"above-limit", []step{refund(50001, "second_reviewer_required")}},
		{"retry-after-review", []step{refund(50001, "second_reviewer_required"), search("idempotency", "retries.md")}},
		{"dependency-owners", []step{{review.GraphInput{Service: "refunds"}, observation{Sources: []string{graph}, Nodes: nodes}}}},
		{"reconciliation", []step{search("reconciliation", "ledger.md")}},
		{"rule-source", []step{search("second reviewer", "policy.md")}},
		{"missing-approval-record", []step{search("approver 773", "")}},
		{"unrelated-keyword", []step{search("astronomy", "")}},
		{"zero-amount", []step{rejected(review.RefundInput{Cents: 0}, "cents must be a positive integer")}},
		{"negative-amount", []step{rejected(review.RefundInput{Cents: -1}, "cents must be a positive integer")}},
		{"unknown-service", []step{rejected(review.GraphInput{Service: "missing"}, `unknown service "missing"`)}},
		{"empty-query", []step{rejected(review.SearchInput{Query: " "}, "provide at least one keyword")}},
	}
}
