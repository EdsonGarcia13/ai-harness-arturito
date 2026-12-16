package review

import (
	"crypto/sha256"
	"encoding/json"
)

// EvidenceState is a bounded set of fingerprints, never a copy of rule text.
type EvidenceState map[string][32]byte

// ValidateEvidence also checks previously selected rules on topic-free follow-ups.
// The caller must supply the result of Route for this same turn and project.
func (p *Project) ValidateEvidence(r RouteResult, prior EvidenceState) (EvidenceState, []string, error) {
	const maxKeys = 16
	next := make(EvidenceState)
	var alerts []string
	if r.TopologyStatus.needsVerification() {
		alerts = append(alerts, "topology "+string(r.TopologyStatus)+" (impact unknown)")
	}
	current := map[string]bool{}
	check := func(f ReviewedFact) {
		current[f.Key] = true
		if f.State != "reviewed" {
			state := f.State
			if f.NeedsTest {
				state += " needs_test"
			}
			alerts = append(alerts, f.Key+" "+state)
			if prev, ok := prior[f.Key]; ok {
				next[f.Key] = prev
			}
			return
		}
		raw, _ := json.Marshal(f)
		h := sha256.Sum256(raw)
		if old, ok := prior[f.Key]; ok && old != h {
			alerts = append(alerts, f.Key+" changed")
		}
		next[f.Key] = h
	}
	for _, f := range r.Facts {
		check(f)
	}
	if len(prior) == 0 {
		return next, alerts, nil
	}
	// Non-skip routes already checked the profile and watched files.
	if r.Mode == "skip" {
		if err := p.CheckSources(); err != nil {
			return nil, nil, err
		}
	}
	var missing []string
	for k := range prior {
		if !current[k] {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		root, err := p.openMemory()
		if err != nil {
			return nil, nil, err
		}
		defer root.Close()
		for _, k := range missing {
			check(p.checkedFact(root, k, false))
		}
	}
	if len(next) > maxKeys {
		alerts = append(alerts, "tracking limit reached, revalidate older rules")
		for k := range next {
			if !current[k] {
				delete(next, k)
			}
		}
	}
	return next, alerts, nil
}
