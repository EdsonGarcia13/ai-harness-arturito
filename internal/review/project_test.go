package review

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func put(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func openFixture(t *testing.T, dir, name, config string) *Project {
	t.Helper()
	file := filepath.Join(dir, name+".profile.json")
	put(t, file, config)
	p, err := OpenProject(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p
}

func TestProfileScope(t *testing.T) {
	root := t.TempDir()
	for _, v := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(root, v), 0700); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(root, v, "note.md"), "# Pilot\n"+strings.Repeat("ñ", 605))
	}
	a := openFixture(t, root, "one", `{"vault":"a","model":"gemma2","cache":true}`)
	b := openFixture(t, root, "two", `{"vault":"b","model":"gemma2","cache":true}`)
	c := openFixture(t, root, "off", `{"vault":"a","model":"gemma2"}`)
	if a.cache == b.cache || c.cache != "" {
		t.Fatal("cache scope")
	}
	hits, err := a.notes.Find(SearchInput{"Pilot"})
	if err != nil || len(hits.Matches) != 1 {
		t.Fatal(err, hits)
	}
	ref := hits.Matches[0].Ref
	s, err := a.Read(SectionInput{Ref: ref})
	if err != nil || s.Next != 600 || s.Text != strings.Repeat("ñ", 600) {
		t.Fatal(s, err)
	}
	for _, other := range []*Project{b, c} {
		if _, err := other.Read(SectionInput{Ref: ref}); err == nil {
			t.Fatal("cross-profile reference")
		}
	}
	for _, bad := range []string{`{}`, `{"vault":"a","model":"xx"}`, `{"vault":"a","model":"gemma2","other":true}`, `{"vault":".","model":"gemma2"}`, `{"vault":"a","model":"gemma2"}{}`} {
		path := filepath.Join(root, "bad.json")
		put(t, path, bad)
		if p, err := OpenProject(path); err == nil {
			p.Close()
			t.Fatal("accepted", bad)
		}
	}
}

func TestOptionalProjectIndex(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("optional local model required")
	}
	dir := t.TempDir()
	vault := filepath.Join(dir, "notes")
	if err := os.Mkdir(vault, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(vault, "migration.md")
	text := "# Notes\n" + strings.Repeat("La proyección avanza por etapas. ", 100) + "TAIL_MARKER_781 se debe verificar.\n# Other\n"
	put(t, path, text+"Primera versión")
	p := openFixture(t, dir, "pilot", `{"vault":"notes","model":"gemma2","cache":true}`)
	ask := func() (EvidencePage, Stats) {
		t.Helper()
		page, s, err := p.Ask(t.Context(), ProjectQuery{Query: "TAIL_MARKER_781"})
		if err != nil {
			t.Fatal(err)
		}
		return page, s
	}
	cold, s := ask()
	if s.Computed < 2 || len(cold.Matches) < 1 || !strings.Contains(cold.Matches[0].Preview, "TAIL_MARKER_781") || cold.Matches[0].Offset == 0 {
		t.Fatal(cold, s)
	}
	hit := cold.Matches[0]
	section, err := p.Read(SectionInput{Ref: hit.Ref, Offset: hit.Offset})
	if err != nil || !strings.HasPrefix(section.Text, hit.Preview) {
		t.Fatal(section, err)
	}
	warm, s := ask()
	if s.Computed != 0 || !reflect.DeepEqual(warm, cold) {
		t.Fatal(warm, s)
	}
	raw, _ := json.Marshal(warm)
	if len(raw) > 1600 {
		t.Fatal("budget exceeded")
	}
	b, err := os.ReadFile(p.cache)
	if err != nil || bytes.Contains(b, []byte("TAIL_MARKER_781")) {
		t.Fatal("cache contents", err)
	}
	put(t, path, text+"Segunda versión")
	if _, err := p.Read(SectionInput{Ref: hit.Ref}); err == nil {
		t.Fatal("stale")
	}
	if s, err := p.Index(t.Context()); err != nil || s.Computed != 1 {
		t.Fatal(s, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if page, s := ask(); len(page.Matches) != 0 || s.Windows != 0 {
		t.Fatal(page, s)
	}
	count, err := exec.Command(os.Getenv("ARTURITO_PYTHON"), "-I", "-B", "-c", "import sqlite3,sys;print(sqlite3.connect(sys.argv[1]).execute('select count(*) from vectors').fetchone()[0])", p.cache).Output()
	if err != nil || strings.TrimSpace(string(count)) != "0" {
		t.Fatal("orphan vectors", err)
	}
}

func TestOptionalGemmaNoDiskCache(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("optional local encoder required")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("ARTURITO_MODEL_DIR"), "gemma2", "tokenizer.json")); os.IsNotExist(err) {
		t.Skip("optional Gemma model required")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "vault"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "vault", "decisions.md"), "# Data migration\n"+strings.Repeat("Revisión del piloto de migración. ", 220)+"FROZEN_ORDER_9173 requiere verificación manual.")
	p := openFixture(t, dir, "test", `{"vault":"vault","model":"gemma2","cache":false}`)
	result, stats, err := p.Ask(t.Context(), ProjectQuery{Query: "FROZEN_ORDER_9173"})
	if err != nil || stats.Windows < 2 || len(result.Matches) != 1 || !strings.Contains(result.Matches[0].Preview, "FROZEN_ORDER_9173") {
		t.Fatal(result, stats, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".arturito-cache")); !os.IsNotExist(err) {
		t.Fatal("cache unexpectedly created")
	}
}

func TestOptionalGemmaProject(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("optional local encoder required")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("ARTURITO_MODEL_DIR"), "gemma2", "tokenizer.json")); os.IsNotExist(err) {
		t.Skip("optional EmbeddingGemma 2 model required")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "docs", "checkout.md"), "# Propiedad de datos\nEl monolito es el único escritor de pedidos.\n# Calendario\nEl lunes hay reunión.")
	p := openFixture(t, dir, "pilot", `{"vault":"docs","model":"gemma2","cache":true}`)
	query := ProjectQuery{Query: "Who writes orders?"}
	first, s, err := p.Ask(t.Context(), query)
	if err != nil || s.Computed != 2 || len(first.Matches) == 0 || first.Matches[0].Heading != "Propiedad de datos" {
		t.Fatal(first, s, err)
	}
	next, s, err := p.Ask(t.Context(), query)
	if err != nil || s.Computed != 0 || !reflect.DeepEqual(first, next) {
		t.Fatal(next, s, err)
	}
}
