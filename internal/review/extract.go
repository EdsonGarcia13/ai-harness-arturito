package review

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// Observations are virtual sections, never vault files or approved memory.
// Only retain identifiers. Do not execute builds or copy descriptions, URLs,
// dependency values, environment files or arbitrary source into the index.
var (
	identifier    = regexp.MustCompile("^[A-Za-z0-9_@][A-Za-z0-9_@.+:/~^-]{0,119}$")
	routeName     = regexp.MustCompile("^[a-zA-Z0-9_/{][a-zA-Z0-9_.{}/:-]{0,119}$")
	protoDecl     = regexp.MustCompile("(?m)^[ \\t]*(?:message|service|enum|rpc|model)\\s+([A-Za-z_][A-Za-z0-9_]{0,95})\\b")
	sqlDecl       = regexp.MustCompile(`(?im)^\s*(?:create|alter)\s+table\s+(?:if\s+not\s+exists\s+)?["\[]?([a-z_][a-z_0-9.]{0,95})`)
	goDep         = regexp.MustCompile(`(?m)^[ \t]*(?:require[ \t]+)?([a-zA-Z0-9./_-]+)[ \t]+(v[0-9][a-zA-Z0-9.+-]*)[ \t]*(?://[^\n]*)?$`)
	gradleDep     = regexp.MustCompile(`(?m)^\s*(?:api|implementation|runtimeOnly|compileOnly)\s*\(?["']([\w.-]+:[\w.-]+(?::[\w.+-]+)?)["']`)
	yamlSection   = regexp.MustCompile(`^(paths|channels|services):\s*(?:#.*)?$`)
	yamlKey       = regexp.MustCompile(`^([ ]+)["']?([a-zA-Z0-9_/{][a-zA-Z0-9_.{}/:-]{0,119})["']?:\s*(?:#.*)?$`)
	simpleVersion = regexp.MustCompile(`^[~^]?[0-9][a-zA-Z0-9.+-]{0,47}$`)
)

func artifactKind(rel string) string {
	name := strings.ToLower(path.Base(rel))
	ext := path.Ext(name)
	switch name {
	case "compose.yml", "compose.yaml", "docker-compose.yml", "docker-compose.yaml":
		return "Compose services"
	case "package.json", "pom.xml", "go.mod", "build.gradle", "build.gradle.kts":
		return "dependencies"
	}
	switch ext {
	case ".avsc":
		return "Avro event"
	case ".proto":
		return "Protobuf"
	case ".prisma":
		return "Prisma"
	case ".sql":
		folder := strings.ToLower("/" + rel)
		if strings.Contains(folder, "/migration") || strings.Contains(folder, "/db/") || strings.Contains(folder, "/flyway/") || strings.Contains(folder, "/liquibase/") {
			return "SQL migration"
		}
	case ".json", ".yaml", ".yml":
		if strings.Contains(name, "openapi") || strings.Contains(name, "swagger") {
			return "OpenAPI"
		}
		if strings.Contains(name, "asyncapi") {
			return "AsyncAPI"
		}
	}
	switch ext {
	case ".java", ".kt", ".js", ".ts", ".cs", ".py", ".go", ".yml", ".yaml", ".properties":
		lower := strings.ToLower(rel)
		if strings.Contains(lower, "consumer") || strings.Contains(lower, "producer") || strings.Contains(lower, "kafka") || strings.HasPrefix(name, "application.") {
			return "Kafka"
		}
	}
	return ""
}

// Restrict YAML support to simple direct mapping keys. Never interpret aliases,
// includes, templates, or arbitrary scalar values as contract declarations.
func apiKeys(raw []byte, section string, jsonFile bool) []string {
	var keys []string
	if jsonFile {
		var doc map[string]json.RawMessage
		var entries map[string]json.RawMessage
		if json.Unmarshal(raw, &doc) == nil && json.Unmarshal(doc[section], &entries) == nil {
			for key := range entries {
				keys = append(keys, key)
			}
		}
		return keys
	}
	active, indent := false, 0
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") {
			m := yamlSection.FindStringSubmatch(line)
			active, indent = m != nil && m[1] == section, 0
		} else if active {
			if indent == 0 {
				indent = len(line) - len(strings.TrimLeft(line, " "))
			}
			if m := yamlKey.FindStringSubmatch(line); m != nil && len(m[1]) == indent {
				keys = append(keys, m[2])
			}
		}
	}
	return keys
}

func observedBody(kind, rel string, raw []byte) string {
	var fields []string
	add := func(s string) {
		if identifier.MatchString(s) && !strings.Contains(s, "://") {
			fields = append(fields, s)
		}
	}
	dep := func(name, version string) {
		if simpleVersion.MatchString(version) {
			name += "@" + version
		}
		add(name)
	}
	switch kind {
	case "dependencies":
		switch strings.ToLower(path.Base(rel)) {
		case "package.json":
			var doc struct{ Dependencies, DevDependencies, PeerDependencies map[string]string }
			if json.Unmarshal(raw, &doc) != nil {
				return ""
			}
			for _, group := range []map[string]string{doc.Dependencies, doc.DevDependencies, doc.PeerDependencies} {
				for name, v := range group {
					dep(name, v)
				}
			}
		case "pom.xml":
			var doc struct {
				Dependencies []struct {
					Group    string `xml:"groupId"`
					Artifact string `xml:"artifactId"`
					Version  string `xml:"version"`
				} `xml:"dependencies>dependency"`
			}
			if xml.Unmarshal(raw, &doc) != nil {
				return ""
			}
			for _, d := range doc.Dependencies {
				dep(d.Group+":"+d.Artifact, d.Version)
			}
		case "go.mod":
			for _, m := range goDep.FindAllSubmatch(raw, 256) {
				add(string(m[1]) + "@" + string(m[2]))
			}
		default:
			for _, m := range gradleDep.FindAllSubmatch(raw, 256) {
				add(string(m[1]))
			}
		}
	case "Avro event":
		var av struct {
			Name   string
			Fields []struct{ Name string }
		}
		if json.Unmarshal(raw, &av) != nil || !identifier.MatchString(av.Name) {
			return ""
		}
		add(av.Name)
		for _, f := range av.Fields {
			add(av.Name + "." + f.Name)
		}
	case "Compose services":
		for _, service := range apiKeys(raw, "services", false) {
			add(service)
		}
	case "OpenAPI", "AsyncAPI":
		section := "paths"
		if kind == "AsyncAPI" {
			section = "channels"
		}
		for _, key := range apiKeys(raw, section, strings.EqualFold(path.Ext(rel), ".json")) {
			if routeName.MatchString(key) && !strings.Contains(key, "://") && (kind == "AsyncAPI" || strings.HasPrefix(key, "/")) {
				fields = append(fields, key)
			}
		}
	case "Kafka":
		for _, re := range []*regexp.Regexp{kafkaListenerTopicRe, kafkaYmlTopicRe, kafkaCodeTopicRe} {
			for _, m := range re.FindAllSubmatch(raw, 32) {
				if isLikelyKafkaTopic(string(m[1])) {
					add(string(m[1]))
				}
			}
		}
	default:
		re := protoDecl
		if kind == "SQL migration" {
			re = sqlDecl
		}
		for _, m := range re.FindAllSubmatch(raw, 256) {
			add(string(m[1]))
		}
	}
	if len(fields) == 0 {
		return ""
	}
	sort.Strings(fields)
	fields = slices.Compact(fields)
	if len(fields) > 128 {
		fields = append(fields[:128], "[partial]")
	}
	return "Observed " + kind + " identifiers (unreviewed)\n" + strings.Join(fields, " ")
}

type observation struct {
	root    string
	digest  [32]byte
	section part
}

func (p *Project) hasExtractRepos() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, r := range p.repos {
		if r.Extract {
			return true
		}
	}
	return false
}

func (p *Project) observations(ctx context.Context) ([]part, error) {
	parts, _, err := p.observationsWithFiles(ctx)
	return parts, err
}

func (p *Project) observationsWithFiles(ctx context.Context) ([]part, [][2]string, error) {
	p.extractMu.Lock()
	defer p.extractMu.Unlock()
	p.mu.RLock()
	var repos []RepoConfig
	for _, r := range p.repos {
		if r.Extract {
			repos = append(repos, r)
		}
	}
	p.mu.RUnlock()
	sort.Slice(repos, func(i, j int) bool { return repos[i].Name < repos[j].Name })
	next := map[string]observation{}
	var parts []part
	var files [][2]string
	total, visited := 0, 0
	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if root, err := canonical(repo.Path); err != nil || root != repo.Path {
			return nil, nil, errors.New("registered repository unavailable or redirected")
		}
		root, err := os.OpenRoot(repo.Path)
		if err != nil {
			return nil, nil, err
		}
		err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if rel == "." {
				return nil
			}
			if d.IsDir() {
				if skipArtifactDirectory(filepath.Join(repo.Path, filepath.FromSlash(rel)), d.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") || !utf8.ValidString(rel) ||
				strings.ContainsAny(rel, "\r\n\\") || len(rel) > 320 {
				return nil
			}
			visited++
			if visited > 100000 {
				return errors.New("repository scan exceeds 100000 files; narrow the registered roots")
			}
			kind := artifactKind(rel)
			if kind == "" || matchesAnyGlob(defaultWatchExcludes(), rel) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			const limit = 256 << 10
			if info.Size() > limit {
				return nil
			}
			f, err := root.Open(filepath.FromSlash(rel))
			if err != nil {
				return err
			}
			raw, err := io.ReadAll(io.LimitReader(f, limit+1))
			f.Close()
			if err != nil {
				return err
			}
			total += len(raw)
			if total > 32<<20 {
				return errors.New("repository evidence exceeds 32 MiB; narrow the registered roots")
			}
			if len(raw) > limit || !utf8.Valid(raw) {
				return nil
			}
			source := "repo://" + repo.Name + "/" + rel
			digest := sha256.Sum256(raw)
			if len(next) >= 4096 {
				return errors.New("more than 4096 candidate artifacts: narrow the registered roots")
			}
			prev, found := p.extracted[source]
			if !found || prev.root != repo.Path || prev.digest != digest {
				body := observedBody(kind, rel, raw)
				key := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%x\x00%s", p.notes.scope, repo.Path, source, digest, body)))
				prev = observation{repo.Path, digest, part{source, "Observed " + kind + " in " + repo.Name, fmt.Sprintf("%x", key[:12]), body}}
			}
			next[source] = prev
			if prev.section.body != "" {
				parts = append(parts, prev.section)
				files = append(files, [2]string{filepath.Join(repo.Path, filepath.FromSlash(rel)), fmt.Sprintf("%x", digest)})
			}
			return nil
		})
		root.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("cannot extract from %q: %w", repo.Name, err)
		}
	}
	p.extracted = next
	return parts, files, nil
}

func skipArtifactDirectory(full, name string) bool {
	if strings.HasPrefix(name, ".") || skipWatchDirs[strings.ToLower(name)] {
		return true
	}
	_, err := os.Lstat(filepath.Join(full, ".git"))
	return !os.IsNotExist(err)
}

// Registration is already durable when warming the cache. Report failures
// separately so callers know to retry indexing, never to repeat the edit.
type IndexUpdate struct {
	Index          *Stats `json:"index,omitempty"`
	IndexWarning   string `json:"index_warning,omitempty"`
	pendingProfile string
}

// Refresh indexes the edited profile using the caller's context.
func (u IndexUpdate) Refresh(ctx context.Context) IndexUpdate {
	if u.pendingProfile == "" {
		return u
	}
	return updateIndex(ctx, u.pendingProfile)
}

func updateIndex(ctx context.Context, profilePath string) IndexUpdate {
	if err := ctx.Err(); err != nil {
		return IndexUpdate{IndexWarning: err.Error()}
	}
	p, err := OpenProject(profilePath)
	if err == nil {
		defer p.Close()
		if p.cache == "" {
			return IndexUpdate{}
		}
		var stats Stats
		stats, err = p.Index(ctx)
		if err == nil {
			return IndexUpdate{Index: &stats}
		}
	}
	return IndexUpdate{IndexWarning: err.Error()}
}
