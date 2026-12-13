package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

const maxTopologyBytes = 256 << 10

type Topology struct {
	Services map[string]ServiceSpec `json:"services"`
}

type ServiceSpec struct {
	Owner          string        `json:"owner"`
	Repo           string        `json:"repo,omitempty"`
	Language       string        `json:"language,omitempty"`
	MigrationState string        `json:"migration_state,omitempty"`
	SyncCalls      []SyncEdge    `json:"sync_calls,omitempty"`
	Produces       []EventEdge   `json:"produces,omitempty"`
	Consumes       []ConsumeEdge `json:"consumes,omitempty"`
	Rules          []string      `json:"rules,omitempty"`
	ExternalRefs   []string      `json:"external_refs,omitempty"`
}

type SyncEdge struct {
	Target          string `json:"target"`
	Protocol        string `json:"protocol,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	MigrationState  string `json:"migration_state,omitempty"`
	ReplacedByEvent string `json:"replaced_by_event,omitempty"`
}

type EventEdge struct {
	Topic        string `json:"topic"`
	Event        string `json:"event"`
	Schema       string `json:"schema,omitempty"`
	PartitionKey string `json:"partition_key,omitempty"`
	Outbox       bool   `json:"outbox,omitempty"`
	Delivery     string `json:"delivery,omitempty"`
}

type ConsumeEdge struct {
	Topic          string `json:"topic"`
	Event          string `json:"event"`
	ConsumerGroup  string `json:"consumer_group,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	DLQ            string `json:"dlq,omitempty"`
	Ordering       string `json:"ordering,omitempty"`
}

type ImpactInput struct {
	Target string `json:"target" jsonschema:"Service name, Kafka topic, or exact event version (e.g. orders, orders.events.v1, or OrderPlaced.v1)"`
}

type CallerRef struct {
	Service         string `json:"service"`
	Owner           string `json:"owner"`
	Protocol        string `json:"protocol,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	MigrationState  string `json:"migration_state,omitempty"`
	ReplacedByEvent string `json:"replaced_by_event,omitempty"`
}

type DownstreamRef struct {
	Path            []string `json:"path"`
	Owner           string   `json:"owner"`
	Protocol        string   `json:"protocol,omitempty"`
	Endpoint        string   `json:"endpoint,omitempty"`
	MigrationState  string   `json:"migration_state,omitempty"`
	ReplacedByEvent string   `json:"replaced_by_event,omitempty"`
}

type EventProducerRef struct {
	Service      string `json:"service"`
	Owner        string `json:"owner"`
	Repo         string `json:"repo,omitempty"`
	Topic        string `json:"topic"`
	Event        string `json:"event"`
	Schema       string `json:"schema,omitempty"`
	PartitionKey string `json:"partition_key,omitempty"`
	Outbox       bool   `json:"outbox,omitempty"`
	Delivery     string `json:"delivery,omitempty"`
}

type EventConsumerRef struct {
	Service        string `json:"service"`
	Owner          string `json:"owner"`
	Repo           string `json:"repo,omitempty"`
	Topic          string `json:"topic"`
	Event          string `json:"event"`
	ConsumerGroup  string `json:"consumer_group,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	DLQ            string `json:"dlq,omitempty"`
	Ordering       string `json:"ordering,omitempty"`
}

type ProducedImpact struct {
	EventEdge
	Consumers []EventConsumerRef `json:"consumers,omitempty"`
}

type ConsumedImpact struct {
	ConsumeEdge
	Producers []EventProducerRef `json:"producers,omitempty"`
}

type RuleRef struct {
	Key       string `json:"key"`
	State     string `json:"state"`
	Fact      string `json:"fact,omitempty"`
	Exception string `json:"exception,omitempty"`
	NeedsTest bool   `json:"needs_test,omitempty"`
}

type ImpactResult struct {
	Kind              string             `json:"kind"`
	Target            string             `json:"target"`
	Owner             string             `json:"owner,omitempty"`
	Repo              string             `json:"repo,omitempty"`
	Language          string             `json:"language,omitempty"`
	MigrationState    string             `json:"migration_state,omitempty"`
	ExternalRefs      []string           `json:"external_refs,omitempty"`
	SyncDownstream    []DownstreamRef    `json:"sync_downstream,omitempty"`
	SyncUpstream      []CallerRef        `json:"sync_upstream,omitempty"`
	Produces          []ProducedImpact   `json:"produces,omitempty"`
	Consumes          []ConsumedImpact   `json:"consumes,omitempty"`
	Producers         []EventProducerRef `json:"producers,omitempty"`
	Consumers         []EventConsumerRef `json:"consumers,omitempty"`
	ReplacedSyncCalls []CallerRef        `json:"replaced_sync_calls,omitempty"`
	Rules             []RuleRef          `json:"rules,omitempty"`
	Warnings          []string           `json:"warnings,omitempty"`
}

var validMigrationStates = map[string]bool{
	"": true, "legacy_sync": true, "dual_write": true, "shadow_consume": true, "cutover": true, "retired": true,
	"active": true, "migrating": true,
}

func loadTopologyFile(file string) (Topology, error) {
	f, err := os.Open(file)
	if err != nil {
		return Topology{}, fmt.Errorf("cannot open topology file: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxTopologyBytes+1))
	if err != nil || len(raw) > maxTopologyBytes {
		return Topology{}, errors.New("topology file unreadable or exceeds 256 KiB")
	}
	var top Topology
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&top); err != nil || dec.Decode(new(any)) != io.EOF {
		return Topology{}, errors.New("invalid topology JSON")
	}
	if len(top.Services) == 0 {
		return Topology{}, errors.New("topology requires at least one service")
	}
	normalized := make(map[string]ServiceSpec, len(top.Services))
	for rawName, spec := range top.Services {
		name := strings.ToLower(strings.TrimSpace(rawName))
		if name == "" {
			return Topology{}, errors.New("topology contains an empty service name")
		}
		if _, dup := normalized[name]; dup {
			return Topology{}, fmt.Errorf("duplicate service %q in topology", name)
		}
		if !validMigrationStates[strings.ToLower(strings.TrimSpace(spec.MigrationState))] {
			return Topology{}, fmt.Errorf("service %q has invalid migration_state %q", name, spec.MigrationState)
		}
		for i := range spec.SyncCalls {
			spec.SyncCalls[i].Target = strings.ToLower(strings.TrimSpace(spec.SyncCalls[i].Target))
			if spec.SyncCalls[i].Target == "" {
				return Topology{}, fmt.Errorf("service %q has sync_call with empty target", name)
			}
			if !validMigrationStates[strings.ToLower(strings.TrimSpace(spec.SyncCalls[i].MigrationState))] {
				return Topology{}, fmt.Errorf("service %q sync_call to %q has invalid migration_state", name, spec.SyncCalls[i].Target)
			}
		}
		for _, e := range spec.Produces {
			if strings.TrimSpace(e.Topic) == "" || strings.TrimSpace(e.Event) == "" {
				return Topology{}, fmt.Errorf("service %q produces entry requires topic and event", name)
			}
		}
		for _, c := range spec.Consumes {
			if strings.TrimSpace(c.Topic) == "" || strings.TrimSpace(c.Event) == "" {
				return Topology{}, fmt.Errorf("service %q consumes entry requires topic and event", name)
			}
		}
		normalized[name] = spec
	}
	return Topology{Services: normalized}, nil
}

func (p *Project) loadTopology() (Topology, error) {
	p.mu.RLock()
	path := p.topologyPath
	p.mu.RUnlock()
	if path == "" {
		return Topology{}, errors.New("topology is not configured in this profile")
	}
	return loadTopologyFile(path)
}

func (p *Project) topologyServiceNames() []string {
	top, err := p.loadTopology()
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(top.Services))
	for name := range top.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Impact traces downstream sync dependencies, upstream sync callers, Kafka
// producers/consumers, linked rules, and EDA migration risks in one call.
func (p *Project) Impact(in ImpactInput) (ImpactResult, error) {
	if err := p.CheckSources(); err != nil {
		return ImpactResult{}, err
	}
	target := strings.TrimSpace(in.Target)
	if target == "" || len(target) > 160 {
		return ImpactResult{}, errors.New("provide a service, topic, or event target up to 160 bytes")
	}
	top, err := p.loadTopology()
	if err != nil {
		return ImpactResult{}, err
	}
	key := strings.ToLower(target)
	if spec, ok := top.Services[key]; ok {
		return p.serviceImpact(top, key, spec), nil
	}
	if res, ok := p.eventOrTopicImpact(top, target); ok {
		return res, nil
	}
	return ImpactResult{}, fmt.Errorf("unknown service, topic, or event %q in topology", target)
}

func (p *Project) serviceImpact(top Topology, name string, spec ServiceSpec) ImpactResult {
	out := ImpactResult{
		Kind:           "service",
		Target:         name,
		Owner:          spec.Owner,
		Repo:           spec.Repo,
		Language:       spec.Language,
		MigrationState: spec.MigrationState,
		ExternalRefs:   spec.ExternalRefs,
	}
	// Downstream BFS over sync calls (cycle-safe, deterministic sorted edge order).
	seen := map[string]bool{name: true}
	type qItem struct {
		path []string
		edge SyncEdge
	}
	queue := []qItem{}
	directEdges := append([]SyncEdge(nil), spec.SyncCalls...)
	sort.Slice(directEdges, func(i, j int) bool { return directEdges[i].Target < directEdges[j].Target })
	for _, e := range directEdges {
		if !seen[e.Target] {
			seen[e.Target] = true
			queue = append(queue, qItem{path: []string{name, e.Target}, edge: e})
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		last := cur.path[len(cur.path)-1]
		dst, exists := top.Services[last]
		owner := dst.Owner
		if !exists {
			owner = "unknown"
			out.Warnings = append(out.Warnings, fmt.Sprintf("sync target %q is not defined in topology", last))
		}
		out.SyncDownstream = append(out.SyncDownstream, DownstreamRef{
			Path:            cur.path,
			Owner:           owner,
			Protocol:        cur.edge.Protocol,
			Endpoint:        cur.edge.Endpoint,
			MigrationState:  cur.edge.MigrationState,
			ReplacedByEvent: cur.edge.ReplacedByEvent,
		})
		if exists {
			nextEdges := append([]SyncEdge(nil), dst.SyncCalls...)
			sort.Slice(nextEdges, func(i, j int) bool { return nextEdges[i].Target < nextEdges[j].Target })
			for _, e := range nextEdges {
				if !seen[e.Target] {
					seen[e.Target] = true
					nextPath := append(cur.path[:len(cur.path):len(cur.path)], e.Target)
					queue = append(queue, qItem{path: nextPath, edge: e})
				}
			}
		}
	}
	// Upstream reverse callers.
	svcNames := sortedServiceNames(top.Services)
	for _, other := range svcNames {
		s := top.Services[other]
		for _, e := range s.SyncCalls {
			if e.Target == name {
				out.SyncUpstream = append(out.SyncUpstream, CallerRef{
					Service:         other,
					Owner:           s.Owner,
					Protocol:        e.Protocol,
					Endpoint:        e.Endpoint,
					MigrationState:  e.MigrationState,
					ReplacedByEvent: e.ReplacedByEvent,
				})
			}
		}
	}
	// Produced events + who consumes them.
	for _, prod := range spec.Produces {
		pi := ProducedImpact{EventEdge: prod}
		for _, other := range svcNames {
			s := top.Services[other]
			for _, cons := range s.Consumes {
				if strings.EqualFold(cons.Topic, prod.Topic) && strings.EqualFold(cons.Event, prod.Event) {
					pi.Consumers = append(pi.Consumers, EventConsumerRef{
						Service: other, Owner: s.Owner, Repo: s.Repo,
						Topic: cons.Topic, Event: cons.Event, ConsumerGroup: cons.ConsumerGroup,
						IdempotencyKey: cons.IdempotencyKey, DLQ: cons.DLQ, Ordering: cons.Ordering,
					})
				}
			}
		}
		if strings.EqualFold(spec.MigrationState, "dual_write") && !prod.Outbox {
			out.Warnings = append(out.Warnings, fmt.Sprintf("dual_write producer %q for %s has outbox=false (risk of DB/Kafka divergence)", name, prod.Event))
		}
		if prod.PartitionKey == "" {
			out.Warnings = append(out.Warnings, fmt.Sprintf("producer %q for %s has no partition_key declared", name, prod.Event))
		}
		out.Produces = append(out.Produces, pi)
	}
	// Consumed events + who produces them.
	for _, cons := range spec.Consumes {
		ci := ConsumedImpact{ConsumeEdge: cons}
		for _, other := range svcNames {
			s := top.Services[other]
			for _, prod := range s.Produces {
				if strings.EqualFold(prod.Topic, cons.Topic) && strings.EqualFold(prod.Event, cons.Event) {
					ci.Producers = append(ci.Producers, EventProducerRef{
						Service: other, Owner: s.Owner, Repo: s.Repo,
						Topic: prod.Topic, Event: prod.Event, Schema: prod.Schema,
						PartitionKey: prod.PartitionKey, Outbox: prod.Outbox, Delivery: prod.Delivery,
					})
				}
			}
		}
		if len(ci.Producers) == 0 {
			out.Warnings = append(out.Warnings, fmt.Sprintf("consumer %q reads %s (%s) with no producer in topology", name, cons.Event, cons.Topic))
		}
		if strings.TrimSpace(cons.IdempotencyKey) == "" {
			out.Warnings = append(out.Warnings, fmt.Sprintf("consumer %q for %s has no idempotency_key declared", name, cons.Event))
		}
		if strings.TrimSpace(cons.DLQ) == "" {
			out.Warnings = append(out.Warnings, fmt.Sprintf("consumer %q for %s has no DLQ declared", name, cons.Event))
		}
		out.Consumes = append(out.Consumes, ci)
	}
	out.Rules, out.Warnings = p.resolveLinkedRules(spec.Rules, out.Warnings)
	return out
}

func (p *Project) eventOrTopicImpact(top Topology, target string) (ImpactResult, bool) {
	svcNames := sortedServiceNames(top.Services)
	var producers []EventProducerRef
	var consumers []EventConsumerRef
	var replaced []CallerRef
	ruleSet := map[string]bool{}
	matchedTopic := false
	matchedEvent := false
	canonicalTarget := target

	for _, name := range svcNames {
		s := top.Services[name]
		involved := false
		for _, prod := range s.Produces {
			tMatch := strings.EqualFold(prod.Topic, target)
			eMatch := strings.EqualFold(prod.Event, target)
			if tMatch || eMatch {
				if tMatch {
					matchedTopic = true
					canonicalTarget = prod.Topic
				}
				if eMatch {
					matchedEvent = true
					canonicalTarget = prod.Event
				}
				involved = true
				producers = append(producers, EventProducerRef{
					Service: name, Owner: s.Owner, Repo: s.Repo,
					Topic: prod.Topic, Event: prod.Event, Schema: prod.Schema,
					PartitionKey: prod.PartitionKey, Outbox: prod.Outbox, Delivery: prod.Delivery,
				})
			}
		}
		for _, cons := range s.Consumes {
			tMatch := strings.EqualFold(cons.Topic, target)
			eMatch := strings.EqualFold(cons.Event, target)
			if tMatch || eMatch {
				if tMatch {
					matchedTopic = true
					canonicalTarget = cons.Topic
				}
				if eMatch {
					matchedEvent = true
					canonicalTarget = cons.Event
				}
				involved = true
				consumers = append(consumers, EventConsumerRef{
					Service: name, Owner: s.Owner, Repo: s.Repo,
					Topic: cons.Topic, Event: cons.Event, ConsumerGroup: cons.ConsumerGroup,
					IdempotencyKey: cons.IdempotencyKey, DLQ: cons.DLQ, Ordering: cons.Ordering,
				})
			}
		}
		for _, e := range s.SyncCalls {
			if strings.EqualFold(e.ReplacedByEvent, target) {
				matchedEvent = true
				canonicalTarget = e.ReplacedByEvent
				involved = true
				replaced = append(replaced, CallerRef{
					Service: name, Owner: s.Owner, Protocol: e.Protocol,
					Endpoint: e.Endpoint, MigrationState: e.MigrationState, ReplacedByEvent: e.ReplacedByEvent,
				})
			}
		}
		if involved {
			for _, rk := range s.Rules {
				ruleSet[rk] = true
			}
		}
	}
	if !matchedTopic && !matchedEvent {
		return ImpactResult{}, false
	}
	kind := "event"
	if matchedTopic && !matchedEvent {
		kind = "topic"
	}
	var warnings []string
	if len(producers) == 0 && len(consumers) > 0 {
		warnings = append(warnings, fmt.Sprintf("%s %q has consumers but no producer in topology", kind, canonicalTarget))
	}
	for _, prod := range producers {
		if prod.PartitionKey == "" {
			warnings = append(warnings, fmt.Sprintf("producer %q for %s has no partition_key declared", prod.Service, prod.Event))
		}
	}
	for _, cons := range consumers {
		if strings.TrimSpace(cons.IdempotencyKey) == "" {
			warnings = append(warnings, fmt.Sprintf("consumer %q for %s has no idempotency_key declared", cons.Service, cons.Event))
		}
		if strings.TrimSpace(cons.DLQ) == "" {
			warnings = append(warnings, fmt.Sprintf("consumer %q for %s has no DLQ declared", cons.Service, cons.Event))
		}
	}
	var ruleKeys []string
	for k := range ruleSet {
		ruleKeys = append(ruleKeys, k)
	}
	sort.Strings(ruleKeys)
	rules, warnings := p.resolveLinkedRules(ruleKeys, warnings)
	return ImpactResult{
		Kind:              kind,
		Target:            canonicalTarget,
		Producers:         producers,
		Consumers:         consumers,
		ReplacedSyncCalls: replaced,
		Rules:             rules,
		Warnings:          warnings,
	}, true
}

func (p *Project) resolveLinkedRules(keys []string, warnings []string) ([]RuleRef, []string) {
	if len(keys) == 0 {
		return nil, warnings
	}
	if !p.MemoryEnabled() {
		out := make([]RuleRef, 0, len(keys))
		for _, k := range keys {
			out = append(out, RuleRef{Key: k, State: "memory_disabled"})
		}
		return out, warnings
	}
	root, err := p.openMemory()
	if err != nil {
		return nil, append(warnings, "approved memory unavailable while resolving linked rules")
	}
	defer root.Close()
	out := make([]RuleRef, 0, len(keys))
	for _, rawKey := range keys {
		k := strings.TrimSpace(rawKey)
		if !validKey(k) {
			out = append(out, RuleRef{Key: k, State: "invalid_key"})
			warnings = append(warnings, fmt.Sprintf("topology references invalid rule key %q", k))
			continue
		}
		fact := p.checkedFact(root, k, false)
		out = append(out, RuleRef{
			Key:       fact.Key,
			State:     fact.State,
			Fact:      fact.Fact,
			Exception: fact.Exception,
			NeedsTest: fact.NeedsTest,
		})
		switch fact.State {
		case "stale", "missing", "unverified":
			warnings = append(warnings, fmt.Sprintf("linked rule %q is %s", k, fact.State))
		case "observed":
			warnings = append(warnings, fmt.Sprintf("linked rule %q is observed without regression test (write characterization test before changing)", k))
		}
	}
	return out, warnings
}

func sortedServiceNames(services map[string]ServiceSpec) []string {
	names := make([]string, 0, len(services))
	for name := range services {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (p *Project) auditTopology() []string {
	if !p.TopologyEnabled() {
		return nil
	}
	top, err := p.loadTopology()
	if err != nil {
		return []string{"topology error: " + err.Error()}
	}
	var issues []string
	svcNames := sortedServiceNames(top.Services)
	produced := map[string]bool{}
	consumed := map[string]bool{}
	for _, name := range svcNames {
		s := top.Services[name]
		if s.Repo != "" {
			p.mu.RLock()
			_, ok := p.repos[strings.ToLower(strings.TrimSpace(s.Repo))]
			p.mu.RUnlock()
			if !ok {
				issues = append(issues, fmt.Sprintf("service %q references unregistered repo %q", name, s.Repo))
			}
		}
		for _, e := range s.SyncCalls {
			if _, ok := top.Services[e.Target]; !ok {
				issues = append(issues, fmt.Sprintf("service %q sync_calls undefined target %q", name, e.Target))
			}
		}
		for _, prod := range s.Produces {
			id := strings.ToLower(prod.Topic + "\x00" + prod.Event)
			produced[id] = true
			if strings.EqualFold(s.MigrationState, "dual_write") && !prod.Outbox {
				issues = append(issues, fmt.Sprintf("service %q is dual_write on %s without outbox=true", name, prod.Event))
			}
			if strings.TrimSpace(prod.PartitionKey) == "" {
				issues = append(issues, fmt.Sprintf("service %q produces %s without partition_key", name, prod.Event))
			}
		}
		for _, cons := range s.Consumes {
			id := strings.ToLower(cons.Topic + "\x00" + cons.Event)
			consumed[id] = true
			if strings.TrimSpace(cons.IdempotencyKey) == "" {
				issues = append(issues, fmt.Sprintf("service %q consumes %s without idempotency_key", name, cons.Event))
			}
			if strings.TrimSpace(cons.DLQ) == "" {
				issues = append(issues, fmt.Sprintf("service %q consumes %s without dlq", name, cons.Event))
			}
		}
	}
	for id := range consumed {
		if !produced[id] {
			parts := strings.SplitN(id, "\x00", 2)
			issues = append(issues, fmt.Sprintf("event %s on topic %s has consumers but no producer", parts[1], parts[0]))
		}
	}
	sort.Strings(issues)
	return issues
}
