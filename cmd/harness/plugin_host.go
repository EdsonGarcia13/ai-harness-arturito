package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/fileutil"
	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
)

var pluginProjectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

type pluginRegistry struct {
	Profiles map[string]string `json:"profiles"` // name -> absolute profile path
}

// pluginHost manages the active *review.Project for a long-lived plugin MCP
// server, allowing the human operator to switch or create isolated projects
// live from the Arturito dashboard without restarting MCP.
type pluginHost struct {
	// Serialize dashboard snapshots, edits and switches, including their file I/O.
	// Ordinary reads only take mu when acquiring the current project.
	editMu     sync.Mutex
	activation string
	mu         sync.RWMutex
	dataDir    string
	activePath string
	current    *review.Project
	onSwitch   func()
}

func openPluginHost(pluginData string) (*pluginHost, error) {
	absDir, err := filepath.Abs(pluginData)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0700); err != nil {
		return nil, err
	}
	host := strings.TrimSpace(os.Getenv("ARTURITO_HOST"))
	pointer := "active-profile.txt"
	if host != "" {
		if !pluginProjectNamePattern.MatchString(host) {
			return nil, errors.New("invalid ARTURITO_HOST")
		}
		pointer = "active-profile-" + host + ".txt"
	}
	h := &pluginHost{dataDir: absDir, activePath: filepath.Join(absDir, pointer), activation: rand.Text()}
	lock, err := h.lockLibrary(context.Background())
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	profilePath, persistPtr, err := resolvePluginProfile(absDir, h.activePtrPath())
	if err != nil {
		return nil, err
	}
	p, err := review.OpenProject(profilePath)
	if err != nil {
		return nil, err
	}
	h.current = p
	if err := h.ensureRegistered(p.ProjectName(), p.ProfilePath()); err != nil {
		p.Close()
		return nil, err
	}
	// Persist the host's initial selection (inherited legacy or fresh default)
	// ONLY after OpenProject and ensureRegistered succeed, so a corrupt profile
	// is never pinned and later standalone edits to active-profile.txt cannot
	// hijack this host on restart.
	if persistPtr {
		if err := fileutil.Replace(h.activePtrPath(), []byte(p.ProfilePath()+"\n")); err != nil {
			p.Close()
			return nil, err
		}
	}
	return h, nil
}

func (h *pluginHost) Close() error {
	h.editMu.Lock()
	defer h.editMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current != nil {
		err := h.current.Close()
		h.current = nil
		return err
	}
	return nil
}

func (h *pluginHost) Current() *review.Project {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.current
}

func (h *pluginHost) registryPath() string {
	return filepath.Join(h.dataDir, "registry.json")
}

func (h *pluginHost) activePtrPath() string {
	return h.activePath
}

// Serialize registration and read/modify/write dashboard edits across hosts.
// SQLite separately serializes vector updates.
func (h *pluginHost) lockLibrary(ctx context.Context) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(h.dataDir, ".library.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for tryLibraryLock(f) != nil {
		if time.Now().After(deadline) {
			f.Close()
			return nil, errors.New("project library busy: refresh and retry")
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
	return f, nil
}

func (h *pluginHost) loadRegistry() (pluginRegistry, error) {
	reg := pluginRegistry{Profiles: map[string]string{}}
	raw, err := fileutil.Read(h.registryPath())
	if err == nil {
		if err := json.Unmarshal(raw, &reg); err != nil {
			return reg, errors.New("invalid project registry: restore registry.json before editing")
		}
		if reg.Profiles == nil {
			reg.Profiles = map[string]string{}
		}
	} else if !os.IsNotExist(err) {
		return reg, err
	}
	// Discover default profile and any projects under <dataDir>/projects/<name>/<name>.profile.json
	defPath := filepath.Join(h.dataDir, "default.profile.json")
	if _, err := os.Stat(defPath); err == nil {
		if _, ok := reg.Profiles["default"]; !ok {
			reg.Profiles["default"] = defPath
		}
	}
	projRoot := filepath.Join(h.dataDir, "projects")
	if entries, err := os.ReadDir(projRoot); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			cand := filepath.Join(projRoot, e.Name(), e.Name()+".profile.json")
			if _, err := os.Stat(cand); err == nil {
				if _, ok := reg.Profiles[e.Name()]; !ok {
					reg.Profiles[e.Name()] = cand
				}
			}
		}
	}
	return reg, nil
}

func (h *pluginHost) saveRegistry(reg pluginRegistry) error {
	b, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return fileutil.Replace(h.registryPath(), b)
}

func (h *pluginHost) ensureRegistered(name, profilePath string) error {
	reg, err := h.loadRegistry()
	if err != nil {
		return err
	}
	for _, existing := range reg.Profiles {
		if sameProfile(existing, profilePath) {
			return nil
		}
	}
	if _, exists := reg.Profiles[name]; exists {
		return errors.New("project name already registered to another profile")
	}
	reg.Profiles[name] = profilePath
	return h.saveRegistry(reg)
}

func sameProfile(a, b string) bool {
	x, e := os.Stat(a)
	y, f := os.Stat(b)
	return e == nil && f == nil && os.SameFile(x, y)
}

func (h *pluginHost) listProjects(reg pluginRegistry) []review.ProjectEntry {
	cur := h.Current()
	curPath := ""
	if cur != nil {
		curPath = cur.ProfilePath()
	}
	names := make([]string, 0, len(reg.Profiles))
	for n := range reg.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []review.ProjectEntry
	for _, n := range names {
		prof := reg.Profiles[n]
		if _, err := os.Stat(prof); err != nil {
			continue
		}
		active := sameProfile(prof, curPath)
		model := ""
		if active && cur != nil {
			model = cur.ModelName()
		}
		out = append(out, review.ProjectEntry{
			Name:    n,
			Profile: prof,
			Active:  active,
			Model:   model,
		})
	}
	return out
}

func (h *pluginHost) Dashboard(ctx context.Context) (review.DashboardSnapshot, error) {
	h.editMu.Lock()
	defer h.editMu.Unlock()
	return h.dashboardLocked(ctx)
}

func (h *pluginHost) dashboardLocked(ctx context.Context) (review.DashboardSnapshot, error) {
	cur := h.Current()
	if cur == nil {
		return review.DashboardSnapshot{}, errors.New("no active project")
	}
	revision, err := h.revisionLocked(cur)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	snap, err := cur.Dashboard(ctx)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	if after, err := h.revisionLocked(cur); err != nil || after != revision {
		return review.DashboardSnapshot{}, errors.New("profile changed while loading dashboard: refresh and retry")
	}
	snap.EditRevision = revision
	snap.CanSwitch = true
	reg, err := h.loadRegistry()
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	snap.Projects = h.listProjects(reg)
	return snap, nil
}

type switchProjectInput struct {
	Name string `json:"name"`
}

func (h *pluginHost) SwitchProject(ctx context.Context, in switchProjectInput) (review.DashboardSnapshot, error) {
	h.editMu.Lock()
	defer h.editMu.Unlock()
	return h.switchProjectLocked(ctx, in)
}

func (h *pluginHost) switchProjectLocked(ctx context.Context, in switchProjectInput) (review.DashboardSnapshot, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return review.DashboardSnapshot{}, errors.New("project name is required")
	}
	reg, err := h.loadRegistry()
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	target, ok := reg.Profiles[name]
	if !ok {
		return review.DashboardSnapshot{}, fmt.Errorf("unknown project %q", name)
	}
	next, err := review.OpenProject(target)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	if err := fileutil.Replace(h.activePtrPath(), []byte(next.ProfilePath()+"\n")); err != nil {
		next.Close()
		return review.DashboardSnapshot{}, err
	}
	h.activateLocked(next)
	return h.dashboardLocked(ctx)
}

type createProjectInput struct {
	Name     string `json:"name"`
	Semantic bool   `json:"semantic,omitempty"`
}

func (h *pluginHost) CreateProject(ctx context.Context, in createProjectInput) (review.DashboardSnapshot, error) {
	h.editMu.Lock()
	defer h.editMu.Unlock()
	lock, err := h.lockLibrary(ctx)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	defer lock.Close()
	name := strings.ToLower(strings.TrimSpace(in.Name))
	if !pluginProjectNamePattern.MatchString(name) {
		return review.DashboardSnapshot{}, errors.New("use lowercase letters, numbers, hyphens or underscores (e.g. orders-kafka)")
	}
	reg, err := h.loadRegistry()
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	if _, exists := reg.Profiles[name]; exists {
		return review.DashboardSnapshot{}, fmt.Errorf("project %q already exists", name)
	}
	projDir := filepath.Join(h.dataDir, "projects", name)
	rep, err := review.InitProject(projDir, name, in.Semantic)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	reg.Profiles[name] = rep.Profile
	if err := h.saveRegistry(reg); err != nil {
		return review.DashboardSnapshot{}, err
	}
	return h.switchProjectLocked(ctx, switchProjectInput{Name: name})
}

type linkProfileInput struct {
	Name    string `json:"name"`
	Profile string `json:"profile"`
}

func (h *pluginHost) LinkProfile(ctx context.Context, in linkProfileInput) (review.DashboardSnapshot, error) {
	h.editMu.Lock()
	defer h.editMu.Unlock()
	lock, err := h.lockLibrary(ctx)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	defer lock.Close()
	profPath := strings.TrimSpace(in.Profile)
	if profPath == "" {
		return review.DashboardSnapshot{}, errors.New("profile path is required")
	}
	absProf, err := filepath.Abs(profPath)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	p, err := review.OpenProject(absProf)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	name := strings.ToLower(strings.TrimSpace(in.Name))
	if name == "" {
		name = strings.ToLower(p.ProjectName())
	}
	if !pluginProjectNamePattern.MatchString(name) {
		_ = p.Close()
		return review.DashboardSnapshot{}, errors.New("invalid project name: use lowercase letters, numbers, hyphens or underscores")
	}
	reg, err := h.loadRegistry()
	if err != nil {
		p.Close()
		return review.DashboardSnapshot{}, err
	}
	if existing, exists := reg.Profiles[name]; exists && !sameProfile(existing, p.ProfilePath()) {
		p.Close()
		return review.DashboardSnapshot{}, errors.New("project name already registered to another profile")
	}
	for n, path := range reg.Profiles {
		if sameProfile(path, p.ProfilePath()) {
			p.Close()
			return h.switchProjectLocked(ctx, switchProjectInput{Name: n})
		}
	}
	reg.Profiles[name] = p.ProfilePath()
	if err := h.saveRegistry(reg); err != nil {
		_ = p.Close()
		return review.DashboardSnapshot{}, err
	}
	if err := fileutil.Replace(h.activePtrPath(), []byte(p.ProfilePath()+"\n")); err != nil {
		p.Close()
		return review.DashboardSnapshot{}, err
	}
	h.activateLocked(p)
	return h.dashboardLocked(ctx)
}

type addRepoUIInput struct {
	EditRevision string `json:"edit_revision"`
	Path         string `json:"path"`
	Name         string `json:"name,omitempty"`
	Branch       string `json:"branch,omitempty"`
}

func (h *pluginHost) activateLocked(next *review.Project) {
	h.activation = rand.Text()
	h.mu.Lock()
	old, cb := h.current, h.onSwitch
	h.current = next
	h.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if cb != nil {
		cb()
	}
}

// Bind both writes to the exact dashboard instance and profile contents.
// Switching away and back must also invalidate a pending confirmation.
func (h *pluginHost) revisionLocked(cur *review.Project) (string, error) {
	digest, err := review.FileSHA256(cur.ProfilePath())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(h.activation+digest))), nil
}

func (h *pluginHost) editTargetLocked(expected string) (*review.Project, error) {
	cur := h.Current()
	if cur == nil {
		return nil, errors.New("no active project")
	}
	actual, err := h.revisionLocked(cur)
	if err != nil {
		return nil, err
	}
	if expected != actual {
		return nil, errors.New("project changed: refresh the dashboard before editing repositories")
	}
	return cur, nil
}

func (h *pluginHost) reopenCurrent() error {
	cur := h.Current()
	if cur == nil {
		return errors.New("no active project")
	}
	next, err := review.OpenProject(cur.ProfilePath())
	if err != nil {
		return err
	}
	h.activateLocked(next)
	return nil
}

func (h *pluginHost) AddRepo(ctx context.Context, in addRepoUIInput) (review.DashboardSnapshot, error) {
	return h.editRepos(ctx, in.EditRevision, func(profile string) (review.IndexUpdate, error) {
		report, err := review.RegisterRepo(ctx, profile, review.AddRepoInput{
			Path: in.Path, Name: in.Name, Branch: in.Branch,
		})
		return report.IndexUpdate, err
	})
}

type removeRepoUIInput struct {
	EditRevision string `json:"edit_revision"`
	Name         string `json:"name"`
}

func (h *pluginHost) RemoveRepo(ctx context.Context, in removeRepoUIInput) (review.DashboardSnapshot, error) {
	return h.editRepos(ctx, in.EditRevision, func(profile string) (review.IndexUpdate, error) {
		report, err := review.UnregisterRepo(profile, in.Name)
		return report.IndexUpdate, err
	})
}

func (h *pluginHost) editRepos(ctx context.Context, revision string, edit func(string) (review.IndexUpdate, error)) (review.DashboardSnapshot, error) {
	snap, pending, err := h.applyRepoEdit(ctx, revision, edit)
	if err != nil {
		return snap, err
	}
	// The snapshot belongs to the edited profile even if this host switches
	// projects during indexing. A subsequent edit must still check its revision.
	snap.IndexUpdate = pending.Refresh(ctx)
	return snap, nil
}

func (h *pluginHost) applyRepoEdit(ctx context.Context, revision string, edit func(string) (review.IndexUpdate, error)) (review.DashboardSnapshot, review.IndexUpdate, error) {
	h.editMu.Lock()
	defer h.editMu.Unlock()
	lock, err := h.lockLibrary(ctx)
	if err != nil {
		return review.DashboardSnapshot{}, review.IndexUpdate{}, err
	}
	defer lock.Close()
	cur, err := h.editTargetLocked(revision)
	if err != nil {
		return review.DashboardSnapshot{}, review.IndexUpdate{}, err
	}
	pending, err := edit(cur.ProfilePath())
	if err != nil {
		return review.DashboardSnapshot{}, review.IndexUpdate{}, err
	}
	if err := h.reopenCurrent(); err != nil {
		return review.DashboardSnapshot{}, review.IndexUpdate{}, err
	}
	snap, err := h.dashboardLocked(ctx)
	return snap, pending, err
}
