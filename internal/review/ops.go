package review

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/fileutil"
)

type InitReport struct {
	Profile  string `json:"profile"`
	Vault    string `json:"vault"`
	Topology string `json:"topology"`
	MemoryID string `json:"memory_id"`
	Approved string `json:"approved_dir"`
}

// InitProject scaffolds a local-first project workspace outside Git.
// Pass semantic=true to enable EmbeddingGemma 2 semantic search and local SQLite caching.
func InitProject(dir, name string, semantic ...bool) (InitReport, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "project"
	}
	if strings.ContainsAny(name, `/\:*?"<>| `) {
		return InitReport{}, errors.New("project name must be a simple filename token without spaces or path separators")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return InitReport{}, err
	}
	vaultDir := filepath.Join(absDir, "vault")
	profilePath := filepath.Join(absDir, name+".profile.json")
	topologyPath := filepath.Join(absDir, "topology.json")
	if _, err := os.Stat(profilePath); err == nil {
		return InitReport{}, fmt.Errorf("profile %q already exists", profilePath)
	}
	var rawID [16]byte
	if _, err := rand.Read(rawID[:]); err != nil {
		return InitReport{}, err
	}
	memoryID := hex.EncodeToString(rawID[:])
	approvedDir := filepath.Join(absDir, "memory", memoryID, "approved")
	for _, folder := range []string{vaultDir, approvedDir} {
		if err := os.MkdirAll(folder, 0700); err != nil {
			return InitReport{}, err
		}
	}
	useSemantic := len(semantic) > 0 && semantic[0]
	model := "none"
	cache := false
	if useSemantic {
		model = "gemma2"
		cache = true
	}
	starterProfile := profile{
		Memory:   memoryID,
		Vault:    "vault",
		Model:    model,
		Cache:    cache,
		Topology: "topology.json",
		Repos:    []RepoConfig{},
		Checks:   []SourceCheck{},
		Watches:  []SourceWatch{},
		Aliases:  map[string]string{},
	}
	if err := writeJSONFile(profilePath, starterProfile); err != nil {
		return InitReport{}, err
	}
	if _, err := os.Stat(topologyPath); os.IsNotExist(err) {
		starterTop := Topology{
			Services: map[string]ServiceSpec{
				"example-service": {
					Owner:          "ReplaceMe",
					MigrationState: "legacy_sync",
				},
			},
		}
		if err := writeJSONFile(topologyPath, starterTop); err != nil {
			return InitReport{}, err
		}
	}
	contractsNote := filepath.Join(vaultDir, "Contracts.md")
	if _, err := os.Stat(contractsNote); os.IsNotExist(err) {
		starterNote := "# ExampleEvent.v1\nStatus: proposed.\nRecord exact schema path, partition key, idempotency key, DLQ, and owner before implementation.\n"
		if err := os.WriteFile(contractsNote, []byte(starterNote), 0600); err != nil {
			return InitReport{}, err
		}
	}
	return InitReport{
		Profile:  profilePath,
		Vault:    vaultDir,
		Topology: topologyPath,
		MemoryID: memoryID,
		Approved: approvedDir,
	}, nil
}

type AddRuleInput struct {
	Key            string
	Fact           string
	Exception      string
	Source         string
	Test           string
	Repo           string
	TestRepo       string
	ExternalRefs   []string
	Replace        bool
	AllowDowngrade bool
}

type RuleOpResult struct {
	Key             string `json:"key"`
	Status          string `json:"status"`
	File            string `json:"file"`
	Fact            string `json:"fact,omitempty"`
	OldFact         string `json:"old_fact,omitempty"`
	SourceSHA256    string `json:"source_sha256"`
	OldSourceSHA256 string `json:"old_source_sha256,omitempty"`
	TestSHA256      string `json:"test_sha256,omitempty"`
	OldTestSHA256   string `json:"old_test_sha256,omitempty"`
	Changed         bool   `json:"changed"`
}

// AddRule creates or updates an approved local rule after computing current SHA-256 digests.
// If Test is omitted, the rule is stored with status "observed" to signal that a
// characterization test is still required before refactoring legacy behavior.
func AddRule(profilePath string, in AddRuleInput) (RuleOpResult, error) {
	p, err := OpenProject(profilePath)
	if err != nil {
		return RuleOpResult{}, err
	}
	defer p.Close()
	if !p.MemoryEnabled() {
		return RuleOpResult{}, errors.New("profile does not have memory enabled")
	}
	key := strings.TrimSpace(in.Key)
	if !validKey(key) {
		return RuleOpResult{}, errors.New("invalid rule key: use lowercase dotted segments such as orders.v1.retry")
	}
	if !validTextField(in.Fact, true) {
		return RuleOpResult{}, errors.New("fact is required (max 512 bytes, single line)")
	}
	if !validExternalRefs(in.ExternalRefs) {
		return RuleOpResult{}, errors.New("invalid external_refs (at most 12 single-line items up to 80 bytes each)")
	}
	srcName, srcFile, srcRepo, err := resolveOperatorFile(p, in.Repo, in.Source)
	if err != nil {
		return RuleOpResult{}, fmt.Errorf("source: %w", err)
	}
	srcHash, err := FileSHA256(srcFile)
	if err != nil {
		return RuleOpResult{}, fmt.Errorf("source hash: %w", err)
	}
	record := memoryRecord{
		Scope:        p.memoryID,
		Key:          key,
		Fact:         strings.TrimSpace(in.Fact),
		Exception:    strings.TrimSpace(in.Exception),
		Source:       SourceCheck{Name: srcName, File: storedRecordPath(srcRepo, srcName, srcFile), SHA256: srcHash},
		SourceRepo:   srcRepo,
		Reviewed:     time.Now().UTC().Format(time.RFC3339),
		ExternalRefs: cleanStrings(in.ExternalRefs),
	}
	if strings.TrimSpace(in.Test) == "" {
		if !validTextField(record.Exception, false) {
			return RuleOpResult{}, errors.New("exception must be single-line and up to 512 bytes")
		}
		record.Status = "observed"
	} else {
		if record.Exception == "" {
			record.Exception = "None"
		}
		if !validTextField(record.Exception, true) {
			return RuleOpResult{}, errors.New("exception must be single-line and up to 512 bytes")
		}
		testRepoArg := in.TestRepo
		if testRepoArg == "" {
			testRepoArg = in.Repo
		}
		testName, testFile, testRepo, err := resolveOperatorFile(p, testRepoArg, in.Test)
		if err != nil {
			return RuleOpResult{}, fmt.Errorf("test: %w", err)
		}
		if strings.EqualFold(srcFile, testFile) {
			return RuleOpResult{}, errors.New("source and test must be distinct files")
		}
		testHash, err := FileSHA256(testFile)
		if err != nil {
			return RuleOpResult{}, fmt.Errorf("test hash: %w", err)
		}
		record.Status = "reviewed"
		record.Test = SourceCheck{Name: testName, File: storedRecordPath(testRepo, testName, testFile), SHA256: testHash}
		record.TestRepo = testRepo
	}
	if err := os.MkdirAll(p.memoryDir, 0700); err != nil {
		return RuleOpResult{}, err
	}
	dest := filepath.Join(p.memoryDir, key+".json")
	var oldFact string
	if rawPrev, err := os.ReadFile(dest); err == nil {
		var prev memoryRecord
		if json.Unmarshal(rawPrev, &prev) != nil || prev.Scope != p.memoryID || prev.Key != key {
			return RuleOpResult{}, errors.New("existing record is invalid or belongs to another scope")
		}
		prevStatus := strings.ToLower(strings.TrimSpace(prev.Status))
		if prevStatus == "" {
			prevStatus = "reviewed"
		}
		if !in.Replace {
			return RuleOpResult{}, fmt.Errorf("rule %q already exists (status=%s, fact=%q): review the prior rule and pass --replace to update", key, prevStatus, prev.Fact)
		}
		if prevStatus == "reviewed" && record.Status == "observed" && !in.AllowDowngrade {
			return RuleOpResult{}, fmt.Errorf("refusing to downgrade reviewed rule %q to observed without --allow-downgrade", key)
		}
		oldFact = prev.Fact
	} else if !os.IsNotExist(err) {
		return RuleOpResult{}, err
	}
	if err := writeJSONFile(dest, record); err != nil {
		return RuleOpResult{}, err
	}
	return RuleOpResult{
		Key:          key,
		Status:       record.Status,
		File:         dest,
		Fact:         record.Fact,
		OldFact:      oldFact,
		SourceSHA256: record.Source.SHA256,
		TestSHA256:   record.Test.SHA256,
		Changed:      true,
	}, nil
}

type RefreshRuleInput struct {
	Key              string
	MeaningUnchanged bool
	NewFact          string
	NewException     string
}

// RefreshRule recalculates SHA-256 digests and reviewed timestamp for one rule
// ONLY after the operator explicitly confirms that the rule wording still holds
// (MeaningUnchanged=true) or provides updated wording (NewFact/NewException).
// Bulk blind refresh (--all) is intentionally disallowed to prevent re-approving
// outdated claims after behavioral changes.
func RefreshRule(profilePath string, in RefreshRuleInput) (RuleOpResult, error) {
	p, err := OpenProject(profilePath)
	if err != nil {
		return RuleOpResult{}, err
	}
	defer p.Close()
	if !p.MemoryEnabled() {
		return RuleOpResult{}, errors.New("profile does not have memory enabled")
	}
	k := strings.TrimSpace(in.Key)
	if !validKey(k) {
		return RuleOpResult{}, errors.New("specify a single valid rule key to refresh after reviewing its diff")
	}
	newFact := strings.TrimSpace(in.NewFact)
	newExc := strings.TrimSpace(in.NewException)
	if in.MeaningUnchanged && (newFact != "" || newExc != "") {
		return RuleOpResult{}, errors.New("choose either --unchanged or revised wording")
	}
	if !in.MeaningUnchanged && newFact == "" && newExc == "" {
		return RuleOpResult{}, fmt.Errorf("cannot blindly refresh %q: inspect the diff and pass --unchanged (if the rule meaning still holds) or --fact/--exception to update its wording", k)
	}
	if newFact != "" && !validTextField(newFact, true) {
		return RuleOpResult{}, errors.New("fact must be single-line and up to 512 bytes")
	}
	if newExc != "" && !validTextField(newExc, true) {
		return RuleOpResult{}, errors.New("exception must be single-line and up to 512 bytes")
	}
	path := filepath.Join(p.memoryDir, k+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return RuleOpResult{}, fmt.Errorf("%s: %w", k, err)
	}
	var r memoryRecord
	if err := json.Unmarshal(raw, &r); err != nil || r.Scope != p.memoryID || r.Key != k {
		return RuleOpResult{}, fmt.Errorf("%s: invalid or wrong-scope rule file", k)
	}
	if !in.MeaningUnchanged && (newFact == "" || newFact == r.Fact) && (newExc == "" || newExc == r.Exception) {
		return RuleOpResult{}, errors.New("identical wording requires explicit --unchanged after review")
	}
	srcFile, ok := p.resolveRecordFile(r.SourceRepo, r.Source.File)
	if !ok {
		return RuleOpResult{}, fmt.Errorf("%s: cannot resolve source path", k)
	}
	newSrc, err := FileSHA256(srcFile)
	if err != nil {
		return RuleOpResult{}, fmt.Errorf("%s source: %w", k, err)
	}
	oldSrc := r.Source.SHA256
	oldTest := r.Test.SHA256
	oldFact := r.Fact
	newTest := oldTest
	if r.Test != (SourceCheck{}) {
		testFile, ok := p.resolveRecordFile(r.TestRepo, r.Test.File)
		if !ok {
			return RuleOpResult{}, fmt.Errorf("%s: cannot resolve test path", k)
		}
		newTest, err = FileSHA256(testFile)
		if err != nil {
			return RuleOpResult{}, fmt.Errorf("%s test: %w", k, err)
		}
	}
	if newFact != "" {
		r.Fact = newFact
	}
	if newExc != "" {
		r.Exception = newExc
	}
	changed := !strings.EqualFold(oldSrc, newSrc) || !strings.EqualFold(oldTest, newTest) || r.Fact != oldFact || newExc != ""
	r.Source.SHA256 = newSrc
	if r.Test != (SourceCheck{}) {
		r.Test.SHA256 = newTest
	}
	r.Reviewed = time.Now().UTC().Format(time.RFC3339)
	if err := writeJSONFile(path, r); err != nil {
		return RuleOpResult{}, err
	}
	status := r.Status
	if status == "" {
		status = "reviewed"
	}
	return RuleOpResult{
		Key:             k,
		Status:          status,
		File:            path,
		Fact:            r.Fact,
		OldFact:         oldFact,
		SourceSHA256:    newSrc,
		OldSourceSHA256: oldSrc,
		TestSHA256:      newTest,
		OldTestSHA256:   oldTest,
		Changed:         changed,
	}, nil
}

type SyncOptions struct {
	Fetch  bool
	Accept bool
}

type RepoSyncState struct {
	Commit       string   `json:"commit,omitempty"`
	SyncedAt     string   `json:"synced_at,omitempty"`
	RemoteRef    string   `json:"remote_ref,omitempty"`
	Behind       int      `json:"behind,omitempty"`
	Ahead        int      `json:"ahead,omitempty"`
	ChangedFiles []string `json:"changed_files,omitempty"`
	StaleTTL     bool     `json:"stale_ttl,omitempty"`
	Error        string   `json:"error,omitempty"`
}

type SyncStateFile struct {
	UpdatedAt string                   `json:"updated_at"`
	Repos     map[string]RepoSyncState `json:"repos"`
}

type CheckDiff struct {
	Name     string `json:"name"`
	File     string `json:"file"`
	Drifted  bool   `json:"drifted"`
	Expected string `json:"expected_sha256"`
	Actual   string `json:"actual_sha256,omitempty"`
	Error    string `json:"error,omitempty"`
}

type SyncReport struct {
	IndexUpdate
	Accepted      bool                     `json:"accepted"`
	Fetched       bool                     `json:"fetched"`
	Repos         map[string]RepoSyncState `json:"repos,omitempty"`
	Checks        []CheckDiff              `json:"checks,omitempty"`
	Watches       []WatchDiff              `json:"watches,omitempty"`
	StaleRules    []string                 `json:"stale_rules,omitempty"`
	ObservedRules []string                 `json:"observed_rules,omitempty"`
	Unverified    []string                 `json:"unverified_rules,omitempty"`
}

func syncStatePath(profilePath string) string {
	base := strings.TrimSuffix(profilePath, filepath.Ext(profilePath))
	return base + ".sync.json"
}

func loadSyncState(profilePath string) SyncStateFile {
	raw, err := fileutil.Read(syncStatePath(profilePath))
	if err != nil {
		return SyncStateFile{Repos: map[string]RepoSyncState{}}
	}
	var st SyncStateFile
	if json.Unmarshal(raw, &st) != nil || st.Repos == nil {
		return SyncStateFile{Repos: map[string]RepoSyncState{}}
	}
	return st
}

// SyncProject inspects local git freshness across registered repos, checks all
// pinned files and glob watches for added/removed/modified files, and lists
// stale or observed rules. Pass Accept=true only after reviewing diffs.
func SyncProject(ctx context.Context, profilePath string, opts SyncOptions) (SyncReport, error) {
	p, err := OpenProject(profilePath)
	if err != nil {
		return SyncReport{}, err
	}
	defer p.Close()
	cfg, _, err := parseProfileFile(p.profilePath)
	if err != nil {
		return SyncReport{}, err
	}
	prevSync := loadSyncState(p.profilePath)
	nextSync := SyncStateFile{
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Repos:     map[string]RepoSyncState{},
	}
	report := SyncReport{
		Accepted: opts.Accept,
		Fetched:  opts.Fetch,
		Repos:    map[string]RepoSyncState{},
	}
	// 1. Inspect registered git repos.
	repoNames := make([]string, 0, len(p.repos))
	for name := range p.repos {
		repoNames = append(repoNames, name)
	}
	sort.Strings(repoNames)
	for _, name := range repoNames {
		r := p.repos[name]
		st := inspectRepo(ctx, r, prevSync.Repos[name], opts.Fetch)
		report.Repos[name] = st
		if opts.Accept && st.Error == "" {
			nextSync.Repos[name] = RepoSyncState{
				Commit:    st.Commit,
				SyncedAt:  nextSync.UpdatedAt,
				RemoteRef: st.RemoteRef,
			}
		} else if prev, ok := prevSync.Repos[name]; ok {
			nextSync.Repos[name] = prev
		}
	}
	// 2. Inspect pinned checks.
	profileDirty := false
	for i, c := range p.checks {
		actual, err := FileSHA256(c.File)
		cd := CheckDiff{Name: c.Name, File: cfg.Checks[i].File, Expected: c.SHA256, Actual: actual}
		if err != nil {
			cd.Drifted = true
			cd.Error = err.Error()
		} else if !strings.EqualFold(actual, c.SHA256) {
			cd.Drifted = true
			if opts.Accept {
				cfg.Checks[i].SHA256 = actual
				profileDirty = true
			}
		}
		report.Checks = append(report.Checks, cd)
	}
	// 3. Inspect directory/glob watches (catches added, removed, modified files!).
	for i, w := range p.watches {
		diff := scanWatch(w)
		if opts.Accept && diff.Error == "" && diff.Drifted {
			cfg.Watches[i].ManifestSHA256 = diff.Actual
			cfg.Watches[i].Files = diff.scannedFile
			profileDirty = true
		}
		report.Watches = append(report.Watches, diff)
	}
	// 4. Audit approved rules.
	if p.MemoryEnabled() {
		_, obs, stale, unv := p.auditRules()
		report.ObservedRules = obs
		report.StaleRules = stale
		report.Unverified = unv
	}
	if opts.Accept {
		if profileDirty {
			if err := writeJSONFile(p.profilePath, cfg); err != nil {
				return SyncReport{}, err
			}
		}
		if len(nextSync.Repos) > 0 {
			if err := writeJSONFile(syncStatePath(p.profilePath), nextSync); err != nil {
				return SyncReport{}, err
			}
		}
		for _, r := range cfg.Repos {
			if r.Extract {
				report.IndexUpdate = updateIndex(ctx, p.profilePath)
				break
			}
		}
	}
	return report, nil
}

func inspectRepo(ctx context.Context, r RepoConfig, prev RepoSyncState, fetch bool) RepoSyncState {
	st := RepoSyncState{RemoteRef: r.Branch, SyncedAt: prev.SyncedAt}
	if _, err := os.Stat(r.Path); err != nil {
		st.Error = "repo path not found"
		return st
	}
	if fetch {
		cmd := exec.CommandContext(ctx, "git", "-C", r.Path, "fetch", "--quiet")
		if out, err := cmd.CombinedOutput(); err != nil {
			st.Error = fmt.Sprintf("git fetch failed: %s", strings.TrimSpace(string(out)))
			return st
		}
	}
	headOut, err := exec.CommandContext(ctx, "git", "-C", r.Path, "rev-parse", "HEAD").Output()
	if err != nil {
		if fetch || r.Branch != "" || r.MaxAgeHours > 0 {
			st.Error = "not a git repository or no commits"
		}
		return st
	}
	st.Commit = strings.TrimSpace(string(headOut))
	if r.Branch != "" {
		cntOut, err := exec.CommandContext(ctx, "git", "-C", r.Path, "rev-list", "--left-right", "--count", "HEAD..."+r.Branch).Output()
		if err == nil {
			fields := strings.Fields(strings.TrimSpace(string(cntOut)))
			if len(fields) == 2 {
				st.Ahead, _ = strconv.Atoi(fields[0])
				st.Behind, _ = strconv.Atoi(fields[1])
			}
		}
		if st.Behind > 0 {
			diffOut, err := exec.CommandContext(ctx, "git", "-C", r.Path, "diff", "--name-only", "HEAD.."+r.Branch).Output()
			if err == nil {
				st.ChangedFiles = splitLines(string(diffOut), 25)
			}
		}
	}
	if len(st.ChangedFiles) == 0 && prev.Commit != "" && prev.Commit != st.Commit {
		diffOut, err := exec.CommandContext(ctx, "git", "-C", r.Path, "diff", "--name-only", prev.Commit+"..HEAD").Output()
		if err == nil {
			st.ChangedFiles = splitLines(string(diffOut), 25)
		}
	}
	if r.MaxAgeHours > 0 {
		if prev.SyncedAt == "" {
			st.StaleTTL = true
		} else if ts, err := time.Parse(time.RFC3339, prev.SyncedAt); err != nil || time.Since(ts) > time.Duration(r.MaxAgeHours)*time.Hour {
			st.StaleTTL = true
		}
	}
	return st
}

type DoctorReport struct {
	Healthy           bool                     `json:"healthy"`
	ReviewedRules     int                      `json:"reviewed_rules"`
	ObservedRules     []string                 `json:"observed_rules,omitempty"`
	StaleRules        []string                 `json:"stale_rules,omitempty"`
	UnverifiedRules   []string                 `json:"unverified_rules,omitempty"`
	DriftedChecks     []CheckDiff              `json:"drifted_checks,omitempty"`
	DriftedWatches    []WatchDiff              `json:"drifted_watches,omitempty"`
	DuplicateHeadings []string                 `json:"duplicate_headings,omitempty"`
	TopologyIssues    []string                 `json:"topology_issues,omitempty"`
	RepoAlerts        map[string]RepoSyncState `json:"repo_alerts,omitempty"`
}

// DoctorProject runs a complete local pre-flight diagnostic before starting a
// coding or migration session.
func DoctorProject(ctx context.Context, profilePath string) (DoctorReport, error) {
	p, err := OpenProject(profilePath)
	if err != nil {
		return DoctorReport{}, err
	}
	defer p.Close()
	syncRep, err := SyncProject(ctx, profilePath, SyncOptions{})
	if err != nil {
		return DoctorReport{}, err
	}
	doc := DoctorReport{
		Healthy: true,
	}
	if p.MemoryEnabled() {
		reviewed, obs, stale, unv := p.auditRules()
		doc.ReviewedRules = reviewed
		doc.ObservedRules = obs
		doc.StaleRules = stale
		doc.UnverifiedRules = unv
		if len(stale) > 0 || len(unv) > 0 {
			doc.Healthy = false
		}
	}
	for _, c := range syncRep.Checks {
		if c.Drifted || c.Error != "" {
			doc.DriftedChecks = append(doc.DriftedChecks, c)
			doc.Healthy = false
		}
	}
	for _, w := range syncRep.Watches {
		if w.Drifted || w.Error != "" {
			doc.DriftedWatches = append(doc.DriftedWatches, w)
			doc.Healthy = false
		}
	}
	// Check duplicate headings across the Markdown vault.
	headings := map[string][]string{}
	_ = p.notes.walk(func(s part) {
		h := strings.ToLower(strings.TrimSpace(s.heading))
		if h == "" || s.body == "" {
			return
		}
		headings[h] = append(headings[h], s.source)
	})
	for h, sources := range headings {
		if len(sources) > 1 {
			doc.DuplicateHeadings = append(doc.DuplicateHeadings, fmt.Sprintf("%s (%s)", h, strings.Join(sources, ", ")))
		}
	}
	sort.Strings(doc.DuplicateHeadings)
	if len(doc.DuplicateHeadings) > 0 {
		doc.Healthy = false
	}
	// Audit topology graph.
	doc.TopologyIssues = p.auditTopology()
	if len(doc.TopologyIssues) > 0 {
		doc.Healthy = false
	}
	// Flag stale or behind repos.
	for name, st := range syncRep.Repos {
		if st.Error != "" || st.Behind > 0 || st.StaleTTL {
			if doc.RepoAlerts == nil {
				doc.RepoAlerts = map[string]RepoSyncState{}
			}
			doc.RepoAlerts[name] = st
			doc.Healthy = false
		}
	}
	return doc, nil
}

func (p *Project) auditRules() (reviewed int, observed, stale, unverified []string) {
	root, err := p.openMemory()
	if err != nil {
		return 0, nil, nil, []string{"memory_dir_unavailable"}
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return 0, nil, nil, []string{"memory_dir_unreadable"}
	}
	for _, e := range entries {
		k, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validKey(k) {
			continue
		}
		fact := p.checkedFact(root, k, false)
		switch fact.State {
		case "reviewed":
			reviewed++
		case "observed":
			observed = append(observed, k)
		case "stale":
			stale = append(stale, k)
		default:
			unverified = append(unverified, k)
		}
	}
	sort.Strings(observed)
	sort.Strings(stale)
	sort.Strings(unverified)
	return reviewed, observed, stale, unverified
}

func resolveOperatorFile(p *Project, repoName, rawPath string) (displayName, absFile, resolvedRepo string, err error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return "", "", "", errors.New("file path is required")
	}
	if strings.TrimSpace(repoName) != "" {
		rKey := strings.ToLower(strings.TrimSpace(repoName))
		r, ok := p.repos[rKey]
		if !ok {
			return "", "", "", fmt.Errorf("unknown repo %q in profile", repoName)
		}
		var full string
		if filepath.IsAbs(rawPath) {
			full, err = canonical(rawPath)
			if err != nil {
				return "", "", "", err
			}
		} else {
			full, err = canonical(filepath.Join(r.Path, rawPath))
			if err != nil {
				return "", "", "", err
			}
		}
		repoRoot, err := canonical(r.Path)
		if err != nil {
			return "", "", "", err
		}
		rel, err := filepath.Rel(repoRoot, full)
		if err != nil || !filepath.IsLocal(rel) {
			return "", "", "", fmt.Errorf("file %q must stay inside repo %q", rawPath, repoName)
		}
		return filepath.ToSlash(rel), full, rKey, nil
	}
	full, err := canonical(rawPath)
	if err != nil {
		return "", "", "", err
	}
	// If the file happens to sit inside a registered repo, automatically make it portable!
	for rKey, r := range p.repos {
		repoRoot, e := canonical(r.Path)
		if e != nil {
			continue
		}
		if rel, e := filepath.Rel(repoRoot, full); e == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel), full, rKey, nil
		}
	}
	name := filepath.Base(full)
	if !filepath.IsLocal(rawPath) {
		return name, full, "", nil
	}
	return filepath.ToSlash(filepath.Clean(rawPath)), full, "", nil
}

func storedRecordPath(repoName, relName, absFile string) string {
	if repoName != "" {
		return relName
	}
	return absFile
}

func cleanStrings(items []string) []string {
	var out []string
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func splitLines(raw string, limit int) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func writeJSONFile(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return fileutil.Replace(path, b)
}
