package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/fileutil"
)

const maxTopologyBytes = 256 << 10

type TopologyStatus string

const (
	TopologyUnconfigured TopologyStatus = "unconfigured"
	TopologyUnavailable  TopologyStatus = "unavailable"
	TopologyInvalid      TopologyStatus = "invalid"
	TopologyAvailable    TopologyStatus = "available"
)

func (s TopologyStatus) needsVerification() bool {
	return s == TopologyUnavailable || s == TopologyInvalid
}

var (
	errTopologyUnavailable  = errors.New("topology file unavailable")
	errTopologyUnconfigured = errors.New("topology is not configured in this profile")
)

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

// NeighborRuleRef surfaces a verified rule owned by a 1-hop affected neighbor
// in topology.json without requiring an extra recall call.
type NeighborRuleRef struct {
	Service   string `json:"service"`
	Relation  string `json:"relation"`
	Key       string `json:"key"`
	State     string `json:"state"`
	Fact      string `json:"fact,omitempty"`
	Exception string `json:"exception,omitempty"`
	NeedsTest bool   `json:"needs_test,omitempty"`
}

// ContractPointer points to a matching vault section by revision-pinned ref
// so the caller can open the exact contract via read_section without dumping
// full Markdown notes into trace_impact.
type ContractPointer struct {
	Entity  string `json:"entity"`
	Source  string `json:"source"`
	Heading string `json:"heading"`
	Ref     string `json:"ref"`
	Preview string `json:"preview"`
}

const (
	maxNeighborRules    = 8
	maxContractPointers = 6
)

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
	NeighborRules     []NeighborRuleRef  `json:"neighbor_rules,omitempty"`
	Contracts         []ContractPointer  `json:"contracts,omitempty"`
	Warnings          []string           `json:"warnings,omitempty"`
}

var validMigrationStates = map[string]bool{
	"": true, "legacy_sync": true, "dual_write": true, "shadow_consume": true, "cutover": true, "retired": true,
	"active": true, "migrating": true,
}

func loadTopologyFile(file string) (Topology, error) {
	f, err := fileutil.Open(file)
	if err != nil {
		return Topology{}, fmt.Errorf("%w: %w", errTopologyUnavailable, err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxTopologyBytes+1))
	if err != nil {
		return Topology{}, fmt.Errorf("%w: %w", errTopologyUnavailable, err)
	}
	if len(raw) > maxTopologyBytes {
		return Topology{}, errors.New("topology file exceeds 256 KiB")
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
		return Topology{}, errTopologyUnconfigured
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
	// Index only the opposite ends of this service's Kafka edges. Collect
	// each participating declaration once, including self-consumption.
	downstream := make(map[kafkaPair][]EventConsumerRef)
	upstream := make(map[kafkaPair][]EventProducerRef)
	for _, prod := range spec.Produces {
		downstream[kafkaKey(prod.Topic, prod.Event)] = nil
	}
	for _, cons := range spec.Consumes {
		upstream[kafkaKey(cons.Topic, cons.Event)] = nil
	}
	var producers []EventProducerRef
	var consumers []EventConsumerRef
	for _, other := range svcNames {
		s := top.Services[other]
		for _, prod := range s.Produces {
			id := kafkaKey(prod.Topic, prod.Event)
			_, related := upstream[id]
			if other == name || related {
				ref := producerRef(other, s, prod)
				producers = append(producers, ref)
				if related {
					upstream[id] = append(upstream[id], ref)
				}
			}
		}
		for _, cons := range s.Consumes {
			id := kafkaKey(cons.Topic, cons.Event)
			_, related := downstream[id]
			if other == name || related {
				ref := consumerRef(other, s, cons)
				consumers = append(consumers, ref)
				if related {
					downstream[id] = append(downstream[id], ref)
				}
			}
		}
	}
	for _, prod := range spec.Produces {
		out.Produces = append(out.Produces, ProducedImpact{EventEdge: prod, Consumers: downstream[kafkaKey(prod.Topic, prod.Event)]})
	}
	for _, cons := range spec.Consumes {
		out.Consumes = append(out.Consumes, ConsumedImpact{ConsumeEdge: cons, Producers: upstream[kafkaKey(cons.Topic, cons.Event)]})
	}
	out.Warnings = append(out.Warnings, kafkaWarnings(top, producers, consumers)...)
	out.Rules, out.Warnings = p.resolveLinkedRules(spec.Rules, out.Warnings)
	out.NeighborRules, out.Warnings = p.resolveNeighborRules(top, name, spec, out, out.Warnings)
	out.Contracts, out.Warnings = p.findVaultContracts(serviceContractEntities(name, spec), out.Warnings)
	return out
}

// Both dimensions matter: one topic can carry multiple event versions, and
// the same event can be published on more than one topic.
type kafkaPair struct{ topic, event string }

func kafkaKey(topic, event string) kafkaPair {
	return kafkaPair{strings.ToLower(topic), strings.ToLower(event)}
}

func producerRef(name string, s ServiceSpec, prod EventEdge) EventProducerRef {
	return EventProducerRef{
		Service: name, Owner: s.Owner, Repo: s.Repo,
		Topic: prod.Topic, Event: prod.Event, Schema: prod.Schema,
		PartitionKey: prod.PartitionKey, Outbox: prod.Outbox, Delivery: prod.Delivery,
	}
}

func consumerRef(name string, s ServiceSpec, cons ConsumeEdge) EventConsumerRef {
	return EventConsumerRef{
		Service: name, Owner: s.Owner, Repo: s.Repo,
		Topic: cons.Topic, Event: cons.Event, ConsumerGroup: cons.ConsumerGroup,
		IdempotencyKey: cons.IdempotencyKey, DLQ: cons.DLQ, Ordering: cons.Ordering,
	}
}

func kafkaWarnings(top Topology, producers []EventProducerRef, consumers []EventConsumerRef) []string {
	var warnings []string
	produced := make(map[kafkaPair]bool, len(producers))
	for _, prod := range producers {
		produced[kafkaKey(prod.Topic, prod.Event)] = true
		migration := top.Services[prod.Service].MigrationState
		if strings.EqualFold(strings.TrimSpace(migration), "dual_write") && !prod.Outbox {
			warnings = append(warnings, fmt.Sprintf("dual_write producer %q for %s has outbox=false (risk of DB/Kafka divergence) on topic %q", prod.Service, prod.Event, prod.Topic))
		}
		if strings.TrimSpace(prod.PartitionKey) == "" {
			warnings = append(warnings, fmt.Sprintf("producer %q for %s has no partition_key declared on topic %q", prod.Service, prod.Event, prod.Topic))
		}
	}
	for _, cons := range consumers {
		if !produced[kafkaKey(cons.Topic, cons.Event)] {
			warnings = append(warnings, fmt.Sprintf("consumer %q reads %s (%s) with no producer in topology", cons.Service, cons.Event, cons.Topic))
		}
		if strings.TrimSpace(cons.IdempotencyKey) == "" {
			warnings = append(warnings, fmt.Sprintf("consumer %q for %s has no idempotency_key declared on topic %q", cons.Service, cons.Event, cons.Topic))
		}
		if strings.TrimSpace(cons.DLQ) == "" {
			warnings = append(warnings, fmt.Sprintf("consumer %q for %s has no DLQ declared on topic %q", cons.Service, cons.Event, cons.Topic))
		}
	}
	sort.Strings(warnings)
	return slices.Compact(warnings)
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
				producers = append(producers, producerRef(name, s, prod))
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
				consumers = append(consumers, consumerRef(name, s, cons))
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
	warnings := kafkaWarnings(top, producers, consumers)
	var ruleKeys []string
	version := versionOf(terms(canonicalTarget))
	for k := range ruleSet {
		if compatibleRuleVersion(version, versionOf(terms(k))) {
			ruleKeys = append(ruleKeys, k)
		}
	}
	sort.Strings(ruleKeys)
	rules, warnings := p.resolveLinkedRules(ruleKeys, warnings)
	contracts, warnings := p.findVaultContracts(eventContractEntities(canonicalTarget, producers, consumers), warnings)
	return ImpactResult{
		Kind:              kind,
		Target:            canonicalTarget,
		Producers:         producers,
		Consumers:         consumers,
		ReplacedSyncCalls: replaced,
		Rules:             rules,
		Contracts:         contracts,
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

// resolveNeighborRules gathers verified rules from direct 1-hop neighbors
// (direct sync downstream/upstream, Kafka consumers of produced events, and
// Kafka producers of consumed events), skipping keys already present on the
// target service. Non-reviewed warnings are never suppressed even when capped.
func (p *Project) resolveNeighborRules(top Topology, target string, spec ServiceSpec, out ImpactResult, warnings []string) ([]NeighborRuleRef, []string) {
	own := make(map[string]bool, len(spec.Rules))
	for _, k := range spec.Rules {
		own[strings.TrimSpace(k)] = true
	}
	relByService := map[string][]string{}
	addNeighbor := func(svc, rel string) {
		if svc == "" || svc == target {
			return
		}
		if _, ok := top.Services[svc]; !ok {
			return
		}
		for _, existing := range relByService[svc] {
			if existing == rel {
				return
			}
		}
		relByService[svc] = append(relByService[svc], rel)
	}
	for _, e := range spec.SyncCalls {
		addNeighbor(e.Target, "sync_downstream")
	}
	for _, u := range out.SyncUpstream {
		addNeighbor(u.Service, "sync_upstream")
	}
	for _, prod := range out.Produces {
		for _, c := range prod.Consumers {
			addNeighbor(c.Service, "event_consumer")
		}
	}
	for _, cons := range out.Consumes {
		for _, pr := range cons.Producers {
			addNeighbor(pr.Service, "event_producer")
		}
	}
	if len(relByService) == 0 {
		return nil, warnings
	}
	neighborNames := make([]string, 0, len(relByService))
	for svc := range relByService {
		neighborNames = append(neighborNames, svc)
	}
	sort.Strings(neighborNames)

	type ruleOwner struct {
		services  []string
		relations []string
	}
	byKey := map[string]*ruleOwner{}
	var orderedKeys []string
	for _, svc := range neighborNames {
		rels := relByService[svc]
		sort.Strings(rels)
		relTag := strings.Join(rels, ",")
		for _, rawKey := range top.Services[svc].Rules {
			k := strings.TrimSpace(rawKey)
			if k == "" || own[k] {
				continue
			}
			entry, exists := byKey[k]
			if !exists {
				entry = &ruleOwner{}
				byKey[k] = entry
				orderedKeys = append(orderedKeys, k)
			}
			entry.services = append(entry.services, svc)
			entry.relations = append(entry.relations, relTag)
		}
	}
	if len(orderedKeys) == 0 {
		return nil, warnings
	}
	sort.Strings(orderedKeys)

	refs := make([]NeighborRuleRef, 0, len(orderedKeys))
	if !p.MemoryEnabled() {
		for _, k := range orderedKeys {
			owner := byKey[k]
			refs = append(refs, NeighborRuleRef{
				Service:  strings.Join(owner.services, ", "),
				Relation: uniqueJoin(owner.relations, ", "),
				Key:      k,
				State:    "memory_disabled",
			})
		}
	} else {
		root, err := p.openMemory()
		if err != nil {
			return nil, append(warnings, "approved memory unavailable while resolving 1-hop neighbor rules")
		}
		defer root.Close()
		for _, k := range orderedKeys {
			owner := byKey[k]
			svcList := strings.Join(owner.services, ", ")
			relList := uniqueJoin(owner.relations, ", ")
			if !validKey(k) {
				refs = append(refs, NeighborRuleRef{
					Service:  svcList,
					Relation: relList,
					Key:      k,
					State:    "invalid_key",
				})
				warnings = append(warnings, fmt.Sprintf("neighbor %q references invalid rule key %q", strings.Join(owner.services, ","), k))
				continue
			}
			fact := p.checkedFact(root, k, false)
			keyOut := fact.Key
			if keyOut == "" {
				keyOut = k
			}
			refs = append(refs, NeighborRuleRef{
				Service:   svcList,
				Relation:  relList,
				Key:       keyOut,
				State:     fact.State,
				Fact:      fact.Fact,
				Exception: fact.Exception,
				NeedsTest: fact.NeedsTest,
			})
			svcLabel := strings.Join(owner.services, ",")
			switch fact.State {
			case "stale", "missing", "unverified":
				warnings = append(warnings, fmt.Sprintf("1-hop neighbor %q rule %q is %s", svcLabel, k, fact.State))
			case "observed":
				warnings = append(warnings, fmt.Sprintf("1-hop neighbor %q rule %q is observed without regression test", svcLabel, k))
			}
		}
	}

	// Keep output compact: prioritize non-reviewed rules if capping, preserving deterministic order.
	if len(refs) > maxNeighborRules {
		sort.SliceStable(refs, func(i, j int) bool {
			iWarn := refs[i].State != "reviewed"
			jWarn := refs[j].State != "reviewed"
			if iWarn != jWarn {
				return iWarn
			}
			return refs[i].Key < refs[j].Key
		})
		warnings = append(warnings, fmt.Sprintf("showing %d of %d 1-hop neighbor rules (inspect individual neighbors for the rest)", maxNeighborRules, len(refs)))
		refs = refs[:maxNeighborRules]
	}
	return refs, warnings
}

func uniqueJoin(items []string, sep string) string {
	seen := make(map[string]bool, len(items))
	var out []string
	for _, item := range items {
		for _, part := range strings.Split(item, ",") {
			part = strings.TrimSpace(part)
			if part != "" && !seen[part] {
				seen[part] = true
				out = append(out, part)
			}
		}
	}
	sort.Strings(out)
	return strings.Join(out, sep)
}

func serviceContractEntities(name string, spec ServiceSpec) []string {
	var raw []string
	raw = append(raw, name)
	for _, prod := range spec.Produces {
		raw = append(raw, prod.Event, prod.Topic)
	}
	for _, cons := range spec.Consumes {
		raw = append(raw, cons.Event, cons.Topic)
	}
	for _, e := range spec.SyncCalls {
		raw = append(raw, e.ReplacedByEvent)
	}
	return dedupEntities(raw)
}

func eventContractEntities(canonicalTarget string, producers []EventProducerRef, consumers []EventConsumerRef) []string {
	var raw []string
	raw = append(raw, canonicalTarget)
	for _, pr := range producers {
		raw = append(raw, pr.Event, pr.Topic, pr.Service)
	}
	for _, c := range consumers {
		raw = append(raw, c.Event, c.Topic, c.Service)
	}
	return dedupEntities(raw)
}

func dedupEntities(raw []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range raw {
		v := strings.TrimSpace(item)
		if v == "" {
			continue
		}
		k := strings.ToLower(v)
		if !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	return out
}

func headingMatchesEntity(heading, entity string) (exact bool, ok bool) {
	h := strings.TrimSpace(heading)
	e := strings.TrimSpace(entity)
	if h == "" || e == "" {
		return false, false
	}
	// Strip inline code backticks common in Markdown contract headings (e.g. "## `OrderPlaced.v1` - Contract").
	hNorm := foldSpanish(strings.TrimPrefix(h, "`"))
	eNorm := foldSpanish(e)
	if strings.TrimSuffix(hNorm, "`") == eNorm {
		return true, true
	}
	if len(eNorm) < 3 || len(hNorm) <= len(eNorm) {
		return false, false
	}
	if !strings.HasPrefix(hNorm, eNorm) {
		return false, false
	}
	rest := strings.TrimPrefix(hNorm[len(eNorm):], "`")
	if rest == "" {
		return true, true
	}
	switch rest[0] {
	case ' ', ':', '-', '/', '(', '[', '\t':
		return false, true
	}
	// Handle em-dash / en-dash UTF-8 prefixes (e.g. "OrderPlaced.v1\u2014Contract").
	if strings.HasPrefix(rest, "\u2014") || strings.HasPrefix(rest, "\u2013") {
		return false, true
	}
	return false, false
}

// findVaultContracts scans vault headings in pure Go (no embeddings) and returns
// compact revision-pinned pointers to sections matching impacted entities.
func (p *Project) findVaultContracts(entities []string, warnings []string) ([]ContractPointer, []string) {
	if p.notes.Files == nil || len(entities) == 0 {
		return nil, warnings
	}
	type scored struct {
		ptr   ContractPointer
		exact bool
	}
	seenRef := map[string]bool{}
	var matches []scored
	err := p.notes.walk(func(s part) {
		if strings.TrimSpace(s.heading) == "" || seenRef[s.ref] {
			return
		}
		for _, entity := range entities {
			exact, ok := headingMatchesEntity(s.heading, entity)
			if ok {
				seenRef[s.ref] = true
				matches = append(matches, scored{
					ptr: ContractPointer{
						Entity:  entity,
						Source:  s.source,
						Heading: clip(s.heading, 100),
						Ref:     s.ref,
						Preview: clip(s.body, previewSize),
					},
					exact: exact,
				})
				return
			}
		}
	})
	if err != nil {
		return nil, append(warnings, "vault contract lookup skipped: "+err.Error())
	}
	if len(matches) == 0 {
		return nil, warnings
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].exact != matches[j].exact {
			return matches[i].exact
		}
		if matches[i].ptr.Entity != matches[j].ptr.Entity {
			return matches[i].ptr.Entity < matches[j].ptr.Entity
		}
		if matches[i].ptr.Source != matches[j].ptr.Source {
			return matches[i].ptr.Source < matches[j].ptr.Source
		}
		return matches[i].ptr.Heading < matches[j].ptr.Heading
	})
	if len(matches) > maxContractPointers {
		matches = matches[:maxContractPointers]
	}
	out := make([]ContractPointer, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.ptr)
	}
	return out, warnings
}

// matchTopologyTargets finds topology services, topics, or events explicitly
// mentioned in a task prompt (including hyphenated/dotted names) and returns
// the canonical target names, directly linked rule keys and file status.
func (p *Project) matchTopologyTargets(text string) ([]string, []string, TopologyStatus) {
	top, err := p.loadTopology()
	if errors.Is(err, errTopologyUnconfigured) {
		return nil, nil, TopologyUnconfigured
	}
	if errors.Is(err, errTopologyUnavailable) {
		return nil, nil, TopologyUnavailable
	}
	if err != nil {
		return nil, nil, TopologyInvalid
	}
	lower := foldSpanish(text)
	targetSet := map[string]string{}
	ruleSet := map[string]bool{}
	svcNames := sortedServiceNames(top.Services)
	for _, name := range svcNames {
		spec := top.Services[name]
		matchedSvc := containsEntityToken(lower, foldSpanish(name))
		if matchedSvc {
			targetSet[strings.ToLower(name)] = name
			for _, rk := range spec.Rules {
				if k := strings.TrimSpace(rk); k != "" {
					ruleSet[k] = true
				}
			}
		}
		for _, prod := range spec.Produces {
			hitTopic := containsEntityToken(lower, foldSpanish(prod.Topic))
			hitEvent := containsEntityToken(lower, foldSpanish(prod.Event))
			if hitTopic {
				targetSet[strings.ToLower(prod.Topic)] = prod.Topic
			}
			if hitEvent {
				targetSet[strings.ToLower(prod.Event)] = prod.Event
			}
			if hitTopic || hitEvent {
				for _, rk := range spec.Rules {
					if k := strings.TrimSpace(rk); k != "" {
						ruleSet[k] = true
					}
				}
			}
		}
		for _, cons := range spec.Consumes {
			hitTopic := containsEntityToken(lower, foldSpanish(cons.Topic))
			hitEvent := containsEntityToken(lower, foldSpanish(cons.Event))
			if hitTopic {
				targetSet[strings.ToLower(cons.Topic)] = cons.Topic
			}
			if hitEvent {
				targetSet[strings.ToLower(cons.Event)] = cons.Event
			}
			if hitTopic || hitEvent {
				for _, rk := range spec.Rules {
					if k := strings.TrimSpace(rk); k != "" {
						ruleSet[k] = true
					}
				}
			}
		}
		for _, e := range spec.SyncCalls {
			if e.ReplacedByEvent != "" && containsEntityToken(lower, foldSpanish(e.ReplacedByEvent)) {
				targetSet[strings.ToLower(e.ReplacedByEvent)] = e.ReplacedByEvent
				for _, rk := range spec.Rules {
					if k := strings.TrimSpace(rk); k != "" {
						ruleSet[k] = true
					}
				}
			}
		}
	}
	if len(targetSet) == 0 {
		return nil, nil, TopologyAvailable
	}
	targets := make([]string, 0, len(targetSet))
	for _, v := range targetSet {
		targets = append(targets, v)
	}
	sort.Strings(targets)
	rules := make([]string, 0, len(ruleSet))
	for k := range ruleSet {
		rules = append(rules, k)
	}
	sort.Strings(rules)
	return targets, rules, TopologyAvailable
}

func isIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

// containsEntityToken matches needle inside haystack only at identifier
// boundaries so dotted rule keys (orders.v1.retry) or substrings (reorders)
// do not false-match service names (orders), while sentence-final punctuation
// ("Update orders.") still matches.
func containsEntityToken(haystack, needle string) bool {
	if needle == "" || len(needle) > len(haystack) {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(haystack[offset:], needle)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(needle)
		leftOK := start == 0 || (!isIdentByte(haystack[start-1]) && haystack[start-1] != '.')
		rightOK := end == len(haystack)
		if !rightOK {
			next := haystack[end]
			if !isIdentByte(next) {
				if next != '.' {
					rightOK = true
				} else {
					// A trailing period followed by whitespace/EOF is punctuation, not a dotted key.
					rightOK = end+1 == len(haystack) || !isIdentByte(haystack[end+1])
				}
			}
		}
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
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
	produced := map[kafkaPair]bool{}
	consumed := map[kafkaPair]bool{}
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
			produced[kafkaKey(prod.Topic, prod.Event)] = true
			if strings.EqualFold(s.MigrationState, "dual_write") && !prod.Outbox {
				issues = append(issues, fmt.Sprintf("service %q is dual_write on %s without outbox=true", name, prod.Event))
			}
			if strings.TrimSpace(prod.PartitionKey) == "" {
				issues = append(issues, fmt.Sprintf("service %q produces %s without partition_key", name, prod.Event))
			}
		}
		for _, cons := range s.Consumes {
			consumed[kafkaKey(cons.Topic, cons.Event)] = true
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
			issues = append(issues, fmt.Sprintf("event %s on topic %s has consumers but no producer", id.event, id.topic))
		}
	}
	sort.Strings(issues)
	return issues
}
