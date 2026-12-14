package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDashboardRejectsStaleRepositoryEdits(t *testing.T) {
	t.Setenv("ARTURITO_PROFILE", "")
	h, err := openPluginHost(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	ctx := t.Context()
	var first string
	for _, name := range []string{"alpha", "beta"} {
		d, err := h.CreateProject(ctx, createProjectInput{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "event.proto"), []byte("schema"), 0600); err != nil {
			t.Fatal(err)
		}
		d, err = h.AddRepo(ctx, addRepoUIInput{Name: "orders", Path: dir, EditRevision: d.EditRevision})
		if err != nil {
			t.Fatal(err)
		}
		if name == "alpha" {
			first = d.EditRevision
		}
	}
	reject := func(revision string) {
		t.Helper()
		if _, err := h.RemoveRepo(ctx, removeRepoUIInput{Name: "orders", EditRevision: revision}); err == nil {
			t.Fatal("stale removal accepted")
		}
		if _, err := h.AddRepo(ctx, addRepoUIInput{Name: "extra", Path: t.TempDir(), EditRevision: revision}); err == nil {
			t.Fatal("stale addition accepted")
		}
		d, err := h.Dashboard(ctx)
		if err != nil || len(d.Repos) != 1 || d.Repos[0] != "orders" {
			t.Fatalf("unexpected repos %v, err %v", d.Repos, err)
		}
	}
	reject("")
	reject(first)
	d, err := h.SwitchProject(ctx, switchProjectInput{Name: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	reject(first)
	// Even an external edit without switching invalidates a cached card.
	raw, err := os.ReadFile(d.Profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.Profile, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	reject(d.EditRevision)
}
