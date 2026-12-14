package review

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/fileutil"
)

const (
	maxSourceFileSize = 4 << 20
	maxWatchFiles     = 512
	maxWatches        = 32
	maxRepos          = 24
)

// RepoConfig registers a local microservice repository checkout for multi-repo
// workdir validation, portable rule paths, watch roots, and read-only git sync checks.
type RepoConfig struct {
	Extract     bool   `json:"extract,omitempty"` // Opt in to file-derived, unreviewed evidence.
	Name        string `json:"name"`
	Path        string `json:"path"`
	Branch      string `json:"branch,omitempty"`
	MaxAgeHours int    `json:"max_age_hours,omitempty"`
}

// Only trusted local profiles can name files. Tool arguments cannot extend this list.
type SourceCheck struct {
	Name   string `json:"name"`
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// SourceWatch tracks a directory tree filtered by glob patterns so newly added,
// removed, or modified schemas, contracts, or consumers trigger drift detection.
type SourceWatch struct {
	Name           string            `json:"name"`
	Repo           string            `json:"repo,omitempty"`
	Dir            string            `json:"dir,omitempty"`
	Patterns       []string          `json:"patterns"`
	Exclude        []string          `json:"exclude,omitempty"`
	ManifestSHA256 string            `json:"manifest_sha256"`
	Files          map[string]string `json:"files,omitempty"`
	resolvedRoot   string
}

type WatchDiff struct {
	Name        string   `json:"name"`
	Drifted     bool     `json:"drifted"`
	Expected    string   `json:"expected_sha256,omitempty"`
	Actual      string   `json:"actual_sha256"`
	FileCount   int      `json:"file_count"`
	Added       []string `json:"added,omitempty"`
	Removed     []string `json:"removed,omitempty"`
	Modified    []string `json:"modified,omitempty"`
	Error       string   `json:"error,omitempty"`
	scannedFile map[string]string
}

// FileSHA256 computes the lowercase hexadecimal SHA-256 digest of a regular local file up to 4 MiB.
func FileSHA256(file string) (string, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	if info.Size() > maxSourceFileSize {
		return "", errors.New("file exceeds 4 MiB limit")
	}
	f, err := fileutil.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxSourceFileSize+1))
	if err != nil {
		return "", err
	}
	if n > maxSourceFileSize {
		return "", errors.New("file exceeds 4 MiB limit")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (p *Project) prepareRepos(dir string, raw []RepoConfig) error {
	if len(raw) > maxRepos {
		return fmt.Errorf("at most %d repos per profile", maxRepos)
	}
	repos := make(map[string]RepoConfig, len(raw))
	for _, r := range raw {
		key := strings.ToLower(strings.TrimSpace(r.Name))
		if key == "" || len(key) > 80 || strings.TrimSpace(r.Path) == "" || r.MaxAgeHours < 0 {
			return errors.New("each repo requires a unique name, path and nonnegative max_age_hours")
		}
		if _, exists := repos[key]; exists {
			return fmt.Errorf("duplicate repo %q", r.Name)
		}
		target := r.Path
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		abs, err := canonical(target)
		if err != nil {
			abs, err = filepath.Abs(target)
			if err != nil {
				return fmt.Errorf("cannot resolve repo %q path", r.Name)
			}
		}
		r.Name = key
		r.Path = abs
		repos[key] = r
	}
	p.repos = repos
	return nil
}

func (p *Project) prepareChecks(dir string) error {
	if len(p.checks) > 24 {
		return errors.New("at most 24 source checks per profile")
	}
	seen := map[string]bool{}
	for i := range p.checks {
		c := &p.checks[i]
		key := strings.ToLower(strings.TrimSpace(c.Name))
		digest, err := hex.DecodeString(c.SHA256)
		if err != nil || len(digest) != sha256.Size || key == "" || len(key) > 80 || seen[key] || strings.TrimSpace(c.File) == "" {
			return errors.New("each check requires a unique name, file and SHA-256 digest")
		}
		seen[key] = true
		if !filepath.IsAbs(c.File) {
			c.File = filepath.Join(dir, c.File)
		}
	}
	return nil
}

func (p *Project) prepareWatches(dir string) error {
	if len(p.watches) > maxWatches {
		return fmt.Errorf("at most %d watches per profile", maxWatches)
	}
	seen := map[string]bool{}
	for i := range p.watches {
		w := &p.watches[i]
		key := strings.ToLower(strings.TrimSpace(w.Name))
		if key == "" || len(key) > 80 || seen[key] || len(w.Patterns) == 0 {
			return errors.New("each watch requires a unique name, root and at least one pattern")
		}
		seen[key] = true
		if w.ManifestSHA256 != "" {
			digest, err := hex.DecodeString(w.ManifestSHA256)
			if err != nil || len(digest) != sha256.Size {
				return fmt.Errorf("watch %q has an invalid manifest_sha256", w.Name)
			}
		}
		if w.Repo != "" {
			r, ok := p.repos[strings.ToLower(strings.TrimSpace(w.Repo))]
			if !ok {
				return fmt.Errorf("watch %q references unknown repo %q", w.Name, w.Repo)
			}
			w.resolvedRoot = r.Path
			if strings.TrimSpace(w.Dir) != "" {
				if filepath.IsAbs(w.Dir) || !filepath.IsLocal(filepath.Clean(w.Dir)) {
					return fmt.Errorf("watch %q dir must be relative when repo is set", w.Name)
				}
				w.resolvedRoot = filepath.Join(r.Path, w.Dir)
			}
		} else {
			if strings.TrimSpace(w.Dir) == "" {
				return fmt.Errorf("watch %q requires repo or dir", w.Name)
			}
			root := w.Dir
			if !filepath.IsAbs(root) {
				root = filepath.Join(dir, root)
			}
			w.resolvedRoot = filepath.Clean(root)
		}
		// Older repo-add watches used lowercase schema globs. Expand only
		// those defaults in memory. Keep the original manifest until review.
		generated := w.Repo != "" && w.Dir == "" && w.Name == w.Repo+"-contracts" && slices.Equal(w.Exclude, defaultWatchExcludes())
		for j, pat := range w.Patterns {
			if generated {
				switch pat {
				case "**/*.avsc", "**/*.proto", "**/*.prisma", "**/*asyncapi*", "**/*openapi*", "**/*swagger*", "**/*changelog*", "**/*.sql":
					w.Patterns[j] = schemaGlob(pat)
				}
			}
			if strings.TrimSpace(pat) == "" {
				return fmt.Errorf("watch %q contains an empty pattern", w.Name)
			}
		}
	}
	return nil
}

// CheckSources reloads modified profile digests when safe and checks all pinned
// files and directory/glob watches.
func (p *Project) CheckSources() error {
	if err := p.maybeReloadProfile(); err != nil {
		return err
	}
	p.mu.RLock()
	checks := append([]SourceCheck(nil), p.checks...)
	watches := append([]SourceWatch(nil), p.watches...)
	p.mu.RUnlock()

	for _, check := range checks {
		if !check.matches() {
			return fmt.Errorf("source %q changed or unavailable: review the source and update the affected notes and fingerprint before reuse", check.Name)
		}
	}
	for _, watch := range watches {
		diff := scanWatch(watch)
		if diff.Error != "" {
			return fmt.Errorf("watch %q unavailable (%s): review the directory and run sync before reuse", watch.Name, diff.Error)
		}
		if diff.Drifted {
			return fmt.Errorf("watch %q drifted (%s): review changes and run sync --accept before reuse", watch.Name, summarizeWatchDiff(diff))
		}
	}
	return nil
}

func summarizeWatchDiff(d WatchDiff) string {
	var parts []string
	if len(d.Added) > 0 {
		parts = append(parts, fmt.Sprintf("added: %s", formatSample(d.Added, 3)))
	}
	if len(d.Modified) > 0 {
		parts = append(parts, fmt.Sprintf("modified: %s", formatSample(d.Modified, 3)))
	}
	if len(d.Removed) > 0 {
		parts = append(parts, fmt.Sprintf("removed: %s", formatSample(d.Removed, 3)))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("manifest changed (%d files)", d.FileCount)
	}
	return strings.Join(parts, "; ")
}

func formatSample(items []string, limit int) string {
	if len(items) <= limit {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s (+%d more)", strings.Join(items[:limit], ", "), len(items)-limit)
}

func (c SourceCheck) matches() bool {
	digest, err := FileSHA256(c.File)
	return err == nil && strings.EqualFold(digest, c.SHA256)
}

var skipWatchDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "target": true,
	"dist": true, "build": true, ".idea": true, ".vscode": true, "__pycache__": true,
}

const maxWatchScanned = 100000

func scanWatch(w SourceWatch) WatchDiff {
	out := WatchDiff{Name: w.Name, Expected: w.ManifestSHA256}
	root, err := canonical(w.resolvedRoot)
	if err != nil {
		out.Error = "root directory not found"
		return out
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		out.Error = "root is not a directory"
		return out
	}
	files := map[string]string{}
	var paths []string
	scanned := 0
	walkErr := filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if full == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if strings.HasPrefix(name, ".") || skipWatchDirs[strings.ToLower(name)] {
				return fs.SkipDir
			}
			// Nested Git checkouts have their own boundary; do not fold them into parent watches.
			if _, statErr := os.Lstat(filepath.Join(full, ".git")); !os.IsNotExist(statErr) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		scanned++
		if scanned > maxWatchScanned {
			return fmt.Errorf("exceeds %d scanned files; narrow the watch root", maxWatchScanned)
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !matchesAnyGlob(w.Patterns, rel) || matchesAnyGlob(w.Exclude, rel) {
			return nil
		}
		if len(paths) >= maxWatchFiles {
			return fmt.Errorf("exceeds %d matched files", maxWatchFiles)
		}
		digest, err := FileSHA256(full)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		files[rel] = digest
		paths = append(paths, rel)
		return nil
	})
	if walkErr != nil {
		out.Error = walkErr.Error()
		return out
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, rel := range paths {
		fmt.Fprintf(h, "%s\x00%s\n", rel, files[rel])
	}
	out.Actual = hex.EncodeToString(h.Sum(nil))
	out.FileCount = len(paths)
	out.scannedFile = files
	if w.ManifestSHA256 == "" || !strings.EqualFold(out.Actual, w.ManifestSHA256) {
		out.Drifted = true
		if len(w.Files) > 0 {
			for _, rel := range paths {
				prev, existed := w.Files[rel]
				if !existed {
					out.Added = append(out.Added, rel)
				} else if !strings.EqualFold(prev, files[rel]) {
					out.Modified = append(out.Modified, rel)
				}
			}
			for prev := range w.Files {
				if _, still := files[prev]; !still {
					out.Removed = append(out.Removed, prev)
				}
			}
			sort.Strings(out.Removed)
		} else if w.ManifestSHA256 == "" {
			out.Added = append(out.Added, paths...)
		}
	}
	return out
}

func matchesAnyGlob(patterns []string, rel string) bool {
	for _, pat := range patterns {
		if matchGlob(filepath.ToSlash(strings.TrimSpace(pat)), rel) {
			return true
		}
	}
	return false
}

// matchGlob matches slash-separated relative paths against glob patterns with *, ?, and **.
func matchGlob(pattern, target string) bool {
	if pattern == "" {
		return false
	}
	pSegs := strings.Split(pattern, "/")
	tSegs := strings.Split(target, "/")
	return matchSegs(pSegs, tSegs)
}

// matchSegs runs O(|p| * |t|) dynamic programming so multi-** globs never hit
// exponential backtracking on deep directory trees.
func matchSegs(p, t []string) bool {
	m, n := len(p), len(t)
	prev := make([]bool, n+1)
	curr := make([]bool, n+1)
	prev[0] = true
	for i := 1; i <= m; i++ {
		clear(curr)
		if p[i-1] == "**" {
			curr[0] = prev[0]
			for j := 1; j <= n; j++ {
				curr[j] = prev[j] || curr[j-1]
			}
		} else {
			for j := 1; j <= n; j++ {
				if !prev[j-1] {
					continue
				}
				ok, err := path.Match(p[i-1], t[j-1])
				if err == nil && ok {
					curr[j] = true
				}
			}
		}
		prev, curr = curr, prev
	}
	return prev[n]
}
