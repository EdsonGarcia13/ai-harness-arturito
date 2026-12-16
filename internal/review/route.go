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
	Mode            string         `json:"mode"`
	Reason          string         `json:"reason"`
	Facts           []ReviewedFact `json:"facts,omitempty"`
	TopologyStatus  TopologyStatus `json:"topology_status,omitempty"`
	TopologyTargets []string       `json:"topology_targets,omitempty"`
	More            bool           `json:"more,omitempty"`
}

var versionTerm = regexp.MustCompile("^v[0-9]+$")
var camelBoundary = regexp.MustCompile("([a-z0-9])([A-Z])")
var routeAccents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n")
var bilingualStop = map[string]bool{
	"a": true, "al": true, "ante": true, "con": true, "como": true, "de": true, "del": true,
	"el": true, "en": true, "es": true, "esta": true, "este": true, "la": true, "las": true,
	"lo": true, "los": true, "me": true, "mi": true, "o": true, "para": true, "por": true,
	"que": true, "se": true, "si": true, "sin": true, "su": true, "un": true, "una": true, "y": true,
	"an": true, "and": true, "are": true, "at": true, "can": true, "do": true, "does": true,
	"for": true, "from": true, "how": true, "i": true, "in": true, "is": true, "it": true,
	"my": true, "of": true, "on": true, "or": true, "our": true, "should": true, "the": true,
	"to": true, "what": true, "when": true, "where": true, "which": true, "with": true, "would": true,
}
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
	"pagos": "payments", "pago": "payments", "payment": "payments",
	"esquema": "schema", "esquemas": "schema", "schemas": "schema",
	"contrato": "contract", "contratos": "contract", "contracts": "contract",
	"reglas": "rule", "regla": "rule", "rules": "rule",
	"politica": "policy", "politicas": "policy", "policies": "policy",
	"topico": "topic", "topicos": "topic", "topics": "topic",
	"productor": "producer", "productores": "producer", "producers": "producer",
	"consumidor": "consumer", "consumidores": "consumer", "consumers": "consumer",
	"particion": "partition", "particiones": "partition", "particionado": "partition", "partitions": "partition",
	"ordenamiento": "ordering", "ordenado": "ordering",
	"microservicio": "service", "microservicios": "service", "servicio": "service", "servicios": "service", "services": "service",
	"evento": "event", "eventos": "event", "events": "event",
	"mensaje": "message", "mensajes": "message", "messages": "message",
	"cola": "queue", "colas": "queue", "queues": "queue",
	"idempotencia": "idempotency", "idempotente": "idempotency",
	"excepcion": "exception", "excepciones": "exception", "exceptions": "exception",
	"dependencia": "dependency", "dependencias": "dependency", "dependencies": "dependency",
	"impacto": "impact", "migracion": "migration", "migraciones": "migration", "migrar": "migration",
	"sincrono": "sync", "sincronico": "sync", "sincrona": "sync", "synchronous": "sync",
	"asincrono": "async", "asincronico": "async", "asincrona": "async", "asynchronous": "async",
	"transaccion": "transaction", "transacciones": "transaction", "transactions": "transaction",
	"moneda": "currency", "divisa": "currency", "centavos": "cents",
	"redondeo": "rounding", "impuesto": "tax", "impuestos": "tax", "factura": "billing", "facturacion": "billing",
	"regresion": "regression", "regresiones": "regression",
	"despliegue": "deploy", "desplegar": "deploy", "deployment": "deploy",
	"compatibilidad": "compatibility", "caracterizacion": "characterization",
	"autenticacion": "auth", "autorizacion": "auth", "permiso": "permission", "permisos": "permission",
	"arquitectura": "architecture", "negocio": "business", "proyecto": "project", "repositorio": "repository",
}

func foldSpanish(s string) string {
	return routeAccents.Replace(strings.ToLower(s))
}

func bilingualTerms(s string, extra map[string]string, dropStop bool) map[string]bool {
	s = camelBoundary.ReplaceAllString(s, "$1 $2")
	raw := terms(foldSpanish(s))
	out := make(map[string]bool, len(raw)*2)
	for word := range raw {
		if dropStop && bilingualStop[word] {
			continue
		}
		out[word] = true
		if a := aliases[word]; a != "" {
			out[a] = true
		}
		if a := extra[word]; a != "" {
			out[a] = true
		}
	}
	if len(out) == 0 && len(raw) > 0 {
		return raw
	}
	return out
}

func routeWords(s string, extra map[string]string) map[string]bool {
	return bilingualTerms(s, extra, false)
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

// Unversioned topology constraints apply across versions.
func compatibleRuleVersion(target, rule string) bool {
	return rule != "multiple" && (rule == "" || target == "" || target == rule)
}

var normalizeVersion = regexp.MustCompile(`(?i)\b(?:version|versión|v)\s+([0-9]+)\b`)
var compoundVersion = regexp.MustCompile(`(?i)\bv[0-9]+(?:\.[0-9]|[-_][a-z0-9]|[a-z])`)

// Only unambiguous single-target copy edits can skip reviewed evidence.
// Mixed requests must reach rule matching, even with an unfamiliar verb.
var editorialOnly = regexp.MustCompile(`^(?:(?:fix|correct|corrige|arregla)\s+)?(?:(?:a|the|un|una|la)\s+)?(?:typos?|spelling|whitespace|indentation|ortografia|errata|sangria)(?:\s+(?:in|of|de|en)\s+[\pL\pN_./-]+)?[.!]?$`)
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
	if err := p.maybeReloadProfile(); err != nil {
		return RouteResult{}, err
	}
	targets, keys, status := p.matchTopologyTargets(text)
	result, err := p.routeEvidence(text, lower, targets, keys)
	if err != nil {
		return RouteResult{}, err
	}
	result.TopologyStatus = status
	if status.needsVerification() {
		// A failed lookup cannot rule out a service match. Keep independent
		// evidence and any more specific verification or version reason.
		if result.Mode == "skip" {
			if err := p.CheckSources(); err != nil {
				return RouteResult{}, err
			}
		}
		if result.Mode == "skip" || result.Mode == "preload" || result.Reason == "discovery" {
			result.Reason = "topology_" + string(status)
		}
		result.Mode = "verify"
	}
	return result.withinBudget(), nil
}

func (p *Project) routeEvidence(text, lower string, topTargets, topRuleKeys []string) (RouteResult, error) {
	p.mu.RLock()
	extraAliases := p.aliases
	p.mu.RUnlock()

	normalized := normalizeVersion.ReplaceAllString(text, "v$1")
	ws := routeWords(normalized, extraAliases)
	editorial := editorialOnly.MatchString(lower)
	isGeneric := genericTask.MatchString(strings.TrimLeft(lower, "¿ ")) &&
		len(topTargets) == 0 &&
		!hasWord(ws, "our", "this", "here", "current", "project", "nuestro", "nuestra", "aqui", "este", "esta", "actual", "arturito", "rule", "repository") &&
		!dottedKey.MatchString(lower) &&
		versionOf(ws) == ""
	if isGeneric && !p.MemoryEnabled() {
		return RouteResult{Mode: "skip", Reason: "general_question"}, nil
	}
	if compoundVersion.MatchString(normalized) {
		if err := p.CheckSources(); err != nil {
			return RouteResult{}, err
		}
		return RouteResult{Mode: "mcp", Reason: "check_exact_version", TopologyTargets: topTargets}, nil
	}
	ver := versionOf(ws)
	if ver == "multiple" {
		if err := p.CheckSources(); err != nil {
			return RouteResult{}, err
		}
		return RouteResult{Mode: "mcp", Reason: "multiple_versions", TopologyTargets: topTargets}, nil
	}
	explicit := map[string]bool{}
	for _, k := range dottedKey.FindAllString(lower, -1) {
		explicit[k] = true
	}
	project := !isGeneric && (len(topTargets) > 0 || ver != "" || hasWord(ws, "rule", "contract", "schema", "outbox", "kafka", "topic", "producer", "consumer", "partition", "ordering", "business", "legacy", "migration", "dependency", "impact", "repository", "event", "message", "queue", "rfc", "service", "adr", "policy", "arturito", "architecture", "project", "payments", "orders", "refund", "stock", "retry", "replay", "duplicate", "idempotency", "routing", "dlq", "sync", "async", "transaction", "regression", "billing", "rounding"))
	fallback := RouteResult{Mode: "skip", Reason: "self_contained"}
	if editorial {
		fallback = RouteResult{Mode: "skip", Reason: "editorial"}
	} else if isGeneric {
		fallback = RouteResult{Mode: "skip", Reason: "general_question"}
	} else if len(topTargets) > 0 {
		fallback = RouteResult{Mode: "mcp", Reason: "topology_match", TopologyTargets: topTargets}
	} else if project {
		fallback = RouteResult{Mode: "mcp", Reason: "discovery"}
	}
	if !p.MemoryEnabled() {
		if fallback.Mode == "mcp" {
			return fallback, p.CheckSources()
		}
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
			if !editorial && !isGeneric && len(topTargets) == 0 {
				fallback = RouteResult{Mode: "mcp", Reason: "discovery"}
			}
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
			if isGeneric {
				fallback = RouteResult{Mode: "mcp", Reason: "discovery", TopologyTargets: topTargets}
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
	seenKey := make(map[string]bool, len(keys))
	for _, k := range keys {
		seenKey[k] = true
	}
	for _, tk := range topRuleKeys {
		if seenKey[tk] || !validKey(tk) {
			continue
		}
		keyVer := versionOf(terms(tk))
		if !compatibleRuleVersion(ver, keyVer) {
			continue
		}
		if keyVer != "" {
			versions[keyVer] = true
		}
		seenKey[tk] = true
		keys = append(keys, tk)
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
		return RouteResult{Mode: "mcp", Reason: "ambiguous_scope", TopologyTargets: topTargets}, nil
	}
	sort.Strings(keys)
	page, err := p.Recall(RecallInput{Keys: strings.Join(keys, ",")})
	if err != nil {
		return RouteResult{}, err
	}
	result := RouteResult{Mode: "preload", Reason: "reviewed_keys", Facts: page.Facts, TopologyTargets: topTargets}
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
	if editorial && result.Mode == "preload" {
		return RouteResult{Mode: "skip", Reason: "editorial"}, nil
	}
	return result, nil
}

func (result RouteResult) withinBudget() RouteResult {
	if len(result.Facts) == 0 {
		return result
	}
	if raw, err := json.Marshal(result); err != nil || len(raw) > 3200 {
		// A budget limit may defer evidence retrieval, never the warning.
		result.More = true
		facts := result.Facts
		result.Facts = nil
		if result.Mode == "verify" {
			for _, f := range facts {
				if f.State != "reviewed" {
					result.Facts = append(result.Facts, ReviewedFact{Key: f.Key, State: f.State, NeedsTest: f.NeedsTest})
				}
			}
		} else {
			result.Mode, result.Reason = "mcp", "context_budget"
		}
	}
	return result
}

// Compact removes repeated field names only. Never flatten an uncertain claim
// or drop exceptions, source paths, external refs or review timestamps.
func (r RouteResult) Compact() any {
	if r.Mode != "preload" || len(r.Facts) == 0 {
		return r
	}
	at := r.Facts[0].Reviewed
	refs := false
	for _, f := range r.Facts {
		if f.State != "reviewed" {
			return r
		}
		if f.Reviewed != at {
			at = ""
		}
		refs = refs || f.Refs != ""
	}
	fields := []string{"key", "fact", "exception", "source", "test"}
	if at == "" {
		fields = append(fields, "reviewed_at")
	}
	if refs {
		fields = append(fields, "refs")
	}
	rows := make([][]string, 0, len(r.Facts))
	for _, f := range r.Facts {
		row := []string{f.Key, f.Fact, f.Exception, f.Source, f.Test}
		if at == "" {
			row = append(row, f.Reviewed)
		}
		if refs {
			row = append(row, f.Refs)
		}
		rows = append(rows, row)
	}
	return struct {
		Mode            string         `json:"mode"`
		At              string         `json:"reviewed_at,omitempty"`
		TopologyStatus  TopologyStatus `json:"topology_status,omitempty"`
		TopologyTargets []string       `json:"topology_targets,omitempty"`
		Fields          []string       `json:"fields"`
		Rows            [][]string     `json:"reviewed"`
	}{r.Mode, at, r.TopologyStatus, r.TopologyTargets, fields, rows}
}
