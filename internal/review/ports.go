package review

import "context"

// Local-first seams. Today *Project implements every interface against local
// Markdown vaults, approved JSON files, local git repos, and topology.json.
// A future enterprise edition can swap in Jira, Confluence, Backstage, or
// Schema Registry adapters without changing the CLI or MCP surface.

type KnowledgeStore interface {
	Ask(ctx context.Context, in ProjectQuery) (EvidencePage, Stats, error)
	Read(in SectionInput) (Section, error)
}

type RuleStore interface {
	MemoryEnabled() bool
	Recall(in RecallInput) (RecallResult, error)
	Route(in RouteInput) (RouteResult, error)
}

type TopologyStore interface {
	TopologyEnabled() bool
	Impact(in ImpactInput) (ImpactResult, error)
}

type DriftChecker interface {
	CheckSources() error
}

var (
	_ KnowledgeStore = (*Project)(nil)
	_ RuleStore      = (*Project)(nil)
	_ TopologyStore  = (*Project)(nil)
	_ DriftChecker   = (*Project)(nil)
)
