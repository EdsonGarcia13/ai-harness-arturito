package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Exercise an actual binary through both interfaces, including MCP initialization.
func TestCLIAndMCP(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	exe := filepath.Join(t.TempDir(), "harness.exe")
	if log, err := exec.CommandContext(ctx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, log)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "parity-check", Version: "1"}, nil)
	sess, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, exe, "mcp")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	tools, err := sess.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatalf("tool discovery: %+v %v", tools, err)
	}
	for _, tc := range []struct {
		cmd, arg, tool string
		input          map[string]any
	}{
		{"search", "idempotency", "search_knowledge", map[string]any{"query": "idempotency"}},
		{"trace", "refunds", "trace_dependencies", map[string]any{"service": "refunds"}},
		{"review", "50001", "review_refund", map[string]any{"cents": 50001}},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			cli, err := exec.CommandContext(ctx, exe, tc.cmd, tc.arg).Output()
			if err != nil {
				t.Fatal(err)
			}
			result, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: tc.input})
			if err != nil {
				t.Fatal(err)
			}
			if result.IsError {
				t.Fatalf("tool error: %+v", result.Content)
			}
			server, err := json.Marshal(result.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			var a, b any
			if err = json.Unmarshal(cli, &a); err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(server, &b); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("CLI: %s\nMCP: %s", cli, server)
			}
		})
	}
	result, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "review_refund", Arguments: map[string]any{"cents": 0}})
	if err != nil || !result.IsError {
		t.Fatalf("expected invalid amount tool error, got %+v %v", result, err)
	}
	if err := exec.CommandContext(ctx, exe, "review", "12.50").Run(); err == nil {
		t.Fatal("accepted decimal cents")
	}
}
