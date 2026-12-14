package review

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExactProjectLookupAndStaleEvidence(t *testing.T) {
	t.Setenv("ARTURITO_PYTHON", "")
	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	if err := os.Mkdir(vault, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(vault, "events.md"), "# OrderCreated.v1\nRequire eventId.\n# OrderCreated.v2\nRequire customerId.")
	src := filepath.Join(dir, "schema.json")
	put(t, src, "schema1")
	cfg := fmt.Sprintf(`{"vault":"vault","cache":true,"checks":[{"name":"contract","file":"schema.json","sha256":"%x"}]}`, sha256.Sum256([]byte("schema1")))
	p := openFixture(t, dir, "orders", cfg)
	q := ProjectQuery{Query: " ordercreated.v1 "}
	page, s, err := p.Ask(t.Context(), q)
	if err != nil || !s.Exact || s.Computed != 0 || len(page.Matches) != 1 || page.More || page.Matches[0].Preview != "Require eventId." {
		t.Fatal(page, s, err)
	}
	if _, err := os.Stat(p.cache); !os.IsNotExist(err) {
		t.Fatal("unexpected encoder cache")
	}
	ref := SectionInput{Ref: page.Matches[0].Ref}
	q.Exact = true
	if miss, s, err := p.Ask(t.Context(), ProjectQuery{Query: "OrderCreated.v3", Exact: true}); err != nil || len(miss.Matches) != 0 || miss.More || s != (Stats{}) {
		t.Fatal("unexpected substitution", miss, s, err)
	}
	put(t, filepath.Join(dir, "other.md"), "unrelated")
	if _, err := p.Read(ref); err != nil {
		t.Fatal(err)
	}
	put(t, src, "schema2")
	if got, _, err := p.Ask(t.Context(), ProjectQuery{Query: "eventId", Keywords: true}); err == nil || len(got.Matches) > 0 {
		t.Fatal("stale keyword result")
	}
	if _, err := p.Read(ref); err == nil || !strings.Contains(err.Error(), "contract") {
		t.Fatal(err)
	}
	if page, _, err := p.Ask(t.Context(), q); err == nil || len(page.Matches) != 0 {
		t.Fatal("returned stale evidence")
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Ask(t.Context(), q); err == nil {
		t.Fatal("missing source accepted")
	}
	put(t, src, "schema1")
	put(t, filepath.Join(vault, "ambiguous.md"), "# OrderCreated.v1\nDifferent policy.")
	if _, _, err := p.Ask(t.Context(), q); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal(err)
	}
}

func TestKeywordProfile(t *testing.T) {
	t.Setenv("ARTURITO_PYTHON", "")
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "notes"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "notes", "orders.md"), "# Other\nRetry.\n# Retry limits\nRetry four times unless replaying.\n# Retry fallback\nNotify the owner.\n# Delivery\nRetry safely.")
	p := openFixture(t, dir, "offline", `{"vault":"notes","model":"none","cache":true}`)
	out, stats, err := p.Ask(t.Context(), ProjectQuery{Query: "retry"})
	if err != nil || !stats.Keywords || stats.Computed != 0 || len(out.Matches) != 3 || !out.More || out.Matches[0].Heading != "Retry limits" {
		t.Fatal(out, stats, err)
	}
	if _, err := p.Read(SectionInput{Ref: out.Matches[0].Ref}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".arturito-cache")); !os.IsNotExist(err) {
		t.Fatal("unexpected cache")
	}
	if _, err := p.Index(t.Context()); err == nil {
		t.Fatal("keyword profile indexed")
	}
	if out, _, err := p.Ask(t.Context(), ProjectQuery{Query: "retry", Exact: true}); err != nil || len(out.Matches) != 0 {
		t.Fatal("exact fell back")
	}
	if _, _, err := p.Ask(t.Context(), ProjectQuery{Query: "retry", Exact: true, Keywords: true}); err == nil {
		t.Fatal("ambiguous mode")
	}
}
func TestRejectObsoleteProfilesAndInvalidDigests(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "vault"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []string{`{"vault":"vault","model":"e5"}`, `{"vault":"vault","model":"minilm"}`, `{"vault":"vault","checks":[{"name":"schema","file":"file","sha256":"bad"}]}`} {
		path := filepath.Join(dir, "wrong.json")
		put(t, path, cfg)
		if p, err := OpenProject(path); err == nil {
			p.Close()
			t.Fatal("invalid profile accepted")
		}
	}
}

func TestWatchSkipsNestedGitAndPolynomialGlobDP(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{
		filepath.Join(root, "schemas"),
		filepath.Join(root, "nested", ".git"),
		filepath.Join(root, "nested", "schemas"),
	} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(root, "schemas", "order.avsc"), `{"name":"OrderPlaced"}`)
	// Nested Git repository inside watched root must not be folded into parent watch.
	put(t, filepath.Join(root, "nested", "schemas", "child.avsc"), `{"name":"ChildEvent"}`)

	diff := scanWatch(SourceWatch{
		Name:         "contracts",
		Patterns:     []string{"**/*.avsc"},
		resolvedRoot: root,
	})
	if diff.Error != "" || diff.FileCount != 1 {
		t.Fatalf("expected only parent schema watched (skipping nested .git), got %+v", diff)
	}
	if _, ok := diff.scannedFile["schemas/order.avsc"]; !ok {
		t.Fatalf("missing parent schema in scanned files: %+v", diff.scannedFile)
	}

	// Multi-** glob on deep non-matching path must finish instantaneously (O(|p|*|t|), no exponential backtracking).
	deepPath := strings.Repeat("a/", 30) + "miss.txt"
	deepGlob := "**/a/**/a/**/a/**/a/**/a/**/a/**/a/**/target.avsc"
	if matchGlob(deepGlob, deepPath) {
		t.Fatal("unexpected glob match on miss.txt")
	}
	if !matchGlob("**/schemas/**/*.avsc", "services/orders/schemas/v1/order.avsc") {
		t.Fatal("expected nested ** glob match")
	}
	if !matchGlob("schemas/*.avsc", "schemas/order.avsc") || matchGlob("schemas/*.avsc", "schemas/v1/order.avsc") {
		t.Fatal("single * must not cross path separator")
	}
}
