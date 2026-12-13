package review

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	memoryIDPattern = regexp.MustCompile("^[0-9a-f]{32}$")
	factKeyPattern  = regexp.MustCompile("^[a-z][a-z0-9_-]{0,31}([.][a-z0-9_-]{1,32})*$")
	deviceName      = regexp.MustCompile("^(con|prn|aux|nul|com[0-9]|lpt[0-9])([.]|$)")
)

type RecallInput struct {
	Keys  string `json:"keys" jsonschema:"One to six exact lowercase keys separated by commas such as orders.v1.retry. Use orders.* to discover names only."`
	After string `json:"after,omitempty" jsonschema:"For a prefix query only, pass next_after from the previous page."`
}

type ReviewedFact struct {
	Key       string `json:"key"`
	State     string `json:"state"`
	Fact      string `json:"fact,omitempty"`
	Exception string `json:"exception,omitempty"`
	Source    string `json:"source,omitempty"`
	Test      string `json:"test,omitempty"`
	Reviewed  string `json:"reviewed,omitempty"`
	NeedsTest bool   `json:"needs_test,omitempty"`
	Refs      string `json:"refs,omitempty"`
}

type RecallResult struct {
	Facts     []ReviewedFact `json:"facts"`
	More      bool           `json:"more,omitempty"`
	NextAfter string         `json:"next_after,omitempty"`
}

type memoryRecord struct {
	Scope        string      `json:"scope"`
	Key          string      `json:"key"`
	Fact         string      `json:"fact"`
	Exception    string      `json:"exception"`
	Source       SourceCheck `json:"source"`
	Test         SourceCheck `json:"test"`
	Reviewed     string      `json:"reviewed"`
	Status       string      `json:"status,omitempty"`      // "" / "reviewed" (requires source+test) or "observed" (source verified, test pending)
	SourceRepo   string      `json:"source_repo,omitempty"` // optional repo name from profile.repos for portable repo-relative Source.File
	TestRepo     string      `json:"test_repo,omitempty"`   // optional repo name from profile.repos for portable repo-relative Test.File
	ExternalRefs []string    `json:"external_refs,omitempty"`
}

func (p *Project) MemoryEnabled() bool { return p.memoryID != "" }

func (p *Project) openMemory() (*os.Root, error) {
	actual, err := canonical(p.memoryDir)
	if err != nil || actual != p.memoryDir {
		return nil, errors.New("approved memory unavailable or redirected")
	}
	root, err := os.OpenRoot(actual)
	if err != nil {
		return nil, errors.New("cannot open approved memory")
	}
	return root, nil
}

// Recall is deliberately independent of Markdown search. Only the trusted
// operator's approved directory can supply records. Tool inputs never name paths.
func (p *Project) Recall(in RecallInput) (RecallResult, error) {
	var out RecallResult
	if !p.MemoryEnabled() {
		return out, errors.New("reviewed memory is disabled")
	}
	if len(in.Keys) > 512 || strings.Count(in.Keys, ",") >= 6 {
		return out, errors.New("provide up to six exact rule keys")
	}
	if err := p.CheckSources(); err != nil {
		return out, err
	}
	root, err := p.openMemory()
	if err != nil {
		return out, err
	}
	defer root.Close()
	if prefix, ok := strings.CutSuffix(in.Keys, ".*"); ok {
		if !validKey(prefix) || in.After != "" && (!validKey(in.After) || !strings.HasPrefix(in.After, prefix+".")) {
			return out, errors.New("provide a domain prefix such as orders.*")
		}
		entries, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			return out, errors.New("cannot list reviewed keys")
		}
		out.Facts = []ReviewedFact{}
		for _, entry := range entries {
			k, ok := strings.CutSuffix(entry.Name(), ".json")
			if !ok || !strings.HasPrefix(k, prefix+".") || !validKey(k) || in.After != "" && entry.Name() <= in.After+".json" {
				continue
			}
			item := p.checkedFact(root, k, true)
			if item.State != "key_only" {
				continue
			}
			if len(out.Facts) == 12 {
				out.More = true
				out.NextAfter = out.Facts[len(out.Facts)-1].Key
				break
			}
			out.Facts = append(out.Facts, item)
		}
		return out, nil
	}
	if in.After != "" {
		return out, errors.New("after requires a prefix query")
	}
	seen := map[string]bool{}
	for _, k := range strings.Split(in.Keys, ",") {
		k = strings.TrimSpace(k)
		if !validKey(k) || seen[k] {
			return RecallResult{}, errors.New("provide distinct lowercase rule keys")
		}
		seen[k] = true
		out.Facts = append(out.Facts, p.checkedFact(root, k, false))
	}
	return out, nil
}

func validKey(k string) bool {
	return len(k) <= 80 && factKeyPattern.MatchString(k) && !deviceName.MatchString(k)
}

func (p *Project) resolveRecordFile(repoName, file string) (string, bool) {
	if strings.TrimSpace(file) == "" {
		return "", false
	}
	if strings.TrimSpace(repoName) == "" {
		if !filepath.IsAbs(file) {
			return "", false
		}
		return file, true
	}
	if filepath.IsAbs(file) || !filepath.IsLocal(filepath.Clean(file)) {
		return "", false
	}
	p.mu.RLock()
	r, ok := p.repos[strings.ToLower(strings.TrimSpace(repoName))]
	p.mu.RUnlock()
	if !ok {
		return "", false
	}
	return filepath.Join(r.Path, file), true
}

func validTextField(v string, required bool) bool {
	if strings.TrimSpace(v) == "" {
		return !required
	}
	return len(v) <= 512 && !strings.ContainsAny(v, "\r\n\x00")
}

func validExternalRefs(refs []string) bool {
	if len(refs) > 12 {
		return false
	}
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" || len(ref) > 80 || strings.ContainsAny(ref, "\r\n\x00") {
			return false
		}
	}
	return true
}

func (p *Project) checkedFact(root *os.Root, key string, namesOnly bool) ReviewedFact {
	result := ReviewedFact{Key: key, State: "unverified"}
	file := key + ".json"
	info, err := root.Lstat(file)
	if os.IsNotExist(err) {
		result.State = "missing"
		return result
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return result
	}
	f, err := root.Open(file)
	if err != nil {
		return result
	}
	defer f.Close()
	var r memoryRecord
	raw, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(raw) > 16384 || json.Unmarshal(raw, &r) != nil || r.Scope != p.memoryID || r.Key != key {
		return result
	}
	if _, err := time.Parse(time.RFC3339Nano, r.Reviewed); err != nil {
		return result
	}
	if namesOnly {
		result.State = "key_only"
		return result
	}
	status := strings.ToLower(strings.TrimSpace(r.Status))
	if status != "" && status != "reviewed" && status != "observed" {
		return result
	}
	if !validTextField(r.Fact, true) || !validTextField(r.Source.Name, true) || !validExternalRefs(r.ExternalRefs) {
		return result
	}
	if !filepath.IsLocal(r.Source.Name) {
		return result
	}
	srcFile, ok := p.resolveRecordFile(r.SourceRepo, r.Source.File)
	if !ok {
		return result
	}
	srcCheck := SourceCheck{Name: r.Source.Name, File: srcFile, SHA256: r.Source.SHA256}

	// Observed legacy rule: source code is verified by SHA-256, characterization test pending.
	if status == "observed" && r.Test == (SourceCheck{}) {
		if !validTextField(r.Exception, false) {
			return result
		}
		if !srcCheck.matches() {
			result.State = "stale"
			return result
		}
		return ReviewedFact{
			Key:       key,
			State:     "observed",
			Fact:      r.Fact,
			Exception: r.Exception,
			Source:    r.Source.Name,
			Reviewed:  r.Reviewed,
			NeedsTest: true,
			Refs:      strings.Join(r.ExternalRefs, ", "),
		}
	}

	if !validTextField(r.Exception, true) || !validTextField(r.Test.Name, true) || !filepath.IsLocal(r.Test.Name) {
		return result
	}
	testFile, ok := p.resolveRecordFile(r.TestRepo, r.Test.File)
	if !ok || strings.EqualFold(srcFile, testFile) {
		return result
	}
	testCheck := SourceCheck{Name: r.Test.Name, File: testFile, SHA256: r.Test.SHA256}
	if !srcCheck.matches() || !testCheck.matches() {
		result.State = "stale"
		return result
	}
	return ReviewedFact{
		Key:       key,
		State:     "reviewed",
		Fact:      r.Fact,
		Exception: r.Exception,
		Source:    r.Source.Name,
		Test:      r.Test.Name,
		Reviewed:  r.Reviewed,
		Refs:      strings.Join(r.ExternalRefs, ", "),
	}
}
