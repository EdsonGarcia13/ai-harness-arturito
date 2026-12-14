package main

import (
	"os"
	"testing"
)

func TestSharedLibrary(t *testing.T) {
	ctx := t.Context()
	t.Setenv("ARTURITO_PROFILE", "")
	t.Setenv("ARTURITO_MODEL_DIR", "")
	library := t.TempDir()
	open := func(host string) *pluginHost {
		t.Helper()
		t.Setenv("ARTURITO_HOST", host)
		h, err := openPluginHost(library)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.Close() })
		return h
	}
	a, b := open("codex"), open("antigravity")
	first, err := a.CreateProject(ctx, createProjectInput{Name: "orders"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.SwitchProject(ctx, switchProjectInput{Name: "orders"})
	if err != nil || first.Profile != second.Profile {
		t.Fatal(second, err)
	}
	type result struct{ err error }
	resultCh := make(chan result, 2)
	add := func(h *pluginHost, revision, name, root string) {
		_, e := h.AddRepo(ctx, addRepoUIInput{Path: root, Name: name, EditRevision: revision})
		resultCh <- result{e}
	}
	go add(a, first.EditRevision, "left", t.TempDir())
	go add(b, second.EditRevision, "right", t.TempDir())
	r1, r2 := <-resultCh, <-resultCh
	if (r1.err == nil) == (r2.err == nil) {
		t.Fatal("expected one stale edit", r1.err, r2.err)
	}
	d, err := b.Dashboard(ctx)
	if err != nil || len(d.Repos) != 1 {
		t.Fatal(d, err)
	}
	d, err = a.LinkProfile(ctx, linkProfileInput{Name: "alias", Profile: first.Profile})
	if err != nil || len(d.Projects) != 2 {
		t.Fatal("duplicate profile", d, err)
	}
	other, err := a.CreateProject(ctx, createProjectInput{Name: "payments"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.LinkProfile(ctx, linkProfileInput{Name: "orders", Profile: other.Profile}); err == nil {
		t.Fatal("conflicting name")
	}
	if open("codex").Current().ProfilePath() != other.Profile || open("antigravity").Current().ProfilePath() != first.Profile {
		t.Fatal("shared active pointer")
	}
	if err := os.WriteFile(a.registryPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateProject(ctx, createProjectInput{Name: "lost"}); err == nil {
		t.Fatal("corrupt registry silently overwritten")
	}
}

func TestHostFallbackPreservesLegacyActiveProfile(t *testing.T) {
	ctx := t.Context()
	t.Setenv("ARTURITO_PROFILE", "")
	t.Setenv("ARTURITO_MODEL_DIR", "")
	library := t.TempDir()

	// Standalone host (no ARTURITO_HOST) creates and selects "orders" in active-profile.txt.
	t.Setenv("ARTURITO_HOST", "")
	h1, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	orders, err := h1.CreateProject(ctx, createProjectInput{Name: "orders"})
	if err != nil {
		t.Fatal(err)
	}
	h1.Close()

	// Enabling ARTURITO_HOST=antigravity must preserve "orders" instead of reverting to "default".
	t.Setenv("ARTURITO_HOST", "antigravity")
	h2, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	defer h2.Close()
	if h2.Current().ProfilePath() != orders.Profile {
		t.Fatalf("expected legacy active-profile.txt to preserve orders (%s), got %s", orders.Profile, h2.Current().ProfilePath())
	}
}
