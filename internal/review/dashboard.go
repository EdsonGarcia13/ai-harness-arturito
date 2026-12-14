package review

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
)

type ProjectEntry struct {
	Name    string `json:"name"`
	Profile string `json:"profile"`
	Active  bool   `json:"active"`
	Model   string `json:"model,omitempty"`
}

// DashboardSnapshot supplies a compact, read-only health and topology overview
// for the Arturito MCP App dashboard (inline, side pane, and sidebar views).
type DashboardSnapshot struct {
	IndexUpdate
	SemanticAvailable bool           `json:"semantic_available,omitempty"`
	Kind              string         `json:"kind"`
	ProjectName       string         `json:"project_name,omitempty"`
	Profile           string         `json:"profile"`
	Model             string         `json:"model,omitempty"`
	Healthy           bool           `json:"healthy"`
	EditRevision      string         `json:"edit_revision,omitempty"`
	CanSwitch         bool           `json:"can_switch,omitempty"`
	Projects          []ProjectEntry `json:"projects,omitempty"`
	ReviewedRules     int            `json:"reviewed_rules"`
	ObservedRules     []string       `json:"observed_rules,omitempty"`
	StaleRules        []string       `json:"stale_rules,omitempty"`
	UnverifiedRules   []string       `json:"unverified_rules,omitempty"`
	DriftedChecks     []CheckDiff    `json:"drifted_checks,omitempty"`
	DriftedWatches    []WatchDiff    `json:"drifted_watches,omitempty"`
	DuplicateHeadings []string       `json:"duplicate_headings,omitempty"`
	TopologyIssues    []string       `json:"topology_issues,omitempty"`
	Services          []string       `json:"services,omitempty"`
	Events            []string       `json:"events,omitempty"`
	Topics            []string       `json:"topics,omitempty"`
	Repos             []string       `json:"repos,omitempty"`
}

func (p *Project) ProjectName() string {
	base := filepath.Base(p.profilePath)
	base = strings.TrimSuffix(base, ".profile.json")
	base = strings.TrimSuffix(base, ".json")
	if base == "" {
		return "project"
	}
	return base
}

func (p *Project) ProfilePath() string {
	return p.profilePath
}

func (p *Project) ModelName() string {
	if p.keywordsOnly {
		return "none"
	}
	return "gemma2"
}

func (p *Project) Dashboard(ctx context.Context) (DashboardSnapshot, error) {
	if err := p.maybeReloadProfile(); err != nil {
		return DashboardSnapshot{}, err
	}
	doc, err := DoctorProject(ctx, p.profilePath)
	if err != nil {
		return DashboardSnapshot{}, err
	}
	snap := DashboardSnapshot{
		SemanticAvailable: ModelConfigured(),
		Kind:              "dashboard",
		ProjectName:       p.ProjectName(),
		Profile:           p.profilePath,
		Model:             p.ModelName(),
		Healthy:           doc.Healthy,
		ReviewedRules:     doc.ReviewedRules,
		ObservedRules:     doc.ObservedRules,
		StaleRules:        doc.StaleRules,
		UnverifiedRules:   doc.UnverifiedRules,
		DriftedChecks:     doc.DriftedChecks,
		DriftedWatches:    doc.DriftedWatches,
		DuplicateHeadings: doc.DuplicateHeadings,
		TopologyIssues:    doc.TopologyIssues,
	}
	if p.TopologyEnabled() {
		if top, err := p.loadTopology(); err == nil {
			snap.Services = sortedServiceNames(top.Services)
			eventSet := map[string]bool{}
			topicSet := map[string]bool{}
			for _, svc := range top.Services {
				for _, e := range svc.Produces {
					eventSet[e.Event] = true
					topicSet[e.Topic] = true
				}
				for _, c := range svc.Consumes {
					eventSet[c.Event] = true
					topicSet[c.Topic] = true
				}
			}
			for ev := range eventSet {
				snap.Events = append(snap.Events, ev)
			}
			for tp := range topicSet {
				snap.Topics = append(snap.Topics, tp)
			}
			sort.Strings(snap.Events)
			sort.Strings(snap.Topics)
		}
	}
	p.mu.RLock()
	for name := range p.repos {
		snap.Repos = append(snap.Repos, name)
	}
	p.mu.RUnlock()
	sort.Strings(snap.Repos)
	return snap, nil
}
