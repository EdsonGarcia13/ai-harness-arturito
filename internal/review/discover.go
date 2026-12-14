package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/fileutil"
)

type AddRepoInput struct {
	Path        string
	Name        string
	Branch      string
	MaxAgeHours int
}

type AddRepoReport struct {
	IndexUpdate
	Repo            string   `json:"repo"`
	Path            string   `json:"path"`
	Branch          string   `json:"branch,omitempty"`
	Language        string   `json:"language,omitempty"`
	WatchAdded      bool     `json:"watch_added"`
	WatchName       string   `json:"watch_name,omitempty"`
	WatchPatterns   []string `json:"watch_patterns,omitempty"`
	WatchedFiles    int      `json:"watched_files,omitempty"`
	WatchedSample   []string `json:"watched_sample,omitempty"`
	DetectedSchemas []string `json:"detected_schemas,omitempty"`
	DetectedTopics  []string `json:"detected_topics,omitempty"`
	TopologyAdded   bool     `json:"topology_added"`
}

var (
	kafkaListenerTopicRe = regexp.MustCompile(`(?i)topics?\s*=\s*(?:\{\s*)?"([a-zA-Z0-9._-]{3,120})"`)
	kafkaYmlTopicRe      = regexp.MustCompile(`(?im)^\s*(?:topic|topics|dlq|dead[_-]?letter[_-]?topic)\s*:\s*["']?([a-zA-Z0-9._-]{3,120})["']?`)
	kafkaCodeTopicRe     = regexp.MustCompile(`(?i)(?:Subscribe|Produce|Send|Topic)\s*\(?\s*["']([a-zA-Z0-9_-]+(?:\.[a-zA-Z0-9_-]+){1,5})["']`)
	avroNameRe           = regexp.MustCompile(`"name"\s*:\s*"([A-Za-z0-9_.-]{2,80})"`)
	safeRepoNameRe       = regexp.MustCompile(`[^a-z0-9_-]+`)
)

// AddRepo registers a checkout and warms its index.
func AddRepo(ctx context.Context, profilePath string, in AddRepoInput) (AddRepoReport, error) {
	report, err := RegisterRepo(ctx, profilePath, in)
	if err == nil {
		report.IndexUpdate = report.IndexUpdate.Refresh(ctx)
	}
	return report, err
}

// RegisterRepo registers a local microservice repository in the profile, auto-detects
// its language, git tracking branch, contract/schema/Kafka watch patterns, and
// baseline watch SHA-256 manifest, and adds a starter service entry to topology.json
// without overwriting existing hand-curated entries. Call Refresh after releasing edit locks.
func RegisterRepo(ctx context.Context, profilePath string, in AddRepoInput) (AddRepoReport, error) {
	p, err := OpenProject(profilePath)
	if err != nil {
		return AddRepoReport{}, err
	}
	defer p.Close()

	rawPath := strings.TrimSpace(in.Path)
	if rawPath == "" {
		return AddRepoReport{}, errors.New("repository path is required")
	}
	absRepo, err := canonical(rawPath)
	if err != nil {
		return AddRepoReport{}, fmt.Errorf("cannot locate repository directory %q", rawPath)
	}
	info, err := os.Stat(absRepo)
	if err != nil || !info.IsDir() {
		return AddRepoReport{}, errors.New("repository path must be an existing directory")
	}

	name := normalizeRepoName(in.Name)
	if name == "" {
		name = normalizeRepoName(filepath.Base(absRepo))
	}
	if name == "" {
		return AddRepoReport{}, errors.New("could not derive a valid repository name")
	}

	cfg, _, err := parseProfileFile(p.profilePath)
	if err != nil {
		return AddRepoReport{}, err
	}
	for _, existing := range p.repos {
		if prior, e := os.Stat(existing.Path); e == nil && os.SameFile(info, prior) {
			return AddRepoReport{}, errors.New("repository path already registered in this project")
		}
		if strings.EqualFold(existing.Name, name) {
			return AddRepoReport{}, fmt.Errorf("repo %q is already registered in this profile", name)
		}
	}

	branch := strings.TrimSpace(in.Branch)
	maxAge := in.MaxAgeHours
	if branch == "" {
		branch = detectGitTrackingBranch(ctx, absRepo)
	}
	if branch != "" && maxAge == 0 {
		maxAge = 72
	}

	cfg.Repos = append(cfg.Repos, RepoConfig{
		Extract:     cfg.Model == "gemma2" && cfg.Cache,
		Name:        name,
		Path:        absRepo,
		Branch:      branch,
		MaxAgeHours: maxAge,
	})

	disc := discoverRepoArtifacts(absRepo)
	rep := AddRepoReport{
		Repo:            name,
		Path:            absRepo,
		Branch:          branch,
		Language:        disc.language,
		DetectedSchemas: disc.schemas,
		DetectedTopics:  disc.topics,
	}

	// Auto-create a glob watch only when contract/schema/event/Kafka files exist.
	if len(disc.watchPatterns) > 0 {
		watchName := name + "-contracts"
		exists := false
		for _, w := range cfg.Watches {
			if strings.EqualFold(w.Name, watchName) {
				exists = true
				break
			}
		}
		if !exists {
			w := SourceWatch{
				Name:         watchName,
				Repo:         name,
				Patterns:     disc.watchPatterns,
				Exclude:      defaultWatchExcludes(),
				resolvedRoot: absRepo,
			}
			diff := scanWatch(w)
			if diff.Error != "" {
				return AddRepoReport{}, fmt.Errorf("cannot baseline watch %q: %s", watchName, diff.Error)
			}
			if diff.FileCount > 0 {
				w.ManifestSHA256 = diff.Actual
				w.Files = diff.scannedFile
				w.resolvedRoot = ""
				cfg.Watches = append(cfg.Watches, w)
				rep.WatchAdded = true
				rep.WatchName = watchName
				rep.WatchPatterns = disc.watchPatterns
				rep.WatchedFiles = diff.FileCount
				rep.WatchedSample = sampleMapKeys(diff.scannedFile, 10)
			}
		}
	}

	// Validate exactly what the next process would load before touching any file.
	// prepareChecks mutates paths, so validate a separate decoded copy.
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return AddRepoReport{}, err
	}
	raw = append(raw, '\n')
	if len(raw) > maxProfileBytes {
		return AddRepoReport{}, fmt.Errorf("profile would exceed %d bytes", maxProfileBytes)
	}
	candidate, err := decodeProfile(raw)
	if err != nil {
		return AddRepoReport{}, err
	}
	if err := new(Project).applyDynamicConfig(p.profileDir, p.vaultPath, candidate); err != nil {
		return AddRepoReport{}, err
	}
	if err := fileutil.Replace(p.profilePath, raw); err != nil {
		return AddRepoReport{}, err
	}

	// Non-destructively add a starter service entry to topology.json if configured.
	if p.TopologyEnabled() {
		top, topErr := p.loadTopology()
		if topErr == nil {
			// Clean up untouched scaffold placeholder once real services are added.
			if len(top.Services) == 1 {
				if ex, ok := top.Services["example-service"]; ok && ex.Owner == "ReplaceMe" {
					delete(top.Services, "example-service")
				}
			}
			if existing, exists := top.Services[name]; exists && existing.Repo == "" {
				existing.Repo = name
				top.Services[name] = existing
				if err := writeJSONFile(p.topologyPath, top); err != nil {
					return AddRepoReport{}, err
				}
				rep.TopologyAdded = true
			} else if !exists {
				spec := ServiceSpec{
					Owner:          "TBD",
					Repo:           name,
					Language:       disc.language,
					MigrationState: "legacy_sync",
				}
				if len(disc.topics) > 0 {
					spec.MigrationState = "dual_write"
					for i, topic := range disc.topics {
						if i >= 8 {
							break
						}
						evName := topic
						if i < len(disc.eventNames) {
							evName = disc.eventNames[i]
						}
						schemaPath := ""
						if i < len(disc.schemas) {
							schemaPath = disc.schemas[i]
						}
						spec.Produces = append(spec.Produces, EventEdge{
							Topic:  topic,
							Event:  evName,
							Schema: schemaPath,
						})
					}
				}
				top.Services[name] = spec
				if err := writeJSONFile(p.topologyPath, top); err == nil {
					rep.TopologyAdded = true
				}
			}
		}
	}

	// Refresh sync state ONLY for the newly added repo.
	if err := initSingleRepoSyncState(ctx, p.profilePath, cfg.Repos[len(cfg.Repos)-1]); err != nil {
		return AddRepoReport{}, err
	}
	if cfg.Repos[len(cfg.Repos)-1].Extract {
		rep.IndexUpdate.pendingProfile = p.profilePath
	}
	return rep, nil
}

type RemoveRepoReport struct {
	IndexUpdate
	Repo            string   `json:"repo"`
	RemovedWatches  []string `json:"removed_watches,omitempty"`
	TopologyUpdated bool     `json:"topology_updated"`
}

// RemoveRepo unregisters a checkout and refreshes its index.
func RemoveRepo(ctx context.Context, profilePath, repoName string) (RemoveRepoReport, error) {
	report, err := UnregisterRepo(profilePath, repoName)
	if err == nil {
		report.IndexUpdate = report.IndexUpdate.Refresh(ctx)
	}
	return report, err
}

// UnregisterRepo unregisters a repository and its own repo-scoped watches without
// touching any other repository's checks, watches, or pending drift. Works even
// if the repository directory was already deleted or moved on disk.
// Call Refresh after releasing edit locks.
func UnregisterRepo(profilePath, repoName string) (RemoveRepoReport, error) {
	p, err := OpenProject(profilePath)
	if err != nil {
		return RemoveRepoReport{}, err
	}
	defer p.Close()

	target := strings.ToLower(strings.TrimSpace(repoName))
	if target == "" {
		return RemoveRepoReport{}, errors.New("repository name is required")
	}

	cfg, _, err := parseProfileFile(p.profilePath)
	if err != nil {
		return RemoveRepoReport{}, err
	}

	found, extracted := false, false
	keptRepos := make([]RepoConfig, 0, len(cfg.Repos))
	for _, r := range cfg.Repos {
		if strings.EqualFold(strings.TrimSpace(r.Name), target) {
			found = true
			extracted = r.Extract
			continue
		}
		keptRepos = append(keptRepos, r)
	}
	if !found {
		return RemoveRepoReport{}, fmt.Errorf("repo %q is not registered in this profile", repoName)
	}
	cfg.Repos = keptRepos

	// Remove ONLY watches explicitly bound to the removed repo; never alter other watches/checks.
	var removedWatches []string
	keptWatches := make([]SourceWatch, 0, len(cfg.Watches))
	for _, w := range cfg.Watches {
		if strings.EqualFold(strings.TrimSpace(w.Repo), target) {
			removedWatches = append(removedWatches, w.Name)
			continue
		}
		keptWatches = append(keptWatches, w)
	}
	cfg.Watches = keptWatches

	if err := writeJSONFile(p.profilePath, cfg); err != nil {
		return RemoveRepoReport{}, err
	}

	// Remove ONLY this repo's entry from .sync.json if present.
	syncPath := syncStatePath(p.profilePath)
	if _, err := os.Stat(syncPath); err == nil {
		st := loadSyncState(p.profilePath)
		if _, ok := st.Repos[target]; ok {
			delete(st.Repos, target)
			if err := writeJSONFile(syncPath, st); err != nil {
				return RemoveRepoReport{}, err
			}
		}
	}

	rep := RemoveRepoReport{
		Repo:           target,
		RemovedWatches: removedWatches,
	}

	// Clean up references to the removed repo in topology.json without breaking topology validity.
	if p.TopologyEnabled() {
		if top, err := p.loadTopology(); err == nil {
			// Unregistering a checkout only detaches the binding. Keep all
			// service metadata, including Kafka producers and consumers.
			changed := false
			for svcName, spec := range top.Services {
				if strings.EqualFold(strings.TrimSpace(spec.Repo), target) {
					spec.Repo = ""
					top.Services[svcName] = spec
					changed = true
				}
			}
			if changed {
				if err := writeJSONFile(p.topologyPath, top); err != nil {
					return RemoveRepoReport{}, err
				}
				rep.TopologyUpdated = true
			}
		}
	}

	if extracted {
		rep.IndexUpdate.pendingProfile = p.profilePath
	}
	return rep, nil
}

func initSingleRepoSyncState(ctx context.Context, profilePath string, r RepoConfig) error {
	st := inspectRepo(ctx, r, RepoSyncState{}, false)
	if st.Error != "" {
		return nil
	}
	syncFile := loadSyncState(profilePath)
	now := time.Now().UTC().Format(time.RFC3339)
	syncFile.UpdatedAt = now
	if syncFile.Repos == nil {
		syncFile.Repos = map[string]RepoSyncState{}
	}
	syncFile.Repos[r.Name] = RepoSyncState{
		Commit:    st.Commit,
		SyncedAt:  now,
		RemoteRef: st.RemoteRef,
	}
	return writeJSONFile(syncStatePath(profilePath), syncFile)
}

func sampleMapKeys(m map[string]string, limit int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > limit {
		keys = keys[:limit]
	}
	return keys
}

func normalizeRepoName(raw string) string {
	s := foldSpanish(strings.TrimSpace(raw))
	s = safeRepoNameRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

func detectGitTrackingBranch(ctx context.Context, repoDir string) string {
	if _, err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--git-dir").Output(); err != nil {
		return ""
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", repoDir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output(); err == nil {
		if ref := strings.TrimSpace(string(out)); ref != "" {
			return ref
		}
	}
	for _, cand := range []string{"origin/main", "origin/master"} {
		if err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--verify", "--quiet", cand).Run(); err == nil {
			return cand
		}
	}
	return ""
}

type repoDiscovery struct {
	language      string
	watchPatterns []string
	schemas       []string
	topics        []string
	eventNames    []string
}

func defaultWatchExcludes() []string {
	return []string{"**/*_test.go", "**/*.test.*", "**/*.spec.*"}
}

// Only generated filename patterns ignore case. Preserve path spelling in
// manifests and leave operator-provided patterns and directories untouched.
func schemaGlob(pattern string) string {
	var b strings.Builder
	for _, c := range pattern {
		if c >= 'a' && c <= 'z' {
			fmt.Fprintf(&b, "[%c%c]", c, c-'a'+'A')
		} else {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func discoverRepoArtifacts(repoRoot string) repoDiscovery {
	var out repoDiscovery
	patternSet := map[string]bool{}
	topicSet := map[string]bool{}
	eventSet := map[string]bool{}
	langCounts := map[string]int{}
	scanned := 0

	_ = filepath.WalkDir(repoRoot, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if full == repoRoot {
			return nil
		}
		name := d.Name()
		lowerName := strings.ToLower(name)
		if d.IsDir() {
			if skipArtifactDirectory(full, name) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		scanned++
		if scanned > 4000 {
			return fs.SkipAll
		}
		rel, err := filepath.Rel(repoRoot, full)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		lowerRel := strings.ToLower(relSlash)
		ext := strings.ToLower(filepath.Ext(name))

		// Language / stack detection from manifests and source extensions.
		switch lowerName {
		case "go.mod":
			langCounts["go"] += 20
		case "pom.xml", "build.gradle", "build.gradle.kts":
			langCounts["java"] += 20
		case "package.json":
			langCounts["typescript"] += 10
		case "tsconfig.json":
			langCounts["typescript"] += 20
		case "pyproject.toml", "requirements.txt":
			langCounts["python"] += 20
		case "cargo.toml":
			langCounts["rust"] += 20
		case "composer.json":
			langCounts["php"] += 20
		case "liquibase.properties", "db.changelog-master.xml", "db.changelog-master.yaml", "db.changelog-master.yml", "db.changelog-master.json":
			langCounts["liquibase"] += 25
		case "flyway.conf", "flyway.toml":
			langCounts["sql"] += 25
		case "schema.prisma":
			langCounts["prisma"] += 25
		case "migrate-mongo-config.js", "migrate-mongo-config.cjs", "migrate-mongo-config.ts":
			langCounts["mongodb"] += 25
		}
		switch ext {
		case ".go":
			langCounts["go"]++
		case ".java":
			langCounts["java"]++
		case ".kt":
			langCounts["kotlin"]++
		case ".ts", ".tsx":
			langCounts["typescript"]++
		case ".js", ".mjs", ".cjs":
			langCounts["javascript"]++
		case ".py":
			langCounts["python"]++
		case ".cs":
			langCounts["csharp"]++
		case ".csproj":
			langCounts["csharp"] += 20
		case ".sql":
			langCounts["sql"]++
		}

		// Contract / schema / Kafka / DB migration pattern detection.
		isSchema := false
		switch ext {
		case ".avsc":
			patternSet[schemaGlob("**/*.avsc")] = true
			isSchema = true
		case ".proto":
			patternSet[schemaGlob("**/*.proto")] = true
			isSchema = true
		case ".prisma":
			patternSet[schemaGlob("**/*.prisma")] = true
			isSchema = true
		}
		if strings.Contains(lowerName, "asyncapi") && (ext == ".yaml" || ext == ".yml" || ext == ".json") {
			patternSet[schemaGlob("**/*asyncapi*")] = true
			isSchema = true
		}
		if (strings.Contains(lowerName, "openapi") || strings.Contains(lowerName, "swagger")) && (ext == ".yaml" || ext == ".yml" || ext == ".json") {
			patternSet[schemaGlob("**/*openapi*")] = true
			if strings.Contains(lowerName, "swagger") {
				patternSet[schemaGlob("**/*swagger*")] = true
			}
			isSchema = true
		}
		// Liquibase changelogs (SQL & MongoDB) and Flyway / SQL / NoSQL database migrations.
		if strings.Contains(lowerName, "changelog") && (ext == ".xml" || ext == ".yaml" || ext == ".yml" || ext == ".json" || ext == ".sql") {
			patternSet[schemaGlob("**/*changelog*")] = true
			langCounts["liquibase"] += 5
			isSchema = true
		}
		if ext == ".sql" && (strings.Contains("/"+lowerRel, "/migrations/") || strings.Contains("/"+lowerRel, "/migration/") ||
			strings.Contains("/"+lowerRel, "/liquibase/") || strings.Contains("/"+lowerRel, "/flyway/") ||
			strings.Contains("/"+lowerRel, "/db/") || strings.Contains("/"+lowerRel, "/ddl/") || strings.Contains("/"+lowerRel, "/sql/")) {
			patternSet[schemaGlob("**/*.sql")] = true
			isSchema = true
		}
		if (ext == ".js" || ext == ".ts" || ext == ".json" || ext == ".xml" || ext == ".yaml" || ext == ".yml") &&
			(strings.Contains("/"+lowerRel, "/mongodb/") || strings.Contains("/"+lowerRel, "/mongo/") ||
				strings.Contains("/"+lowerRel, "/mongock/") || strings.Contains("/"+lowerRel, "/collections/")) {
			langCounts["mongodb"] += 5
			isSchema = true
		}
		if isSchema && len(out.schemas) < 20 {
			out.schemas = append(out.schemas, relSlash)
		}

		// Finding 6 fix: preserve actual directory segment casing (e.g. "Controllers")
		// so globs match accurately on case-sensitive paths, and include REST boundary
		// folders even when SQL/DB migrations are also present in the same repo.
		segs := strings.Split(relSlash, "/")
		dirSegs := segs[:len(segs)-1]
		for _, seg := range dirSegs {
			lseg := strings.ToLower(seg)
			switch lseg {
			case "kafka", "events", "schemas", "contracts", "consumers", "producers", "outbox",
				"liquibase", "changelogs", "changelog", "flyway", "migrations", "mongock", "mongodb", "mongo", "collections",
				"controllers", "routes", "handlers":
				patternSet["**/"+seg+"/**/*"] = true
			}
		}

		// Best-effort lightweight scan for Kafka topics and Avro event names in small files (< 128 KiB).
		shouldInspect := isSchema || strings.Contains(lowerRel, "kafka") || strings.Contains(lowerRel, "consumer") ||
			strings.Contains(lowerRel, "producer") || strings.Contains(lowerRel, "event") ||
			strings.HasPrefix(lowerName, "application.") || lowerName == "config.yaml" || lowerName == "config.yml"
		if shouldInspect && (ext == ".avsc" || ext == ".go" || ext == ".java" || ext == ".kt" || ext == ".ts" || ext == ".js" || ext == ".py" || ext == ".cs" || ext == ".yaml" || ext == ".yml" || ext == ".properties" || ext == ".json") {
			if fi, e := d.Info(); e == nil && fi.Size() <= 128<<10 {
				if raw, e := os.ReadFile(full); e == nil {
					text := string(raw)
					if ext == ".avsc" {
						if m := avroNameRe.FindStringSubmatch(text); len(m) == 2 {
							eventSet[m[1]] = true
						}
					}
					for _, re := range []*regexp.Regexp{kafkaListenerTopicRe, kafkaYmlTopicRe, kafkaCodeTopicRe} {
						for _, m := range re.FindAllStringSubmatch(text, 8) {
							if len(m) == 2 && isLikelyKafkaTopic(m[1]) {
								topicSet[m[1]] = true
							}
						}
					}
				}
			}
		}
		return nil
	})

	// Pick dominant language.
	bestLang, bestScore := "", 0
	for lang, score := range langCounts {
		if score > bestScore || (score == bestScore && lang < bestLang) {
			bestLang, bestScore = lang, score
		}
	}
	out.language = bestLang

	for pat := range patternSet {
		out.watchPatterns = append(out.watchPatterns, pat)
	}
	sort.Strings(out.watchPatterns)
	sort.Strings(out.schemas)
	for tp := range topicSet {
		out.topics = append(out.topics, tp)
	}
	sort.Strings(out.topics)
	for ev := range eventSet {
		out.eventNames = append(out.eventNames, ev)
	}
	sort.Strings(out.eventNames)
	return out
}

func isLikelyKafkaTopic(s string) bool {
	ls := strings.ToLower(s)
	if len(ls) < 3 || strings.HasPrefix(ls, "http") || strings.Contains(ls, "localhost") || strings.HasSuffix(ls, ".json") || strings.HasSuffix(ls, ".yaml") || strings.HasSuffix(ls, ".go") || strings.HasSuffix(ls, ".java") {
		return false
	}
	return strings.ContainsAny(ls, ".-_")
}
