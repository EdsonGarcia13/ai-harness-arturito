package review

import (
	"encoding/json"
	"errors"
	"io/fs"
	"regexp"
	"sort"
	"strings"
)

type RouteInput struct {
	Task string `json:"task" jsonschema:"Short description of the missing project context. Omit secrets."`
}

type RouteResult struct {
	Mode   string         `json:"mode"`
	Reason string         `json:"reason"`
	Facts  []ReviewedFact `json:"facts,omitempty"`
	More   bool           `json:"more,omitempty"`
}

var versionTerm = regexp.MustCompile("^v[0-9]+$")
var camelBoundary = regexp.MustCompile("([a-z0-9])([A-Z])")
var routeAccents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u")
var aliases = map[string]string{
	"pedidos": "orders", "pedido": "orders", "order": "orders", "orden": "orders", "ordenes": "orders",
	"reembolso": "refund", "reembolsos": "refund", "refunds": "refund",
	"reintento": "retry", "reintentos": "retry", "reintentar": "retry", "retries": "retry", "retrying": "retry",
	"reprocesar": "replay", "reprocesamiento": "replay", "reproceso": "replay", "reproduccion": "replay",
	"limites": "limit", "limite": "limit", "limits": "limit", "umbral": "limit", "threshold": "limit",
	"duplicados": "duplicate", "duplicado": "duplicate", "duplicates": "duplicate",
	"dedup": "duplicate", "deduplication": "duplicate", "deduplicacion": "duplicate", "router": "routing",
	"entrega": "delivery", "espera": "delay", "backoff": "delay", "demora": "delay",
	"enrutamiento": "routing", "ruteo": "routing", "inventario": "stock", "inventory": "stock",
	"pagos": "payments", "pago": "payments", "payment": "payments", "esquema": "schema",
	"contrato": "contract", "reglas": "rule", "regla": "rule", "rules": "rule",
	"topico": "topic", "topicos": "topic", "topics": "topic",
	"productor": "producer", "productores": "producer", "producers": "producer",
	"consumidor": "consumer", "consumidores": "consumer", "consumers": "consumer",
	"particion": "partition", "particionado": "partition", "ordenamiento": "ordering",
	"microservicio": "service", "microservicios": "service", "servicios": "service", "services": "service",
}

func routeWords(s string, extra map[string]string) map[string]bool {
	s = camelBoundary.ReplaceAllString(s, "$1 $2")
	words := terms(routeAccents.Replace(strings.ToLower(s)))
	for word := range words {
		if a := aliases[word]; a != "" {
			words[a] = true
		}
		if a := extra[word]; a != "" {
			words[a] = true
		}
	}
	return words
}
func hasWord(words map[string]bool, options ...string) bool {
	for _, w := range options {
		if words[w] {
			return true
		}
	}
	return false
}
func versionOf(ws map[string]bool) string {
	found := ""
	for word := range ws {
		if versionTerm.MatchString(word) {
			if found != "" {
				return "multiple"
			}
			found = word
		}
	}
	return found
}

var normalizeVersion = regexp.MustCompile(`(?i)\b(?:version|versión|v)\s+([0-9]+)\b`)
var compoundVersion = regexp.MustCompile(`(?i)\bv[0-9]+(?:\.[0-9]|[-_][a-z0-9]|[a-z])`)
var surfaceTask = regexp.MustCompile(`\b(typo|typos|spelling|whitespace|indentation|ortografia|errata|sangria)\b`)
var genericTask = regexp.MustCompile(`^(what is|what are|que es|que son|explica en general|explain in general)\s`)
var dottedKey = regexp.MustCompile(`[a-z][a-z0-9_-]*(?:\.[a-z0-9_-]+)+`)

// Route uses only the current scope's rule names for selection. Proof and scope
// checks stay in Recall. Search hits and draft contents cannot become facts.
func (p *Project) Route(in RouteInput) (RouteResult, error) {
	text := strings.TrimSpace(in.Task)
	if text == "" || len(text) > 32768 {
		return RouteResult{}, errors.New("provide a task of 1 to 32768 bytes")
	}
	lower := routeAccents.Replace(strings.ToLower(text))
	for _, phrase := range []string{"sin arturito", "no uses arturito", "without arturito", "skip arturito", "do not use arturito"} {
		if strings.Contains(lower, phrase) {
			return RouteResult{Mode: "skip", Reason: "explicit_skip"}, nil
		}
	}
	p.mu.RLock()
	extraAliases := p.aliases
	p.mu.RUnlock()

	normalized := normalizeVersion.ReplaceAllString(text, "v$1")
	ws := routeWords(normalized, extraAliases)
	if surfaceTask.MatchString(lower) && !hasWord(ws, "behavior", "logic", "comportamiento", "logica", "policy", "rule", "implement", "implementa", "migration", "migracion") {
		return RouteResult{Mode: "skip", Reason: "editorial"}, nil
	}
	if genericTask.MatchString(strings.TrimLeft(lower, "¿ ")) && !hasWord(ws, "our", "this", "here", "current", "project", "proyecto", "nuestro", "nuestra", "aqui", "este", "esta", "actual", "arturito", "rule", "repository", "repositorio") && !dottedKey.MatchString(lower) && versionOf(ws) == "" {
		return RouteResult{Mode: "skip", Reason: "general_question"}, nil
	}
	if compoundVersion.MatchString(normalized) {
		if err := p.CheckSources(); err != nil {
			return RouteResult{}, err
		}
		return RouteResult{Mode: "mcp", Reason: "check_exact_version"}, nil
	}
	ver := versionOf(ws)
	if ver == "multiple" {
		if err := p.CheckSources(); err != nil {
			return RouteResult{}, err
		}
		return RouteResult{Mode: "mcp", Reason: "multiple_versions"}, nil
	}
	explicit := map[string]bool{}
	for _, k := range dottedKey.FindAllString(lower, -1) {
		explicit[k] = true
	}
	project := ver != "" || hasWord(ws, "rule", "contract", "schema", "outbox", "kafka", "topic", "producer", "consumer", "partition", "ordering", "business", "negocio", "legacy", "migracion", "migration", "dependencies", "dependencias", "impact", "impacto", "repository", "repositorio", "event", "evento", "rfc", "service", "servicio", "adr", "policy", "politica", "arturito", "architecture", "arquitectura", "project", "proyecto", "payments", "orders", "refund", "stock", "retry", "replay", "duplicate", "idempotencia", "idempotency", "routing", "dlq")
	if !project && p.TopologyEnabled() {
		for _, svc := range p.topologyServiceNames() {
			if ws[svc] {
				project = true
				break
			}
		}
	}
	fallback := RouteResult{Mode: "skip", Reason: "self_contained"}
	if project {
		if err := p.CheckSources(); err != nil {
			return RouteResult{}, err
		}
		fallback = RouteResult{Mode: "mcp", Reason: "discovery"}
	}
	if !p.MemoryEnabled() {
		return fallback, nil
	}
	root, err := p.openMemory()
	if err != nil {
		return RouteResult{}, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return RouteResult{}, errors.New("cannot list reviewed keys")
	}
	var keys []string
	versions := map[string]bool{}
	for _, e := range entries {
		key, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !e.Type().IsRegular() || !validKey(key) {
			continue
		}
		parts := strings.Split(key, ".")
		if !explicit[key] {
			if len(parts) < 2 || !ws[parts[0]] {
				continue
			}
			fallback = RouteResult{Mode: "mcp", Reason: "discovery"}
			matched := false
			for _, word := range strings.FieldsFunc(strings.Join(parts[1:], "."), func(r rune) bool { return r == '.' || r == '-' || r == '_' }) {
				if !versionTerm.MatchString(word) {
					if !ws[word] {
						matched = false
						break
					}
					matched = true
				}
			}
			if !matched {
				continue
			}
		}
		keyVer := versionOf(terms(key))
		if ver != "" && ver != keyVer {
			continue
		}
		if keyVer == "multiple" {
			continue
		}
		if !explicit[key] && keyVer != "" {
			versions[keyVer] = true
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		if fallback.Mode == "mcp" {
			if err := p.CheckSources(); err != nil {
				return RouteResult{}, err
			}
		}
		return fallback, nil
	}
	if len(versions) > 1 || len(keys) > 4 {
		if err := p.CheckSources(); err != nil {
			return RouteResult{}, err
		}
		return RouteResult{Mode: "mcp", Reason: "ambiguous_scope"}, nil
	}
	sort.Strings(keys)
	page, err := p.Recall(RecallInput{Keys: strings.Join(keys, ",")})
	if err != nil {
		return RouteResult{}, err
	}
	result := RouteResult{Mode: "preload", Reason: "reviewed_keys", Facts: page.Facts}
	hasIncomplete := false
	hasObserved := false
	for _, row := range page.Facts {
		switch row.State {
		case "reviewed":
		case "observed":
			hasObserved = true
		default:
			hasIncomplete = true
		}
	}
	if hasIncomplete {
		result.Mode = "verify"
		result.Reason = "incomplete_evidence"
	} else if hasObserved {
		result.Mode = "verify"
		result.Reason = "observed_rule_needs_test"
	}
	if raw, err := json.Marshal(result); err != nil || len(raw) > 3200 {
		return RouteResult{Mode: "mcp", Reason: "context_budget", More: true}, nil
	}
	return result, nil
}
