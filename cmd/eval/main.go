// Command eval runs a fixed offline suite against the domain operations.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"reflect"
	"time"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
)

type observation struct {
	Route   string        `json:"route,omitempty"`
	Sources []string      `json:"sources"`
	Nodes   []review.Node `json:"nodes,omitempty"`
	Error   string        `json:"error,omitempty"`
}
type call struct {
	Tool     string       `json:"tool"`
	Input    any          `json:"input"`
	Actual   observation  `json:"actual"`
	Bytes    int          `json:"response_bytes"`
	Elapsed  int64        `json:"domain_ns"`
	Mismatch *observation `json:"expected_on_failure,omitempty"`
}
type result struct {
	ID     string `json:"id"`
	Passed bool   `json:"passed"`
	Calls  []call `json:"calls"`
}
type report struct {
	Suite   string   `json:"suite"`
	Passed  int      `json:"passed"`
	Failed  int      `json:"failed"`
	Calls   int      `json:"calls"`
	Bytes   int      `json:"response_bytes"`
	Results []result `json:"results"`
}

func measure(c *review.Catalog, input any) (call, error) {
	x := call{Input: input, Actual: observation{Sources: []string{}}}
	var output any
	var err error
	switch in := input.(type) {
	case review.RefundInput:
		x.Tool = "review_refund"
		start := time.Now()
		r, e := c.Refund(in)
		x.Elapsed = time.Since(start).Nanoseconds()
		output, err = r, e
		x.Actual.Route = r.Route
		if e == nil {
			x.Actual.Sources = append(x.Actual.Sources, r.Rule.Source, r.Dependencies.Source)
			x.Actual.Nodes = r.Dependencies.Nodes
		}
	case review.GraphInput:
		x.Tool = "trace_dependencies"
		start := time.Now()
		r, e := c.Trace(in)
		x.Elapsed = time.Since(start).Nanoseconds()
		output, err = r, e
		if e == nil {
			x.Actual.Sources = append(x.Actual.Sources, r.Source)
			x.Actual.Nodes = r.Nodes
		}
	case review.SearchInput:
		x.Tool = "search_knowledge"
		start := time.Now()
		r, e := c.Search(in)
		x.Elapsed = time.Since(start).Nanoseconds()
		output, err = r, e
		for _, m := range r.Matches {
			x.Actual.Sources = append(x.Actual.Sources, m.Source)
		}
	default:
		return x, fmt.Errorf("unknown fixture type %T", input)
	}
	if err != nil {
		x.Actual.Error = err.Error()
		output = map[string]string{"error": err.Error()}
	}
	b, err := json.Marshal(output)
	x.Bytes = len(b)
	return x, err
}

func evaluate(c *review.Catalog, cases []scenario) (report, error) {
	r := report{Suite: "checkout-v1"}
	seen := map[string]bool{}
	for _, tc := range cases {
		if tc.id == "" || seen[tc.id] || len(tc.steps) == 0 {
			return r, fmt.Errorf("invalid or duplicate case %q", tc.id)
		}
		seen[tc.id] = true
		res := result{ID: tc.id, Passed: true}
		for _, step := range tc.steps {
			x, err := measure(c, step.input)
			if err != nil {
				return r, err
			}
			if !reflect.DeepEqual(x.Actual, step.want) {
				x.Mismatch = &step.want
				res.Passed = false
			}
			res.Calls = append(res.Calls, x)
			r.Calls++
			r.Bytes += x.Bytes
		}
		if res.Passed {
			r.Passed++
		} else {
			r.Failed++
		}
		r.Results = append(r.Results, res)
	}
	return r, nil
}

func run(suiteName string) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	switch suiteName {
	case "checkout-v1":
		c, err := review.Load()
		if err != nil {
			return err
		}
		r, err := evaluate(c, suite())
		if err != nil {
			return err
		}
		if err := enc.Encode(r); err != nil {
			return err
		}
		if r.Failed > 0 {
			return fmt.Errorf("%d failed case(s)", r.Failed)
		}
		return nil
	case "project-security-v1":
		r, err := evaluateProjectSecurity()
		if err != nil {
			return err
		}
		if err := enc.Encode(r); err != nil {
			return err
		}
		if r.Failed > 0 {
			return fmt.Errorf("%d failed case(s)", r.Failed)
		}
		return nil
	default:
		return fmt.Errorf("unknown eval suite %q (use checkout-v1 or project-security-v1)", suiteName)
	}
}

func main() {
	suiteName := flag.String("suite", "checkout-v1", "Evaluation suite to run: checkout-v1 or project-security-v1")
	flag.Parse()
	if err := run(*suiteName); err != nil {
		fmt.Fprintln(os.Stderr, "eval:", err)
		os.Exit(1)
	}
}
