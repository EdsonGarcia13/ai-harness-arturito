package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestObservationParsers(t *testing.T) {
	for _, tt := range []struct{ name, raw, want string }{
		{"compose.yaml", "services:\n  payments:\n    environment:\n      PASSWORD: SECRET", "payments"},
		{"OpenAPI.yaml", "paths:\n  /orders/{id}:\n    get:\n      description: SECRET", "/orders/{id}"},
		{"AsyncAPI.json", `{"channels":{"orders.paid":{"description":"SECRET"}}}`, "orders.paid"},
		{"User.AVSC", `{"name":"Account","doc":"SECRET","fields":[{"name":"accountId"}]}`, "Account.accountId"},
		{"pom.xml", `<project><dependencies><dependency><groupId>org.example</groupId><artifactId>events</artifactId><version>1.0</version></dependency></dependencies></project>`, "org.example:events@1.0"},
		{"build.gradle.kts", `implementation("example:events:1.0")`, "example:events:1.0"},
		{"package.json", `{"dependencies":{"events":"^1.0","other":"https://SECRET.example"},"scripts":{"run":"SECRET"}}`, "events@^1.0"},
		{"go.mod", "require example.org/events v1.0.0", "example.org/events@v1.0.0"},
		{"db/migration/V1.sql", "CREATE TABLE invoice_outbox (id int);", "invoice_outbox"},
		{"schema.prisma", "model Item {", "Item"},
		{"Orders.PROTO", "message OrderPlaced {", "OrderPlaced"},
		{"OrdersConsumer.java", `@KafkaListener(topics = "orders.placed")`, "orders.placed"},
	} {
		body := observedBody(artifactKind(tt.name), tt.name, []byte(tt.raw))
		if !strings.Contains(body, tt.want) || strings.Contains(body, "SECRET") {
			t.Errorf("%s: %q", tt.name, body)
		}
	}
}

func TestObservationIsolationAndDrift(t *testing.T) {
	t.Setenv("ARTURITO_MODEL_DIR", "")
	rep, err := InitProject(t.TempDir(), "one", true)
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	write := func(file, body string) {
		file = filepath.Join(repo, file)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("Schemas/Invoice.AVSC", `{"name":"InvoiceCreated"}`)
	write("nested/.git", "gitdir: elsewhere")
	for _, name := range []string{".secrets", "nested", "node_modules", "vendor", "build"} {
		write(name+"/package.json", `{"dependencies":{"SECRET":"1.0"}}`)
	}
	write("package.json", `{"dependencies":{"kafkajs":"2.2.4"}}`)
	write("README.md", "# SECRET")
	external := filepath.Join(t.TempDir(), "package.json")
	if err := os.WriteFile(external, []byte(`{"dependencies":{"SECRET":"2.0"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, "other"), 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(external, filepath.Join(repo, "other", "package.json"))
	ctx := t.Context()
	added, err := AddRepo(ctx, rep.Profile, AddRepoInput{Path: repo, Name: "billing"})
	if err != nil || added.IndexWarning == "" {
		t.Fatalf("missing runtime warning %+v %v", added, err)
	}
	if _, err := AddRepo(ctx, rep.Profile, AddRepoInput{Path: repo, Name: "alias"}); err == nil {
		t.Fatal("duplicate path")
	}
	p, err := OpenProject(rep.Profile)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	parts, err := p.observations(ctx)
	if err != nil || len(parts) != 2 {
		t.Fatalf("unexpected evidence %v %v", parts, err)
	}
	for _, s := range parts {
		if strings.Contains(s.body, "SECRET") {
			t.Fatal("scope leak")
		}
	}
	find := func(q string) Passage {
		result, _, err := p.Ask(ctx, ProjectQuery{Query: q, Keywords: true})
		if err != nil || len(result.Matches) != 1 {
			t.Fatalf("%v %v", result, err)
		}
		return result.Matches[0]
	}
	hit := find("InvoiceCreated")
	if hit.Source != "repo://billing/Schemas/Invoice.AVSC" {
		t.Fatal(hit)
	}
	if r, _, err := p.Ask(ctx, ProjectQuery{Query: hit.Heading, Exact: true}); err != nil || len(r.Matches) != 0 {
		t.Fatal("observations became exact evidence")
	}
	if r, err := p.Read(SectionInput{Ref: hit.Ref}); err != nil || !strings.Contains(r.Text, "unreviewed") {
		t.Fatal(r, err)
	}
	dep := find("kafkajs")
	write("package.json", `{"dependencies":{"kafkajs":"2.2.5"}}`)
	if _, err := p.Read(SectionInput{Ref: dep.Ref}); err == nil {
		t.Fatal("stale dependency ref")
	}
	if find("InvoiceCreated").Ref != hit.Ref {
		t.Fatal("unrelated ref changed")
	}
	write("Schemas/Invoice.AVSC", `{"name":"InvoiceDeleted"}`)
	if _, _, err := p.Ask(ctx, ProjectQuery{Query: "InvoiceDeleted", Keywords: true}); err == nil {
		t.Fatal("drift accepted")
	}
	if _, err := SyncProject(ctx, rep.Profile, SyncOptions{Accept: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Read(SectionInput{Ref: hit.Ref}); err == nil {
		t.Fatal("old revision accepted")
	}
	find("InvoiceDeleted")
	if entries, err := os.ReadDir(rep.Approved); err != nil || len(entries) != 0 {
		t.Fatal("unapproved promotion")
	}
	if files, err := os.ReadDir(rep.Vault); err != nil || len(files) != 1 {
		t.Fatal("vault was modified")
	}
}

func TestGemmaSharedIncrementalIndex(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("requires Gemma")
	}
	ctx := t.Context()
	rep, err := InitProject(t.TempDir(), "service", true)
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	write := func(file, body string) {
		if err := os.WriteFile(filepath.Join(repo, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"dependencies":{"kafkajs":"2.2.4"}}`)
	write("events.proto", "message PaymentCreated {}")
	added, err := AddRepo(ctx, rep.Profile, AddRepoInput{Path: repo, Name: "orders"})
	if err != nil || added.Index == nil || added.Index.Windows != 3 || added.Index.Computed != 3 {
		t.Fatalf("onboarding %+v %v", added, err)
	}
	other, err := OpenProject(rep.Profile)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	check := func(windows, computed int) {
		t.Helper()
		stats, err := other.Index(ctx)
		if err != nil || stats.Windows != windows || stats.Computed != computed {
			t.Fatalf("got %+v %v", stats, err)
		}
	}
	check(3, 0)
	write("package.json", `{"dependencies":{"kafkajs":"2.2.5"}}`)
	check(3, 1)
	write("events.proto", "message PaymentReversed {}")
	sync, err := SyncProject(ctx, rep.Profile, SyncOptions{Accept: true})
	if err != nil || sync.Index == nil || sync.Index.Computed != 1 {
		t.Fatal(sync, err)
	}
	if err := os.Remove(filepath.Join(repo, "package.json")); err != nil {
		t.Fatal(err)
	}
	check(2, 0)
	removed, err := RemoveRepo(rep.Profile, "orders")
	if err != nil || removed.Index == nil || removed.Index.Windows != 1 || removed.Index.Computed != 0 {
		t.Fatal(removed, err)
	}
}
