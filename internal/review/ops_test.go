package review

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitRuleWatchSyncAndDoctorLifecycle(t *testing.T) {
	dir := t.TempDir()
	workspace := filepath.Join(dir, "harness-state")
	repoDir := filepath.Join(dir, "billing-repo")
	if err := os.MkdirAll(filepath.Join(repoDir, "schemas"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoDir, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(repoDir, "schemas", "InvoiceCreated.v1.avsc"), `{"type":"record","name":"InvoiceCreated"}`)
	put(t, filepath.Join(repoDir, "src", "invoice.go"), "package billing\n// round half up")
	put(t, filepath.Join(repoDir, "src", "invoice_test.go"), "package billing\n// test rounding")

	// Initialize a real git repo to verify SyncProject git commit tracking.
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Tester", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("add", ".")
	runGit("commit", "-m", "initial")

	// 1. Init workspace (and verify optional --semantic mode).
	semRep, err := InitProject(filepath.Join(dir, "semantic-state"), "sem", true)
	if err != nil {
		t.Fatal(err)
	}
	semCfg, _, err := parseProfileFile(semRep.Profile)
	if err != nil || semCfg.Model != "gemma2" || !semCfg.Cache {
		t.Fatal("expected gemma2 + cache for --semantic init:", semCfg, err)
	}
	initRep, err := InitProject(workspace, "billing")
	if err != nil {
		t.Fatal(err)
	}
	// Configure repo, glob watch, and custom domain alias in the profile.
	cfg, _, err := parseProfileFile(initRep.Profile)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Repos = []RepoConfig{{Name: "billing", Path: repoDir, MaxAgeHours: 24}}
	cfg.Watches = []SourceWatch{{
		Name:     "billing-schemas",
		Repo:     "billing",
		Patterns: []string{"schemas/**/*.avsc"},
	}}
	cfg.Aliases = map[string]string{"factura": "billing", "redondeo": "rounding"}
	if err := writeJSONFile(initRep.Profile, cfg); err != nil {
		t.Fatal(err)
	}

	// 2. Sync --accept initializes watch manifest hash and sync state.
	rep, err := SyncProject(t.Context(), initRep.Profile, SyncOptions{Accept: true})
	if err != nil || len(rep.Watches) != 1 || !rep.Watches[0].Drifted || rep.Watches[0].FileCount != 1 {
		t.Fatal("unexpected initial sync:", rep, err)
	}

	// 3. Add a reviewed rule with portable repo-relative paths and external ref.
	if _, err := AddRule(initRep.Profile, AddRuleInput{
		Key:          "billing.v1.rounding",
		Fact:         "Use half-up rounding in integer cents",
		Exception:    "Tax line items round per jurisdiction",
		Source:       "src/invoice.go",
		Test:         "src/invoice_test.go",
		Repo:         "billing",
		ExternalRefs: []string{"JIRA-77"},
	}); err != nil {
		t.Fatal(err)
	}

	// 4. Open project once (simulating long-lived MCP) and verify custom aliases + multi-repo workdir.
	p, err := OpenProject(initRep.Profile)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	if !p.AllowsWorkdir(repoDir) || !p.AllowsWorkdir(filepath.Join(repoDir, "src")) || p.AllowsWorkdir(dir) {
		t.Fatal("unexpected AllowsWorkdir behavior")
	}
	routed, err := p.Route(RouteInput{Task: "Revisa el redondeo de factura v1"})
	if err != nil || routed.Mode != "preload" || len(routed.Facts) != 1 || routed.Facts[0].Key != "billing.v1.rounding" {
		t.Fatal("expected custom-alias preload:", routed, err)
	}

	// 5. Simulate another team adding a NEW schema file in the microservice!
	put(t, filepath.Join(repoDir, "schemas", "InvoiceVoided.v1.avsc"), `{"type":"record","name":"InvoiceVoided"}`)
	if _, err := p.Route(RouteInput{Task: "Revisa el redondeo de factura v1"}); err == nil || !strings.Contains(err.Error(), "InvoiceVoided.v1.avsc") {
		t.Fatal("expected watch drift error naming newly added schema, got:", err)
	}

	// 6. Operator runs sync --accept; long-lived Project hot-reloads profile without restart!
	if _, err := SyncProject(t.Context(), initRep.Profile, SyncOptions{Accept: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Route(RouteInput{Task: "Revisa el redondeo de factura v1"}); err != nil {
		t.Fatal("expected hot-reload to clear drift after sync --accept:", err)
	}

	// 7. Modify rule source -> rule flips stale -> guard against silent overwrite,
	// silent downgrade, and blind refresh without confirming meaning.
	put(t, filepath.Join(repoDir, "src", "invoice.go"), "package billing\n// updated rounding")
	doc, err := DoctorProject(t.Context(), initRep.Profile)
	if err != nil || doc.Healthy || len(doc.StaleRules) != 1 || doc.StaleRules[0] != "billing.v1.rounding" {
		t.Fatal("expected doctor to flag stale rule:", doc, err)
	}
	// Overwriting an existing rule without Replace must fail.
	if _, err := AddRule(initRep.Profile, AddRuleInput{
		Key: "billing.v1.rounding", Fact: "Different rule", Exception: "None", Source: "src/invoice.go", Test: "src/invoice_test.go", Repo: "billing",
	}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatal("expected AddRule to refuse silent overwrite:", err)
	}
	// Downgrading a reviewed rule to observed without AllowDowngrade must fail even with Replace.
	if _, err := AddRule(initRep.Profile, AddRuleInput{
		Key: "billing.v1.rounding", Fact: "Downgraded rule", Source: "src/invoice.go", Repo: "billing", Replace: true,
	}); err == nil || !strings.Contains(err.Error(), "downgrade") {
		t.Fatal("expected AddRule to refuse silent downgrade:", err)
	}
	// Blind refresh without --unchanged or --fact must fail.
	if _, err := RefreshRule(initRep.Profile, RefreshRuleInput{Key: "billing.v1.rounding"}); err == nil {
		t.Fatal("expected RefreshRule to refuse blind digest refresh")
	}
	// Explicit refresh with updated wording restores health and records old/new fact.
	for _, in := range []RefreshRuleInput{
		{Key: "billing.v1.rounding", NewFact: "Use half-up rounding in integer cents"},
		{Key: "billing.v1.rounding", NewFact: "New rule", MeaningUnchanged: true},
	} {
		if _, err := RefreshRule(initRep.Profile, in); err == nil {
			t.Fatal("accepted ambiguous confirmation")
		}
	}
	refreshed, err := RefreshRule(initRep.Profile, RefreshRuleInput{
		Key:     "billing.v1.rounding",
		NewFact: "Use banker rounding in integer cents",
	})
	if err != nil || !refreshed.Changed || refreshed.OldFact != "Use half-up rounding in integer cents" || refreshed.Fact != "Use banker rounding in integer cents" {
		t.Fatal("unexpected refresh result:", refreshed, err)
	}
	doc, err = DoctorProject(t.Context(), initRep.Profile)
	if err != nil || !doc.Healthy || doc.ReviewedRules != 1 {
		t.Fatal("expected healthy doctor after refresh:", doc, err)
	}
}
