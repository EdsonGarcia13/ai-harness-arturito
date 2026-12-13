package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestProjectMCP(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	exe := filepath.Join(dir, "harness.exe")
	if b, err := exec.CommandContext(ctx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	profile := filepath.Join(dir, "pilot.profile.json")
	if err := os.Mkdir(filepath.Join(dir, "notes"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "memory", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "approved"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profile, []byte(`{"vault":"notes","model":"gemma2","cache":true,"memory":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes", "event.md"), []byte("# OrderConfirmed.v1\nOnly after commit."), 0600); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "project-check", Version: "1"}, nil)
	sess, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, exe, "mcp", "--profile", profile)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	list, err := sess.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 3 {
		t.Fatal(list, err)
	}
	check := func(tool, cmd, arg string, input any) []byte {
		t.Helper()
		result, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: input})
		if err != nil || result.IsError {
			t.Fatal(result, err)
		}
		args := []string{cmd, "--profile", profile}
		if q, ok := input.(review.ProjectQuery); ok && q.Exact {
			args = append(args, "--exact")
		}
		data, err := exec.CommandContext(ctx, exe, append(args, "--", arg)...).CombinedOutput()
		if err != nil {
			t.Fatal(string(data), err)
		}
		var cli any
		if err := json.Unmarshal(data, &cli); err != nil || !reflect.DeepEqual(cli, result.StructuredContent) {
			t.Fatal(string(data), result.StructuredContent, err)
		}
		return data
	}
	check("recall_reviewed", "recall", "orders.v1.retry", review.RecallInput{Keys: "orders.v1.retry"})
	var page review.EvidencePage
	b := check("ask_project", "ask", "OrderConfirmed.v1", review.ProjectQuery{Query: "OrderConfirmed.v1", Exact: true})
	if err := json.Unmarshal(b, &page); err != nil || len(page.Matches) != 1 {
		t.Fatal(err, page)
	}
	ref := page.Matches[0].Ref
	check("read_section", "read", ref, review.SectionInput{Ref: ref})
	b = check("ask_project", "ask", "OrderConfirmed.v2", review.ProjectQuery{Query: "OrderConfirmed.v2", Exact: true})
	if err := json.Unmarshal(b, &page); err != nil || len(page.Matches) != 0 || page.More {
		t.Fatal("unexpected version fallback", string(b), err)
	}
	if review.ModelConfigured() {
		check("ask_project", "ask", "After commit", review.ProjectQuery{Query: "After commit"})
	}
	if err := exec.CommandContext(ctx, exe, "read", ref, "--profile", profile, "--vault", dir).Run(); err == nil {
		t.Fatal("accepted ambiguous source")
	}
}
