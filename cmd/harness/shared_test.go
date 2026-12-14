package main

import (
	"os"
	"path/filepath"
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

	// Enabling ARTURITO_HOST=antigravity must preserve "orders" AND persist it to
	// active-profile-antigravity.txt so later standalone switches do not change it.
	t.Setenv("ARTURITO_HOST", "antigravity")
	h2, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	if h2.Current().ProfilePath() != orders.Profile {
		h2.Close()
		t.Fatalf("expected legacy active-profile.txt to preserve orders (%s), got %s", orders.Profile, h2.Current().ProfilePath())
	}
	h2.Close()

	// Standalone host switches active-profile.txt to "payments".
	t.Setenv("ARTURITO_HOST", "")
	h3, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	payments, err := h3.CreateProject(ctx, createProjectInput{Name: "payments"})
	if err != nil {
		h3.Close()
		t.Fatal(err)
	}
	h3.Close()
	if payments.Profile == orders.Profile {
		t.Fatal("expected distinct payments profile")
	}

	// Restarting ARTURITO_HOST=antigravity must still reopen "orders", not "payments".
	t.Setenv("ARTURITO_HOST", "antigravity")
	h4, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	defer h4.Close()
	if h4.Current().ProfilePath() != orders.Profile {
		t.Fatalf("antigravity lost persisted selection after standalone switch: want %s, got %s", orders.Profile, h4.Current().ProfilePath())
	}
}

func TestHostFallbackDoesNotPersistCorruptLegacyProfile(t *testing.T) {
	ctx := t.Context()
	t.Setenv("ARTURITO_PROFILE", "")
	t.Setenv("ARTURITO_MODEL_DIR", "")
	library := t.TempDir()

	// Create valid "orders" project first.
	t.Setenv("ARTURITO_HOST", "")
	h1, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	orders, err := h1.CreateProject(ctx, createProjectInput{Name: "orders"})
	if err != nil {
		h1.Close()
		t.Fatal(err)
	}
	h1.Close()

	// Corrupt active-profile.txt to point to an existing but invalid JSON profile.
	corrupt := filepath.Join(library, "corrupt.profile.json")
	if err := os.WriteFile(corrupt, []byte("{not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	legacyPtr := filepath.Join(library, "active-profile.txt")
	if err := os.WriteFile(legacyPtr, []byte(corrupt+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Opening with ARTURITO_HOST=antigravity must fail AND must NOT create active-profile-antigravity.txt.
	t.Setenv("ARTURITO_HOST", "antigravity")
	if hBad, err := openPluginHost(library); err == nil {
		hBad.Close()
		t.Fatal("expected corrupt inherited profile to fail")
	}
	hostPtr := filepath.Join(library, "active-profile-antigravity.txt")
	if _, err := os.Stat(hostPtr); !os.IsNotExist(err) {
		t.Fatalf("corrupt inherited profile must not be persisted to %s, err=%v", hostPtr, err)
	}

	// Fixing active-profile.txt to point to valid "orders" must recover Antigravity cleanly.
	if err := os.WriteFile(legacyPtr, []byte(orders.Profile+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hGood, err := openPluginHost(library)
	if err != nil {
		t.Fatalf("expected recovery after fixing active-profile.txt: %v", err)
	}
	defer hGood.Close()
	if hGood.Current().ProfilePath() != orders.Profile {
		t.Fatalf("expected orders (%s), got %s", orders.Profile, hGood.Current().ProfilePath())
	}
	if _, err := os.Stat(hostPtr); err != nil {
		t.Fatalf("expected validated inherited profile persisted to %s: %v", hostPtr, err)
	}
}

func TestFreshNamedHostDefaultPointerIsolatedFromLaterStandaloneSwitch(t *testing.T) {
	ctx := t.Context()
	t.Setenv("ARTURITO_PROFILE", "")
	t.Setenv("ARTURITO_MODEL_DIR", "")
	library := t.TempDir()

	// Named host opens a brand-new library on "default".
	t.Setenv("ARTURITO_HOST", "antigravity")
	h1, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	defaultProf := h1.Current().ProfilePath()
	h1.Close()

	// Standalone host later creates and switches active-profile.txt to "payments".
	t.Setenv("ARTURITO_HOST", "")
	h2, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h2.CreateProject(ctx, createProjectInput{Name: "payments"}); err != nil {
		h2.Close()
		t.Fatal(err)
	}
	h2.Close()

	// Restarting Antigravity must remain on "default", not silently switch to "payments".
	t.Setenv("ARTURITO_HOST", "antigravity")
	h3, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	defer h3.Close()
	if h3.Current().ProfilePath() != defaultProf {
		t.Fatalf("named host silently jumped from default (%s) to %s after standalone switch", defaultProf, h3.Current().ProfilePath())
	}
}
