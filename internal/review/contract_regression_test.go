package review

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openTestProject(t *testing.T, path string) *Project {
	t.Helper()
	p, err := OpenProject(path)
	requireOK(t, err)
	t.Cleanup(func() { p.Close() })
	return p
}

func versionedOrders(t *testing.T) (InitReport, string) {
	t.Helper()
	a, err := InitProject(t.TempDir(), "pilot")
	requireOK(t, err)
	d := t.TempDir()
	put(t, filepath.Join(d, "rule.go"), "default")
	put(t, filepath.Join(d, "rule_test.go"), "test")
	_, err = AddRepo(t.Context(), a.Profile, AddRepoInput{Path: d, Name: "orders"})
	requireOK(t, err)
	for _, key := range []string{"orders.v1.retry", "orders.v2.retry", "orders.shared"} {
		_, err = AddRule(a.Profile, AddRuleInput{Repo: "orders", Source: "rule.go", Test: "rule_test.go", Key: key, Fact: "policy for " + key})
		requireOK(t, err)
	}
	put(t, a.Topology, `{"services":{
	"orders":{"repo":"orders","owner":"A","rules":["orders.v1.retry","orders.v2.retry","orders.shared"],
	"migration_state":"dual_write","produces":[
		{"topic":"events","event":"OrderPlaced.v1","partition_key":"id","outbox":true},
		{"topic":"events","event":"OrderPlaced.v2","partition_key":"id"}]},
	"payments":{"owner":"B","consumes":[{"topic":"events","event":"OrderPlaced.v2","idempotency_key":"id","dlq":"dead"}]}
	}}`)
	return a, d
}

func TestExactImpactAndRouteAgree(t *testing.T) {
	a, _ := versionedOrders(t)
	p := openTestProject(t, a.Profile)
	for _, v := range []string{"v1", "v2"} {
		target := "OrderPlaced." + v
		r, err := p.Route(RouteInput{Task: "Change " + target})
		requireOK(t, err)
		i, err := p.Impact(ImpactInput{Target: target})
		requireOK(t, err)
		want := []string{"orders.shared", "orders." + v + ".retry"}
		if len(i.Rules) != 2 || len(r.Facts) != 2 {
			t.Fatalf("unexpected coverage: %v %v", i.Rules, r.Facts)
		}
		for j, key := range want {
			if i.Rules[j].Key != key || r.Facts[j].Key != key {
				t.Errorf("wanted %s, got %v %v", key, i.Rules, r.Facts)
			}
		}
	}
}

func TestDualWriteWarningsAcrossTargets(t *testing.T) {
	a, _ := versionedOrders(t)
	p := openTestProject(t, a.Profile)
	for _, target := range []string{"orders", "events", "OrderPlaced.v2", "OrderPlaced.v1"} {
		i, err := p.Impact(ImpactInput{Target: target})
		requireOK(t, err)
		warnings := strings.Join(i.Warnings, " ")
		if strings.Contains(warnings, "OrderPlaced.v1 has outbox=false") || strings.Contains(warnings, "OrderPlaced.v2 has outbox=false") != (target != "OrderPlaced.v1") {
			t.Errorf("%s warnings: %v", target, i.Warnings)
		}
	}
}

func TestUnregisterPreservesKafkaTopology(t *testing.T) {
	a, dir := versionedOrders(t)
	_, err := RemoveRepo(t.Context(), a.Profile, "orders")
	requireOK(t, err)
	for _, repo := range []string{"", "orders"} {
		if repo != "" {
			_, err = AddRepo(t.Context(), a.Profile, AddRepoInput{Path: dir, Name: repo})
			requireOK(t, err)
		}
		p := openTestProject(t, a.Profile)
		i, err := p.Impact(ImpactInput{Target: "payments"})
		requireOK(t, err)
		if len(i.Consumes) != 1 || len(i.Consumes[0].Producers) != 1 {
			t.Fatalf("lost producer: %+v", i)
		}
		prod := i.Consumes[0].Producers[0]
		if prod.Service != "orders" || prod.Owner != "A" || prod.Repo != repo {
			t.Errorf("wrong binding %+v", prod)
		}
	}
}

func TestGeneratedWatchTracksMixedCaseFilenames(t *testing.T) {
	a, err := InitProject(t.TempDir(), "pilot")
	requireOK(t, err)
	d := t.TempDir()
	requireOK(t, os.Mkdir(filepath.Join(d, "db"), 0700))
	files := []string{"existing.proto", "OpenAPI.yaml", "AsyncAPI.yml", "Swagger.json", "Event.AVSC", "db/001.SQL", "db.ChangeLog.xml"}
	for _, name := range files {
		put(t, filepath.Join(d, name), "original")
	}
	rep, err := AddRepo(t.Context(), a.Profile, AddRepoInput{Path: d, Name: "orders"})
	requireOK(t, err)
	p := openTestProject(t, a.Profile)
	for _, name := range files {
		if !slices.Contains(rep.WatchedSample, name) {
			t.Errorf("missing from manifest: %s", name)
		}
		f := filepath.Join(d, name)
		put(t, f, "changed")
		if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("missed %s: %v", name, err)
		}
		put(t, f, "original")
	}
}

func TestLegacyWatchReportsMissedSchemaWithoutAcceptingIt(t *testing.T) {
	a, err := InitProject(t.TempDir(), "pilot")
	requireOK(t, err)
	dir := t.TempDir()
	put(t, filepath.Join(dir, "existing.proto"), "schema")
	put(t, filepath.Join(dir, "OpenAPI.yaml"), "contract")
	// Simulate the manifest produced by the previous repo-add command.
	w := SourceWatch{Name: "orders-contracts", Repo: "orders", Patterns: []string{"**/*.proto", "**/*openapi*"}, Exclude: defaultWatchExcludes(), resolvedRoot: dir}
	old := scanWatch(w)
	if old.FileCount != 1 {
		t.Fatalf("invalid baseline: %+v", old)
	}
	w.ManifestSHA256, w.Files = old.Actual, old.scannedFile
	cfg, _, err := parseProfileFile(a.Profile)
	requireOK(t, err)
	cfg.Repos = []RepoConfig{{Name: "orders", Path: dir}}
	cfg.Watches = []SourceWatch{w}
	requireOK(t, writeJSONFile(a.Profile, cfg))
	p := openTestProject(t, a.Profile)
	if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), "OpenAPI.yaml") {
		t.Fatalf("legacy watch missed drift: %v", err)
	}
	report, err := SyncProject(t.Context(), a.Profile, SyncOptions{})
	requireOK(t, err)
	if len(report.Watches) != 1 || !slices.Equal(report.Watches[0].Added, []string{"OpenAPI.yaml"}) {
		t.Fatalf("unexpected diff: %v", report.Watches)
	}
	if p.CheckSources() == nil {
		t.Fatal("read-only sync accepted a schema")
	}
	_, err = SyncProject(t.Context(), a.Profile, SyncOptions{Accept: true})
	requireOK(t, err)
	requireOK(t, p.CheckSources())
	put(t, filepath.Join(dir, "OpenAPI.yaml"), "updated")
	if p.CheckSources() == nil {
		t.Fatal("accepted file was not monitored")
	}
}

func TestEditorialRequestsNeverHideStaleEvidence(t *testing.T) {
	a, d := versionedOrders(t)
	p := openTestProject(t, a.Profile)
	mixed := []string{"Fix typo and set orders.v2.retry to 10", "Corrige la ortografía y fija orders.v2.retry en 10", "Set orders.v2.retry to 10, fix spelling"}
	for _, task := range mixed {
		r, err := p.Route(RouteInput{Task: task})
		requireOK(t, err)
		if r.Mode != "preload" || len(r.Facts) != 1 {
			t.Errorf("%s: %+v", task, r)
		}
	}
	put(t, filepath.Join(d, "rule.go"), "changed")
	for _, task := range append(mixed, "Fix typo in orders.v2.retry") {
		r, err := p.Route(RouteInput{Task: task})
		requireOK(t, err)
		if r.Mode != "verify" || len(r.Facts) != 1 || r.Facts[0].State != "stale" {
			t.Errorf("%s: %+v", task, r)
		}
	}
}

func TestVaultChangeRequiresReopen(t *testing.T) {
	a, _ := versionedOrders(t)
	p := openTestProject(t, a.Profile)
	put(t, filepath.Join(a.Vault, "contract.md"), "# orders\nold notes\n")
	before, err := p.Impact(ImpactInput{Target: "orders"})
	requireOK(t, err)
	if len(before.Contracts) != 1 {
		t.Fatal(before.Contracts)
	}
	cfg, _, err := parseProfileFile(a.Profile)
	requireOK(t, err)
	cfg.Vault = "new-vault"
	fresh := filepath.Join(filepath.Dir(a.Profile), cfg.Vault)
	requireOK(t, os.Mkdir(fresh, 0700))
	put(t, filepath.Join(fresh, "contract.md"), "# orders\nnew notes\n")
	info, err := os.Stat(a.Profile)
	requireOK(t, err)
	requireOK(t, writeJSONFile(a.Profile, cfg))
	ts := info.ModTime() // A sync tool may preserve timestamps.
	requireOK(t, os.Chtimes(a.Profile, ts, ts))
	if _, err := p.Impact(ImpactInput{Target: "orders"}); err == nil || !strings.Contains(err.Error(), "restart MCP") {
		t.Fatal("old project still usable", err)
	}
	if _, err := p.Read(SectionInput{Ref: before.Contracts[0].Ref}); err == nil {
		t.Fatal("old ref still readable")
	}
	next := openTestProject(t, a.Profile)
	after, err := next.Impact(ImpactInput{Target: "orders"})
	requireOK(t, err)
	if len(after.Contracts) != 1 || !strings.Contains(after.Contracts[0].Preview, "new notes") {
		t.Fatal(after.Contracts)
	}
}

func TestAddRepoRejectsInvalidCandidateBeforeWriting(t *testing.T) {
	for _, tc := range []string{"repos", "watches", "size", "negative age"} {
		t.Run(tc, func(t *testing.T) {
			a, err := InitProject(t.TempDir(), "pilot")
			requireOK(t, err)
			cfg, _, err := parseProfileFile(a.Profile)
			requireOK(t, err)
			in := AddRepoInput{Name: "extra", Path: t.TempDir()}
			put(t, filepath.Join(in.Path, "file.proto"), "schema")
			switch tc {
			case "repos":
				for i := 0; i < maxRepos; i++ {
					cfg.Repos = append(cfg.Repos, RepoConfig{Name: fmt.Sprintf("repo%d", i), Path: t.TempDir()})
				}
			case "watches":
				for i := 0; i < maxWatches; i++ {
					cfg.Watches = append(cfg.Watches, SourceWatch{Name: fmt.Sprintf("watch%d", i), Dir: ".", Patterns: []string{"*.sql"}})
				}
			case "size":
				cfg.Aliases = map[string]string{"large": strings.Repeat("x", maxProfileBytes-400)}
			case "negative age":
				in.MaxAgeHours = -1
			}
			requireOK(t, writeJSONFile(a.Profile, cfg))
			openTestProject(t, a.Profile)
			prev, err := os.ReadFile(a.Profile)
			requireOK(t, err)
			top, err := os.ReadFile(a.Topology)
			requireOK(t, err)
			if _, err = AddRepo(t.Context(), a.Profile, in); err == nil {
				t.Fatal("invalid add succeeded")
			}
			for path, want := range map[string][]byte{a.Profile: prev, a.Topology: top} {
				got, err := os.ReadFile(path)
				requireOK(t, err)
				if !bytes.Equal(got, want) {
					t.Errorf("modified %s on failure", path)
				}
			}
			if _, err := os.Stat(syncStatePath(a.Profile)); !os.IsNotExist(err) {
				t.Error("unexpected sync state")
			}
			openTestProject(t, a.Profile)
		})
	}
}
