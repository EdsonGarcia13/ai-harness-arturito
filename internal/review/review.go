// Package review provides the same read-only operations to CLI and MCP clients.
package review

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"unicode"
)

//go:embed data/*
var data embed.FS

type Evidence struct {
	Source string `json:"source"`
	Text   string `json:"text"`
}
type Service struct {
	Owner        string   `json:"owner"`
	Dependencies []string `json:"depends_on"`
}
type Catalog struct {
	policy    refundPolicy
	documents map[string]Evidence
	services  map[string]Service
}

func Load() (*Catalog, error) {
	return loadFrom(data)
}

func loadFrom(files fs.FS) (*Catalog, error) {
	c := &Catalog{documents: make(map[string]Evidence)}
	raw, err := fs.ReadFile(files, "data/policy.json")
	if err != nil {
		return nil, err
	}
	c.policy, err = parsePolicy(raw)
	if err != nil {
		return nil, err
	}
	raw, err = fs.ReadFile(files, "data/services.json")
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &c.services); err != nil {
		return nil, err
	}
	for name, s := range c.services {
		for _, d := range s.Dependencies {
			if _, ok := c.services[d]; !ok {
				return nil, fmt.Errorf("%s references missing dependency %s", name, d)
			}
		}
	}
	for _, file := range []string{"policy.md", "retries.md", "ledger.md"} {
		b, err := fs.ReadFile(files, "data/"+file)
		if err != nil {
			return nil, err
		}
		if file == "policy.md" && strings.ReplaceAll(string(b), "\r\n", "\n") != c.policy.markdown() {
			return nil, errors.New("policy.md disagrees with policy.json: review R-01 and run go generate ./internal/review")
		}
		c.documents[file] = Evidence{"internal/review/data/" + file, strings.TrimSpace(string(b))}
	}
	return c, nil
}

type SearchInput struct {
	Query string `json:"query" jsonschema:"Keywords such as idempotency or second reviewer"`
}
type SearchResult struct {
	Matches []Evidence `json:"matches"`
}

func terms(s string) map[string]bool {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	set := map[string]bool{}
	for _, word := range words {
		set[word] = true
	}
	return set
}

// Search ranks by the count of distinct query terms present, then by source.
func (c *Catalog) Search(in SearchInput) (SearchResult, error) {
	query := terms(in.Query)
	if len(query) == 0 {
		return SearchResult{}, errors.New("provide at least one keyword")
	}
	result := SearchResult{Matches: []Evidence{}}
	scores := map[string]int{}
	for _, doc := range c.documents {
		words := terms(doc.Text)
		for word := range query {
			if words[word] {
				scores[doc.Source]++
			}
		}
		if scores[doc.Source] > 0 {
			result.Matches = append(result.Matches, doc)
		}
	}
	sort.Slice(result.Matches, func(i, j int) bool {
		a, b := result.Matches[i].Source, result.Matches[j].Source
		if scores[a] == scores[b] {
			return a < b
		}
		return scores[a] > scores[b]
	})
	return result, nil
}

type GraphInput struct {
	Service string `json:"service" jsonschema:"Service name, for example refunds"`
}
type Node struct {
	Path  []string `json:"path"`
	Owner string   `json:"owner"`
}
type GraphResult struct {
	Source string `json:"source"`
	Nodes  []Node `json:"nodes"`
}

// Trace returns one shortest dependency path per reachable service, including the root.
func (c *Catalog) Trace(in GraphInput) (GraphResult, error) {
	root := strings.ToLower(strings.TrimSpace(in.Service))
	if _, ok := c.services[root]; !ok {
		return GraphResult{}, fmt.Errorf("unknown service %q", root)
	}
	out := GraphResult{Source: "internal/review/data/services.json"}
	seen := map[string]bool{root: true}
	queue := [][]string{{root}}
	for len(queue) > 0 {
		path := queue[0]
		queue = queue[1:]
		svc := c.services[path[len(path)-1]]
		out.Nodes = append(out.Nodes, Node{path, svc.Owner})
		for _, name := range svc.Dependencies {
			if !seen[name] {
				seen[name] = true
				queue = append(queue, append(path[:len(path):len(path)], name))
			}
		}
	}
	return out, nil
}

type RefundInput struct {
	Cents int64 `json:"cents" jsonschema:"Positive whole amount in USD cents"`
}
type Review struct {
	Cents        int64       `json:"cents"`
	Route        string      `json:"route"`
	Rule         Evidence    `json:"rule"`
	Dependencies GraphResult `json:"dependencies"`
}

// Refund never executes a transfer or grants approval.
func (c *Catalog) Refund(in RefundInput) (Review, error) {
	if in.Cents <= 0 {
		return Review{}, errors.New("cents must be a positive integer")
	}
	deps, err := c.Trace(GraphInput{"refunds"})
	if err != nil {
		return Review{}, err
	}
	route := "standard_review"
	if c.policy.requiresSecond(in.Cents) {
		route = "second_reviewer_required"
	}
	return Review{in.Cents, route, c.documents["policy.md"], deps}, nil
}
