package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestLiveVault(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	exe := filepath.Join(t.TempDir(), "harness.exe")
	if b, err := exec.CommandContext(ctx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	vault := t.TempDir()
	path := filepath.Join(vault, "Pagos y envíos.md")
	save := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("# Reintentos\nReutiliza la clave.\n## Otra sección\nNunca se devuelve aquí.")
	client := mcp.NewClient(&mcp.Implementation{Name: "notes-check", Version: "1"}, nil)
	sess, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, exe, "mcp", "--vault", vault)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	check := func(cmd, arg, tool string, input any) []byte {
		t.Helper()
		b, err := exec.CommandContext(ctx, exe, cmd, arg, "--vault", vault).Output()
		if err != nil {
			t.Fatal(err)
		}
		result, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: input})
		if err != nil || result.IsError {
			t.Fatal(tool, err, result)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var x, y any
		if json.Unmarshal(b, &x) != nil || json.Unmarshal(raw, &y) != nil || !reflect.DeepEqual(x, y) {
			t.Fatalf("mismatch %s vs %s", b, raw)
		}
		return b
	}
	find := func() review.Hits {
		t.Helper()
		b := check("find", "reintentos", "find_notes", review.SearchInput{Query: "reintentos"})
		var hits review.Hits
		if err := json.Unmarshal(b, &hits); err != nil {
			t.Fatal(err)
		}
		return hits
	}
	hits := find()
	if len(hits.Matches) != 1 {
		t.Fatal(hits)
	}
	ref := hits.Matches[0].Ref
	if review.ModelConfigured() {
		check("semantic", "Reintentos", "semantic_notes", review.SearchInput{Query: "Reintentos"})
	}
	raw := check("read", ref, "read_section", review.SectionInput{Ref: ref})
	var s review.Section
	if json.Unmarshal(raw, &s) != nil || s.Text != "Reutiliza la clave." {
		t.Fatal(string(raw))
	}
	stale := func(ref string) {
		t.Helper()
		r, e := sess.CallTool(ctx, &mcp.CallToolParams{Name: "read_section", Arguments: review.SectionInput{Ref: ref}})
		if e != nil || !r.IsError {
			t.Fatal("stale reference accepted", e)
		}
	}
	save("# Reintentos\nNota modificada.")
	stale(ref)
	hits = find()
	if len(hits.Matches) != 1 || hits.Matches[0].Preview != "Nota modificada." {
		t.Fatal(hits)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	stale(hits.Matches[0].Ref)
	if len(find().Matches) != 0 {
		t.Fatal("deleted note still visible")
	}
}
