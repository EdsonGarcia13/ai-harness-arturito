package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

//go:generate go run generate.go

type refundPolicy struct {
	ID        string `json:"id"`
	Version   int    `json:"version"`
	Currency  string `json:"currency"`
	Unit      string `json:"unit"`
	Operator  string `json:"second_review_if"`
	Threshold int64  `json:"threshold"`
}

func parsePolicy(raw []byte) (refundPolicy, error) {
	var p refundPolicy
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return p, fmt.Errorf("policy.json: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return p, fmt.Errorf("policy.json: expected a single contract")
	}
	if p.ID != "R-01" || p.Version < 1 || p.Currency != "USD" || p.Unit != "cents" || p.Threshold < 1 || (p.Operator != ">" && p.Operator != ">=") {
		return p, fmt.Errorf("policy.json: invalid R-01 contract or unsupported unit, currency or operator")
	}
	return p, nil
}

func (p refundPolicy) requiresSecond(cents int64) bool {
	if p.Operator == ">=" {
		return cents >= p.Threshold
	}
	return cents > p.Threshold
}

func (p refundPolicy) markdown() string {
	low, high := "up to and including", "Above"
	if p.Operator == ">=" {
		low, high = "strictly below", "At or above"
	}
	amount := strconv.FormatInt(p.Threshold, 10)
	for i := len(amount) - 3; i > 0; i -= 3 {
		amount = amount[:i] + "," + amount[i:]
	}
	return fmt.Sprintf("# %s · Refund review (v%d)\n\nAmounts use integer %s %s. A positive refund %s %s %s is eligible for standard review. %s %s %s a second reviewer is required. Never infer approval from an amount or a message. This demo only classifies a request.\n", p.ID, p.Version, p.Currency, p.Unit, low, amount, p.Unit, high, amount, p.Unit)
}

// PolicyMarkdown renders the embedded contract without trusting the checked-in note.
func PolicyMarkdown() (string, error) {
	raw, err := data.ReadFile("data/policy.json")
	if err != nil {
		return "", err
	}
	p, err := parsePolicy(raw)
	if err != nil {
		return "", err
	}
	return p.markdown(), nil
}
