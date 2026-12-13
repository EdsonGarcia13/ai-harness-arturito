package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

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
	mu       sync.RWMutex
	dataDir  string
	current  *review.Project
	onSwitch func()
}

func openPluginHost(pluginData string) (*pluginHost, error) {
	absDir, err := filepath.Abs(pluginData)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0700); err != nil {
		return nil, err
	}
	profilePath, err := resolvePluginProfile(absDir)
	if err != nil {
		return nil, err
	}
	p, err := review.OpenProject(profilePath)
	if err != nil {
		return nil, err
	}
	h := &pluginHost{dataDir: absDir, current: p}
	h.ensureRegistered(p.ProjectName(), p.ProfilePath())
	return h, nil
}

func (h *pluginHost) Close() error {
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
	return filepath.Join(h.dataDir, "active-profile.txt")
}

func (h *pluginHost) loadRegistry() pluginRegistry {
	reg := pluginRegistry{Profiles: map[string]string{}}
	raw, err := os.ReadFile(h.registryPath())
	if err == nil {
		_ = json.Unmarshal(raw, &reg)
		if reg.Profiles == nil {
			reg.Profiles = map[string]string{}
		}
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
	return reg
}

func (h *pluginHost) saveRegistry(reg pluginRegistry) error {
	b, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(h.registryPath(), b, 0600)
}

func (h *pluginHost) ensureRegistered(name, profilePath string) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(profilePath) == "" {
		return
	}
	reg := h.loadRegistry()
	if reg.Profiles[name] != profilePath {
		reg.Profiles[name] = profilePath
		_ = h.saveRegistry(reg)
	}
}

func (h *pluginHost) listProjects() []review.ProjectEntry {
	cur := h.Current()
	curPath := ""
	if cur != nil {
		curPath = cur.ProfilePath()
	}
	reg := h.loadRegistry()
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
		active := strings.EqualFold(filepath.Clean(prof), filepath.Clean(curPath))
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
	cur := h.Current()
	if cur == nil {
		return review.DashboardSnapshot{}, errors.New("no active project")
	}
	snap, err := cur.Dashboard(ctx)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	snap.CanSwitch = true
	snap.Projects = h.listProjects()
	return snap, nil
}

type switchProjectInput struct {
	Name string `json:"name"`
}

func (h *pluginHost) SwitchProject(ctx context.Context, in switchProjectInput) (review.DashboardSnapshot, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return review.DashboardSnapshot{}, errors.New("project name is required")
	}
	reg := h.loadRegistry()
	target, ok := reg.Profiles[name]
	if !ok {
		return review.DashboardSnapshot{}, fmt.Errorf("unknown project %q", name)
	}
	next, err := review.OpenProject(target)
	if err != nil {
		return review.DashboardSnapshot{}, err
	}
	h.mu.Lock()
	old := h.current
	h.current = next
	cb := h.onSwitch
	h.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if cb != nil {
		cb()
	}
	_ = os.WriteFile(h.activePtrPath(), []byte(next.ProfilePath()+"\n"), 0600)
	return h.Dashboard(ctx)
}

type createProjectInput struct {
	Name     string `json:"name"`
	Semantic bool   `json:"semantic,omitempty"`
}

func (h *pluginHost) CreateProject(ctx context.Context, in createProjectInput) (review.DashboardSnapshot, error) {
	name := strings.ToLower(strings.TrimSpace(in.Name))
	if !pluginProjectNamePattern.MatchString(name) {
		return review.DashboardSnapshot{}, errors.New("use lowercase letters, numbers, hyphens or underscores (e.g. orders-kafka)")
	}
	reg := h.loadRegistry()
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
	return h.SwitchProject(ctx, switchProjectInput{Name: name})
}

type linkProfileInput struct {
	Name    string `json:"name"`
	Profile string `json:"profile"`
}

func (h *pluginHost) LinkProfile(ctx context.Context, in linkProfileInput) (review.DashboardSnapshot, error) {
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
	reg := h.loadRegistry()
	reg.Profiles[name] = p.ProfilePath()
	if err := h.saveRegistry(reg); err != nil {
		_ = p.Close()
		return review.DashboardSnapshot{}, err
	}
	h.mu.Lock()
	old := h.current
	h.current = p
	cb := h.onSwitch
	h.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if cb != nil {
		cb()
	}
	_ = os.WriteFile(h.activePtrPath(), []byte(p.ProfilePath()+"\n"), 0600)
	return h.Dashboard(ctx)
}

type addRepoUIInput struct {
	Path   string `json:"path"`
	Name   string `json:"name,omitempty"`
	Branch string `json:"branch,omitempty"`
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
	h.mu.Lock()
	old := h.current
	h.current = next
	cb := h.onSwitch
	h.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if cb != nil {
		cb()
	}
	return nil
}

func (h *pluginHost) AddRepo(ctx context.Context, in addRepoUIInput) (review.DashboardSnapshot, error) {
	cur := h.Current()
	if cur == nil {
		return review.DashboardSnapshot{}, errors.New("no active project")
	}
	if _, err := review.AddRepo(ctx, cur.ProfilePath(), review.AddRepoInput{
		Path:   in.Path,
		Name:   in.Name,
		Branch: in.Branch,
	}); err != nil {
		return review.DashboardSnapshot{}, err
	}
	if err := h.reopenCurrent(); err != nil {
		return review.DashboardSnapshot{}, err
	}
	return h.Dashboard(ctx)
}

type removeRepoUIInput struct {
	Name string `json:"name"`
}

func (h *pluginHost) RemoveRepo(ctx context.Context, in removeRepoUIInput) (review.DashboardSnapshot, error) {
	cur := h.Current()
	if cur == nil {
		return review.DashboardSnapshot{}, errors.New("no active project")
	}
	if _, err := review.RemoveRepo(cur.ProfilePath(), in.Name); err != nil {
		return review.DashboardSnapshot{}, err
	}
	if err := h.reopenCurrent(); err != nil {
		return review.DashboardSnapshot{}, err
	}
	return h.Dashboard(ctx)
}
