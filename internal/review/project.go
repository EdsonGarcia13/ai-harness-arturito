package review

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/fileutil"
)

//go:embed project.py
var projectEncoder string

const maxProfileBytes = 65536

type Project struct {
	extractMu     sync.Mutex
	extracted     map[string]observation
	mu            sync.RWMutex
	profilePath   string
	profileDir    string
	vaultPath     string
	profileDigest [sha256.Size]byte
	keywordsOnly  bool
	memoryDir     string
	memoryID      string
	topologyPath  string
	root          *os.Root
	notes         Notes
	cache         string
	repos         map[string]RepoConfig
	checks        []SourceCheck
	watches       []SourceWatch
	aliases       map[string]string
}

type profile struct {
	Memory   string            `json:"memory,omitempty"`
	Vault    string            `json:"vault"`
	Model    string            `json:"model"`
	Cache    bool              `json:"cache"`
	Topology string            `json:"topology,omitempty"`
	Repos    []RepoConfig      `json:"repos,omitempty"`
	Checks   []SourceCheck     `json:"checks,omitempty"`
	Watches  []SourceWatch     `json:"watches,omitempty"`
	Aliases  map[string]string `json:"aliases,omitempty"`
}

func canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func readProfile(path string) ([]byte, error) {
	f, err := fileutil.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxProfileBytes+1))
	if err != nil || len(raw) > maxProfileBytes {
		return nil, fmt.Errorf("profile unreadable or exceeds %d bytes", maxProfileBytes)
	}
	return raw, nil
}

func decodeProfile(raw []byte) (profile, error) {
	var cfg profile
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	dec.DisallowUnknownFields()
	if len(raw) > maxProfileBytes || dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(cfg.Vault) == "" || (cfg.Model != "" && cfg.Model != "gemma2" && cfg.Model != "none") {
		return profile{}, errors.New("invalid profile: specify vault, optional model gemma2 or none, cache, repos, topology, checks, watches and aliases")
	}
	return cfg, nil
}

func parseProfileFile(path string) (profile, [sha256.Size]byte, error) {
	raw, err := readProfile(path)
	if err != nil {
		return profile{}, [sha256.Size]byte{}, err
	}
	cfg, err := decodeProfile(raw)
	return cfg, sha256.Sum256(raw), err
}

func resolveVault(dir, path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return canonical(path)
}

// Profiles are trusted local configuration. Only the operator chooses a root.
func OpenProject(file string) (*Project, error) {
	path, err := canonical(file)
	if err != nil {
		return nil, errors.New("cannot locate project profile")
	}
	cfg, digest, err := parseProfileFile(path)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	vault, err := resolveVault(dir, cfg.Vault)
	if err != nil {
		return nil, errors.New("cannot locate project vault")
	}
	if rel, e := filepath.Rel(vault, dir); e == nil && filepath.IsLocal(rel) {
		return nil, errors.New("keep profiles outside the vault")
	}
	p := &Project{
		profilePath:   path,
		profileDir:    dir,
		vaultPath:     vault,
		profileDigest: digest,
		checks:        cfg.Checks,
		watches:       cfg.Watches,
		keywordsOnly:  cfg.Model == "none",
	}
	if cfg.Memory != "" {
		if !memoryIDPattern.MatchString(cfg.Memory) {
			return nil, errors.New("invalid memory scope")
		}
		p.memoryID = cfg.Memory
		p.memoryDir = filepath.Join(dir, "memory", cfg.Memory, "approved")
		if rel, e := filepath.Rel(filepath.Join(dir, "memory"), vault); e == nil && filepath.IsLocal(rel) {
			return nil, errors.New("keep memory outside the vault")
		}
	}
	if err := p.applyDynamicConfig(dir, vault, cfg); err != nil {
		return nil, err
	}
	scope := path + "\x00" + vault
	if cfg.Cache && !p.keywordsOnly {
		folder := filepath.Join(dir, ".arturito-cache")
		if rel, e := filepath.Rel(folder, vault); e == nil && filepath.IsLocal(rel) {
			return nil, errors.New("vault overlaps cache directory")
		}
		if err := os.Mkdir(folder, 0700); err != nil && !os.IsExist(err) {
			return nil, err
		}
		actual, e := canonical(folder)
		if e != nil || actual != folder {
			return nil, errors.New("cache must be a local directory without redirects")
		}
		key := sha256.Sum256([]byte(scope + "\x00gemma2"))
		p.cache = filepath.Join(folder, fmt.Sprintf("%x.sqlite3", key[:16]))
		if fi, e := os.Lstat(p.cache); e == nil && !fi.Mode().IsRegular() || e != nil && !os.IsNotExist(e) {
			return nil, errors.New("invalid cache file")
		}
	}
	p.root, err = os.OpenRoot(vault)
	if err != nil {
		return nil, err
	}
	p.notes = Notes{Files: p.root.FS(), scope: scope}
	return p, nil
}

func (p *Project) applyDynamicConfig(dir, vault string, cfg profile) error {
	if err := p.prepareRepos(dir, cfg.Repos); err != nil {
		return err
	}
	p.checks = cfg.Checks
	if err := p.prepareChecks(dir); err != nil {
		return err
	}
	p.watches = cfg.Watches
	if err := p.prepareWatches(dir); err != nil {
		return err
	}
	p.topologyPath = ""
	if strings.TrimSpace(cfg.Topology) != "" {
		top := cfg.Topology
		if !filepath.IsAbs(top) {
			top = filepath.Join(dir, top)
		}
		top = filepath.Clean(top)
		if vault != "" {
			if rel, e := filepath.Rel(vault, top); e == nil && filepath.IsLocal(rel) {
				return errors.New("keep topology outside the vault")
			}
		}
		p.topologyPath = top
	}
	p.aliases = normalizeAliases(cfg.Aliases)
	return nil
}

func normalizeAliases(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		lk := strings.TrimSpace(routeAccents.Replace(strings.ToLower(k)))
		lv := strings.TrimSpace(routeAccents.Replace(strings.ToLower(v)))
		if lk != "" && lv != "" {
			out[lk] = lv
		}
	}
	return out
}

// maybeReloadProfile refreshes checks, watches, repos, topology, and aliases
// when the operator updates the profile on disk so long-lived MCP sessions stay current.
func (p *Project) maybeReloadProfile() error {
	if p.profilePath == "" {
		return nil
	}
	// A profile can be replaced without changing its timestamp. Hash the
	// bounded file and only decode/rebuild bindings when its contents change.
	p.mu.Lock()
	defer p.mu.Unlock()
	raw, err := readProfile(p.profilePath)
	if err != nil {
		return errors.New("project profile unavailable")
	}
	digest := sha256.Sum256(raw)
	if digest == p.profileDigest {
		return nil
	}
	cfg, err := decodeProfile(raw)
	if err != nil {
		return err
	}
	if len(p.repos) > 0 && len(cfg.Repos) == 0 {
		return errors.New("repository binding removed: restart MCP after reviewing this profile")
	}
	if (cfg.Model == "none") != p.keywordsOnly || (cfg.Cache && cfg.Model != "none") != (p.cache != "") {
		return errors.New("profile search configuration changed: reopen the project")
	}
	if cfg.Memory != p.memoryID {
		return errors.New("profile memory scope changed: restart MCP to switch projects")
	}
	// Notes, revision refs and the semantic cache belong to the opened vault.
	vault, err := resolveVault(p.profileDir, cfg.Vault)
	if err != nil || vault != p.vaultPath {
		return errors.New("profile vault changed or unavailable: restart MCP to reopen the project")
	}
	tmp := &Project{}
	if err := tmp.applyDynamicConfig(p.profileDir, vault, cfg); err != nil {
		return err
	}
	p.repos = tmp.repos
	p.checks = tmp.checks
	p.watches = tmp.watches
	p.topologyPath = tmp.topologyPath
	p.aliases = tmp.aliases
	p.profileDigest = digest
	return nil
}

// AllowsPrompt fails closed on reload errors. Legacy profiles rely on a
// launcher-verified, exact directory. Registered profiles always use the repo list.
func (p *Project) AllowsPrompt(cwd string, launch os.FileInfo) bool {
	if p.maybeReloadProfile() != nil {
		return false
	}
	p.mu.RLock()
	bound := len(p.repos) > 0
	p.mu.RUnlock()
	if bound {
		return p.AllowsWorkdir(cwd)
	}
	info, err := os.Stat(cwd)
	return err == nil && launch != nil && os.SameFile(launch, info)
}

// HasRepos reports whether the profile explicitly binds one or more repositories.
func (p *Project) HasRepos() bool {
	if err := p.maybeReloadProfile(); err != nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.repos) > 0
}

// AllowsWorkdir reports whether cwd is equal to or inside any repo registered
// in the profile, supporting multi-repo sessions safely.
func (p *Project) AllowsWorkdir(cwd string) bool {
	if err := p.maybeReloadProfile(); err != nil {
		return false
	}
	target, err := canonical(cwd)
	if err != nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, r := range p.repos {
		repoRoot, err := canonical(r.Path)
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(repoRoot, target); err == nil && (rel == "." || filepath.IsLocal(rel)) {
			// A nested checkout has its own binding, even inside a trusted parent.
			cursor := target
			for cursor != repoRoot && !strings.EqualFold(cursor, repoRoot) {
				if _, err := os.Lstat(filepath.Join(cursor, ".git")); !os.IsNotExist(err) {
					break
				}
				if filepath.Dir(cursor) == cursor {
					break
				}
				cursor = filepath.Dir(cursor)
			}
			if cursor == repoRoot || strings.EqualFold(cursor, repoRoot) {
				return true
			}
		}
	}
	return false
}

func (p *Project) TopologyEnabled() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.topologyPath != ""
}

func (p *Project) Close() error { return p.root.Close() }

func (p *Project) Read(in SectionInput) (Section, error) {
	if err := p.CheckSources(); err != nil {
		return Section{}, err
	}
	out, err := p.notes.Read(in)
	if errors.Is(err, errUnknownRef) {
		extra, e := p.observations(context.Background())
		if e != nil {
			return Section{}, e
		}
		for _, s := range extra {
			if s.ref == in.Ref {
				return sectionPage(s, in, 600)
			}
		}
	}
	if err != nil {
		return Section{}, err
	}
	if short := clip(out.Text, 600); short != out.Text {
		out.Text = short
		out.Next = in.Offset + 600
	}
	return out, nil
}

type Passage struct {
	Source    string `json:"source"`
	Heading   string `json:"heading"`
	Ref       string `json:"ref"`
	Offset    int    `json:"offset,omitempty"`
	Preview   string `json:"preview"`
	Truncated bool   `json:"truncated"`
}
type EvidencePage struct {
	Matches []Passage `json:"matches"`
	More    bool      `json:"more"`
}
type Stats struct {
	Keywords bool `json:"keywords,omitempty"`
	Exact    bool `json:"exact_heading,omitempty"`
	Computed int  `json:"computed"`
	Windows  int  `json:"windows"`
}
type ranking struct {
	Stats
	Ranked [][3]int `json:"ranked"`
	Error  string   `json:"error"`
}

type retrievalMode int

const (
	hybrid retrievalMode = iota
	exactOnly
	keywordsOnly
	semantic
	indexOnly
)

type ProjectQuery struct {
	Keywords bool   `json:"keywords,omitempty" jsonschema:"For discovery by terms without model inference. Do not combine with exact."`
	Query    string `json:"query" jsonschema:"Project question or a known Markdown heading"`
	Exact    bool   `json:"exact,omitempty" jsonschema:"Only return a unique matching heading. Never substitute a related event or version."`
}

func (p *Project) Ask(ctx context.Context, in ProjectQuery) (EvidencePage, Stats, error) {
	if in.Keywords && in.Exact {
		return EvidencePage{}, Stats{}, errors.New("choose either exact or keywords")
	}
	mode := hybrid
	if in.Exact {
		mode = exactOnly
	} else if in.Keywords || p.keywordsOnly {
		mode = keywordsOnly
	}
	return p.retrieve(ctx, SearchInput{Query: in.Query}, mode)
}

// Index updates the local cache without issuing a query or returning note text.
func (p *Project) Index(ctx context.Context) (Stats, error) {
	if p.keywordsOnly {
		return Stats{}, errors.New("keyword profiles do not use a vector index")
	}
	if p.cache == "" {
		return Stats{}, errors.New("index requires a profile with cache enabled")
	}
	_, stats, err := p.retrieve(ctx, SearchInput{}, indexOnly)
	return stats, err
}

// Capture the SQLite generation before enumerating repository files. The
// encoder starts later, when a different host may already have indexed a new
// manifest that is absent from this request. Use SQLite itself (including its
// journal handling), and release the reader before scanning or loading Gemma.
func readCacheGeneration(ctx context.Context, cache string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if info, err := os.Lstat(cache); os.IsNotExist(err) {
		return 0, nil
	} else if err != nil || !info.Mode().IsRegular() {
		return 0, errors.New("invalid cache file")
	}
	const probe = `
import sqlite3, sys
from pathlib import Path
db = sqlite3.connect(Path(sys.argv[1]).as_uri() + "?mode=ro", uri=True, timeout=20)
try:
    print(db.execute("PRAGMA user_version").fetchone()[0])
finally:
    db.close()
`
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, os.Getenv("ARTURITO_PYTHON"), "-I", "-S", "-B", "-c", probe, cache).Output()
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	var generation int
	if err != nil || json.Unmarshal(raw, &generation) != nil {
		return 0, errors.New("cannot read vector cache generation: check Python and cache access or retry")
	}
	return generation, nil
}

func (p *Project) retrieve(ctx context.Context, in SearchInput, mode retrievalMode) (EvidencePage, Stats, error) {
	var result ranking
	page := EvidencePage{Matches: []Passage{}}
	if mode != indexOnly && (len(in.Query) > 2048 || strings.TrimSpace(in.Query) == "") {
		return page, Stats{}, errors.New("provide a query up to 2048 bytes")
	}
	if err := p.CheckSources(); err != nil {
		return page, Stats{}, err
	}
	p.mu.RLock()
	profileDigest := p.profileDigest
	p.mu.RUnlock()
	var parts []part
	var exact [][3]int
	sections := make([][3]string, 0)
	visit := func(s part) {
		if s.body == "" || len(parts) > 4096 {
			return
		}
		if (mode == hybrid || mode == exactOnly || mode == keywordsOnly) && strings.EqualFold(s.heading, strings.TrimSpace(in.Query)) {
			exact = append(exact, [3]int{len(parts), 0, len([]rune(s.body))})
		}
		parts = append(parts, s)
		if mode == exactOnly || mode == keywordsOnly {
			return
		}
		title := strings.TrimSuffix(filepath.Base(s.source), filepath.Ext(s.source)) + " / " + s.heading
		sections = append(sections, [3]string{clip(title, 160), s.heading, s.body})
	}
	vaultDigest, err := p.notes.walkWithDigest(visit)
	if err != nil {
		return page, Stats{}, err
	}
	if len(parts) > 4096 {
		return page, Stats{}, errors.New("select a smaller vault: maximum 4096 sections")
	}
	if len(exact) > 1 {
		return page, Stats{}, errors.New("ambiguous heading: inspect the conflicting notes before relying on this rule")
	}
	if len(exact) == 1 {
		if err := p.CheckSources(); err != nil {
			return page, Stats{}, err
		}
		if curVault, err := p.notes.digest(); err != nil || curVault != vaultDigest {
			return page, Stats{}, errors.New("vault notes changed while searching: retry")
		}
		out, err := evidence(in.Query, parts, exact)
		return out, Stats{Exact: true}, err
	}
	if mode == exactOnly {
		return page, Stats{}, nil
	}
	guardPruning := mode != keywordsOnly && p.cache != "" && p.hasExtractRepos() && ModelConfigured()
	var snapshotGen int
	if guardPruning {
		snapshotGen, err = readCacheGeneration(ctx, p.cache)
		if err != nil {
			return page, Stats{}, err
		}
	}
	// An observation must never satisfy exact contract lookup.
	observed, observedFiles, err := p.observationsWithFiles(ctx)
	if err != nil {
		return page, Stats{}, err
	}
	for _, s := range observed {
		visit(s)
	}
	if len(parts) > 4096 {
		return page, Stats{}, errors.New("select a smaller project: maximum 4096 sections")
	}
	if mode == keywordsOnly {
		p.mu.RLock()
		extraAliases := p.aliases
		p.mu.RUnlock()
		q := bilingualTerms(in.Query, extraAliases, true)
		if len(q) == 0 {
			return page, Stats{}, errors.New("provide at least one keyword")
		}
		var ranked [][3]int
		scores := make([]int, len(parts))
		for i, part := range parts {
			scores[i] = keywordScoreWithAliases(q, part, extraAliases)
			if scores[i] > 0 {
				ranked = append(ranked, [3]int{i, 0, len([]rune(part.body))})
			}
		}
		sort.SliceStable(ranked, func(i, j int) bool { return scores[ranked[i][0]] > scores[ranked[j][0]] })
		if err := p.CheckSources(); err != nil {
			return page, Stats{}, err
		}
		if curVault, err := p.notes.digest(); err != nil || curVault != vaultDigest {
			return page, Stats{}, errors.New("vault notes changed while searching: retry")
		}
		if len(observed) > 0 || p.hasExtractRepos() {
			current, e := p.observations(ctx)
			if e != nil {
				return page, Stats{}, e
			}
			if !slices.Equal(current, observed) {
				return page, Stats{}, errors.New("repository evidence changed while indexing: retry")
			}
		}
		out, err := evidence(in.Query, parts, ranked)
		return out, Stats{Keywords: true}, err
	}
	if !ModelConfigured() {
		return page, Stats{}, errors.New("configure local Python and EmbeddingGemma 2 paths for semantic retrieval")
	}
	// Empty snapshots also evict vectors for removed sources.
	request := map[string]any{
		"sections": sections, "query": in.Query, "semantic_only": mode == semantic,
		"index_only": mode == indexOnly, "cache": p.cache,
	}
	if p.cache != "" && p.profilePath != "" {
		request["profile"] = p.profilePath
		request["profile_digest"] = fmt.Sprintf("%x", profileDigest)
	}
	if p.vaultPath != "" {
		request["vault_dir"] = p.vaultPath
		request["vault_digest"] = vaultDigest
	}
	if len(observedFiles) > 0 {
		request["observed_files"] = observedFiles
	}
	// Even an empty repository snapshot can race with the first manifest.
	if guardPruning {
		request["snapshot_gen"] = snapshotGen
	}
	input, err := json.Marshal(request)
	if err != nil {
		return page, Stats{}, err
	}
	timeout := 3 * time.Minute
	if mode == indexOnly {
		timeout = 30 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("ARTURITO_PYTHON"), "-I", "-B", "-c", projectEncoder, os.Getenv("ARTURITO_MODEL_DIR"))
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = append(os.Environ(), "TOKENIZERS_PARALLELISM=false")
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return page, Stats{}, ctx.Err()
	}
	if err != nil || json.Unmarshal(raw, &result) != nil {
		return page, Stats{}, errors.New("project search failed: check pinned ONNX files, Python and cache access, or use a profile with cache disabled")
	}
	switch result.Error {
	case "query":
		return page, Stats{}, errors.New("shorten the query to fit the embedding model")
	case "profile_changed":
		return page, Stats{}, errors.New("profile changed while indexing: retry")
	case "vault_changed":
		return page, Stats{}, errors.New("vault notes changed while searching: retry")
	case "observed_changed":
		return page, Stats{}, errors.New("repository evidence changed while indexing: retry")
	case "capacity":
		return page, Stats{}, errors.New("select a smaller vault: maximum 4096 windows")
	case "":
	default:
		return page, Stats{}, errors.New("invalid encoder result")
	}
	if err := p.CheckSources(); err != nil {
		return page, Stats{}, err
	}
	if curVault, err := p.notes.digest(); err != nil || curVault != vaultDigest {
		return page, Stats{}, errors.New("vault notes changed while searching: retry")
	}
	// A different host can edit an unwatched manifest while Gemma runs.
	if len(observed) > 0 || p.hasExtractRepos() {
		current, e := p.observations(ctx)
		if e != nil {
			return page, Stats{}, e
		}
		if !slices.Equal(current, observed) {
			return page, Stats{}, errors.New("repository evidence changed while indexing: retry")
		}
	}
	out, err := evidence(in.Query, parts, result.Ranked)
	return out, result.Stats, err
}

func evidence(query string, parts []part, ranked [][3]int) (EvidencePage, error) {
	page := EvidencePage{Matches: []Passage{}}
	for _, row := range ranked {
		i, start, end := row[0], row[1], row[2]
		if i < 0 || i >= len(parts) {
			return EvidencePage{}, errors.New("invalid section index")
		}
		part := parts[i]
		runes := []rune(part.body)
		if start < 0 || end < start || end > len(runes) {
			return EvidencePage{}, errors.New("invalid passage offsets")
		}
		if len(page.Matches) == 3 {
			page.More = true
			break
		}
		// Keep an exact long-tail identifier visible even inside a large model window.
		if end-start > 240 {
			window := strings.ToLower(string(runes[start:end]))
			if at := strings.Index(window, strings.ToLower(strings.TrimSpace(query))); at >= 0 {
				start += max(0, len([]rune(window[:at]))-60)
			}
		}
		preview := clip(string(runes[start:end]), 240)
		hit := Passage{part.source, clip(part.heading, 90), part.ref, start, preview, start != 0 || preview != part.body}
		page.Matches = append(page.Matches, hit)
		if b, _ := json.Marshal(page); len(b) > 1600 {
			page.Matches = page.Matches[:len(page.Matches)-1]
			page.More = true
			if len(page.Matches) == 0 {
				return page, errors.New("source name or excerpt exceeds the output budget")
			}
			break
		}
	}
	return page, nil
}
