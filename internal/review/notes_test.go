package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"
)

func TestNotesBoundaries(t *testing.T) {
	fsys := fstest.MapFS{}
	for _, name := range []string{"private.txt", ".obsidian/secrets.md", ".ignore.md", "Attachments/a.md", "Adjuntos/b.md"} {
		fsys[name] = &fstest.MapFile{Data: []byte("secret")}
	}
	text := "# Operación\n## Reintentos\n" + strings.Repeat("á", 2040) + "\n~~~\n# example\n~~~\n[[../secret.md]]\n## Otros\nno compartir"
	fsys["pruebas/pagos.md"] = &fstest.MapFile{Data: []byte(text)}
	n := Notes{Files: fsys}
	r, err := n.Find(SearchInput{"reintentos"})
	if err != nil || len(r.Matches) != 1 {
		t.Fatal(r, err)
	}
	hit := r.Matches[0]
	if hit.Source != "pruebas/pagos.md" || !hit.Truncated || !utf8.ValidString(hit.Preview) || utf8.RuneCountInString(hit.Preview) != previewSize {
		t.Fatal(hit)
	}
	first, err := n.Read(SectionInput{Ref: hit.Ref})
	if err != nil || first.Next != pageSize {
		t.Fatal(first.Next, err)
	}
	second, err := n.Read(SectionInput{Ref: hit.Ref, Offset: first.Next})
	if err != nil || second.Next != 0 || !strings.Contains(second.Text, "# example") || strings.Contains(second.Text, "no compartir") {
		t.Fatal(second, err)
	}
	for _, input := range []SectionInput{{Ref: "../secret.md"}, {Ref: hit.Ref, Offset: -1}, {Ref: hit.Ref, Offset: 999999}} {
		if _, err := n.Read(input); err == nil {
			t.Fatal("invalid reference or offset accepted")
		}
	}
	r, err = n.Find(SearchInput{"secret"})
	if err != nil || len(r.Matches) != 1 || r.Matches[0].Source != "pruebas/pagos.md" {
		t.Fatal("hidden data or attachment included", r, err)
	}
	for _, key := range []string{"a", "b", "c", "d", "e", "f"} {
		fsys[key+".md"] = &fstest.MapFile{Data: []byte("demo")}
	}
	r, err = n.Find(SearchInput{"demo"})
	if err != nil || len(r.Matches) != 5 || !r.More || r.Matches[0].Source != "a.md" {
		t.Fatal(r, err)
	}
	fsys["large.md"] = &fstest.MapFile{Data: []byte(strings.Repeat("a", maxNote+1))}
	if _, err := n.Find(SearchInput{"demo"}); err == nil {
		t.Fatal("accepted oversized note")
	}
}

func TestLinkOutsideVault(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "external.md")
	if err := os.WriteFile(target, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "link.md")); err != nil {
		t.Skip(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	r, err := (Notes{Files: root.FS()}).Find(SearchInput{"outside"})
	if err != nil || len(r.Matches) > 0 {
		t.Fatal("unexpected symlink match", r, err)
	}
}

func TestLongNoteComparison(t *testing.T) {
	text := "# Pagos\n" + strings.Repeat("Texto sintético. ", 400) + "\n## Reintentos\nUsar la misma clave."
	source := "Pagos.md"
	n := Notes{Files: fstest.MapFS{source: &fstest.MapFile{Data: []byte(text)}}}
	c := &Catalog{documents: map[string]Evidence{source: {Source: source, Text: text}}}
	q := SearchInput{"reintentos"}
	full, err := c.Search(q)
	if err != nil || len(full.Matches) != 1 {
		t.Fatal(err)
	}
	hits, err := n.Find(q)
	if err != nil || len(hits.Matches) != 1 {
		t.Fatal(err)
	}
	h := hits.Matches[0]
	a, _ := json.Marshal(full)
	b, _ := json.Marshal(hits)
	if h.Source != full.Matches[0].Source || h.Preview != "Usar la misma clave." || len(b) >= len(a) {
		t.Fatal(h)
	}
	t.Logf("long fixture: full %d bytes, preview %d bytes", len(a), len(b))
}
