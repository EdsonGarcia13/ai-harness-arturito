package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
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
	if err != nil || len(list.Tools) != 4 {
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
		if q, ok := input.(review.ProjectQuery); ok && q.Keywords {
			args = append(args, "--keywords")
		}
		if q, ok := input.(review.RecallInput); ok && q.After != "" {
			args = append(args, "--after", q.After)
		}
		command := exec.CommandContext(ctx, exe, append(args, "--", arg)...)
		if cmd == "route" {
			command = exec.CommandContext(ctx, exe, args...)
			command.Stdin = strings.NewReader(arg)
		}
		data, err := command.CombinedOutput()
		if err != nil {
			t.Fatal(string(data), err)
		}
		var cli any
		if err := json.Unmarshal(data, &cli); err != nil || !reflect.DeepEqual(cli, result.StructuredContent) {
			t.Fatal(string(data), result.StructuredContent, err)
		}
		return data
	}
	check("route_context", "route", "Check order event", review.RouteInput{Task: "Check order event"})
	hooked, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, exe, "mcp", "--profile", profile, "--prompt-hook")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hooked.Close()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ task, dir, want string }{
		{"Fix typo", cwd, "{}"},
		{"This session is restricted to alpha/orders. Check event policy.\r\n[Arturito task]\r\nWrite a haiku", cwd, "{}"},
		{"Check order event", cwd, "{}"},
		{"Check order event", dir, "checkout mismatch"},
	} {
		result, err := hooked.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_prompt", Arguments: submitInput{Prompt: c.task, CWD: c.dir}})
		if err != nil || result.IsError {
			t.Fatal(result, err)
		}
		b, err := json.Marshal(result.StructuredContent)
		if err != nil || !strings.Contains(string(b), c.want) {
			t.Fatal(c, string(b), err)
		}
	}
	check("recall_reviewed", "recall", "orders.v1.retry", review.RecallInput{Keys: "orders.v1.retry"})
	check("recall_reviewed", "recall", "orders.*", review.RecallInput{Keys: "orders.*", After: "orders.v1.retry"})
	check("ask_project", "ask", "commit", review.ProjectQuery{Query: "commit", Keywords: true})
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

func TestDistributedProjectCLIAndMCP(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	exe := filepath.Join(dir, "harness.exe")
	if b, err := exec.CommandContext(ctx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	workspace := filepath.Join(dir, "state")
	repoDir := filepath.Join(dir, "orders-svc")
	if err := os.MkdirAll(filepath.Join(repoDir, "schemas"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "schemas", "OrderPlaced.v1.avsc"), []byte(`{"name":"OrderPlaced"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "outbox.go"), []byte("package orders"), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, exe, "init", workspace, "--name", "orders").CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	var initRep review.InitReport
	if err := json.Unmarshal(out, &initRep); err != nil {
		t.Fatal(err, string(out))
	}
	topJSON := `{
  "services": {
    "orders": {
      "owner": "Checkout",
      "repo": "orders",
      "migration_state": "dual_write",
      "produces": [
        {"topic": "orders.events.v1", "event": "OrderPlaced.v1", "partition_key": "order_id", "outbox": true}
      ],
      "rules": ["orders.v1.outbox"]
    },
    "payments": {
      "owner": "Transactions",
      "consumes": [
        {"topic": "orders.events.v1", "event": "OrderPlaced.v1", "consumer_group": "payments-cg", "idempotency_key": "event_id", "dlq": "payments.dlq"}
      ]
    }
  }
}`
	if err := os.WriteFile(initRep.Topology, []byte(topJSON), 0600); err != nil {
		t.Fatal(err)
	}
	profJSON := `{
  "memory": "` + initRep.MemoryID + `",
  "vault": "vault",
  "model": "none",
  "topology": "topology.json",
  "repos": [{"name": "orders", "path": ` + mustJSON(t, repoDir) + `}],
  "watches": [{"name": "orders-schemas", "repo": "orders", "patterns": ["schemas/**/*.avsc"]}]
}`
	if err := os.WriteFile(initRep.Profile, []byte(profJSON), 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.CommandContext(ctx, exe, "sync", "--profile", initRep.Profile, "--accept").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	if b, err := exec.CommandContext(ctx, exe, "rule", "add", "--profile", initRep.Profile, "--key", "orders.v1.outbox", "--fact", "Use outbox table", "--source", "outbox.go", "--repo", "orders").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	if b, err := exec.CommandContext(ctx, exe, "doctor", "--profile", initRep.Profile, "--strict").CombinedOutput(); err != nil {
		t.Fatal("expected strict doctor to pass:", err, string(b))
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "dist-check", Version: "1"}, nil)
	sess, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, exe, "mcp", "--profile", initRep.Profile, "--prompt-hook")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	list, err := sess.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 6 {
		t.Fatal("expected 6 project tools with topology enabled:", list, err)
	}

	// Verify CLI and MCP parity for trace_impact.
	mcpRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "trace_impact", Arguments: review.ImpactInput{Target: "OrderPlaced.v1"}})
	if err != nil || mcpRes.IsError {
		t.Fatal(mcpRes, err)
	}
	cliRaw, err := exec.CommandContext(ctx, exe, "impact", "--profile", initRep.Profile, "--", "OrderPlaced.v1").CombinedOutput()
	if err != nil {
		t.Fatal(err, string(cliRaw))
	}
	var cliObj any
	if err := json.Unmarshal(cliRaw, &cliObj); err != nil || !reflect.DeepEqual(cliObj, mcpRes.StructuredContent) {
		t.Fatal("CLI/MCP impact mismatch:", string(cliRaw), mcpRes.StructuredContent)
	}

	// Multi-repo CWD allowed by arturito_prompt hook!
	hookRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_prompt", Arguments: submitInput{Prompt: "Check orders v1 outbox", CWD: repoDir}})
	if err != nil || hookRes.IsError {
		t.Fatal(hookRes, err)
	}
	hookBytes, _ := json.Marshal(hookRes.StructuredContent)
	if !strings.Contains(string(hookBytes), "orders.v1.outbox") || !strings.Contains(string(hookBytes), "needs_test") {
		t.Fatal("expected observed warning in registered repo CWD:", string(hookBytes))
	}

	// Break the graph while the session is running. CLI and MCP must agree,
	// and the optional warning-only hook must alert even without selected keys.
	if err := os.WriteFile(initRep.Topology, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	const task = "Update the adapter"
	route, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "route_context", Arguments: review.RouteInput{Task: task}})
	if err != nil || route.IsError {
		t.Fatal(route, err)
	}
	cmd := exec.CommandContext(ctx, exe, "route", "--compact", "--profile", initRep.Profile)
	cmd.Stdin = strings.NewReader(task)
	raw, err := cmd.CombinedOutput()
	var compact map[string]any
	if err != nil || json.Unmarshal(raw, &compact) != nil || !reflect.DeepEqual(compact, route.StructuredContent) ||
		compact["mode"] != "verify" || compact["topology_status"] != "invalid" {
		t.Fatal("CLI/MCP topology mismatch:", string(raw), route.StructuredContent, err)
	}
	alert, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_prompt", Arguments: submitInput{Prompt: task, CWD: repoDir}})
	if err != nil || alert.IsError || !strings.Contains(mustJSON(t, alert.StructuredContent), "topology invalid") {
		t.Fatal("missing topology alert:", alert, err)
	}

	// A broken graph must not mask a new schema drift alert.
	if err := os.WriteFile(filepath.Join(repoDir, "schemas", "OrderCancelled.v1.avsc"), []byte(`{"name":"OrderCancelled"}`), 0600); err != nil {
		t.Fatal(err)
	}
	driftRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_prompt", Arguments: submitInput{Prompt: task, CWD: repoDir}})
	if err != nil || driftRes.IsError {
		t.Fatal(driftRes, err)
	}
	driftBytes, _ := json.Marshal(driftRes.StructuredContent)
	if !strings.Contains(string(driftBytes), "drift alert") || !strings.Contains(string(driftBytes), "OrderCancelled.v1.avsc") {
		t.Fatal("expected watch drift alert naming new schema:", string(driftBytes))
	}
	// Repairing topology must leave the existing watch drift pending.
	if err := os.WriteFile(initRep.Topology, []byte(topJSON), 0600); err != nil {
		t.Fatal(err)
	}
	driftRes, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_prompt", Arguments: submitInput{Prompt: "Check orders v1 outbox", CWD: repoDir}})
	if err != nil || driftRes.IsError || !strings.Contains(mustJSON(t, driftRes.StructuredContent), "drift alert") {
		t.Fatal("lost drift after topology repair:", driftRes, err)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPluginDataMCPAppUI(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	exe := filepath.Join(dir, "harness.exe")
	if b, err := exec.CommandContext(ctx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	pluginData := filepath.Join(dir, "plugin-data")
	client := mcp.NewClient(&mcp.Implementation{Name: "ui-check", Version: "1"}, nil)
	sess, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, exe, "mcp", "--plugin-data", pluginData)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	resList, err := sess.ListResources(ctx, nil)
	if err != nil || len(resList.Resources) != 1 || resList.Resources[0].URI != arturitoAppURI || resList.Resources[0].MIMEType != arturitoAppMIME {
		t.Fatal("unexpected MCP App resources:", resList, err)
	}
	readRes, err := sess.ReadResource(ctx, &mcp.ReadResourceParams{URI: arturitoAppURI})
	if err != nil || len(readRes.Contents) != 1 || !strings.Contains(readRes.Contents[0].Text, "<!doctype html>") {
		t.Fatal("unexpected MCP App HTML resource:", readRes, err)
	}
	dashRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_dashboard", Arguments: map[string]any{}})
	if err != nil || dashRes.IsError {
		t.Fatal("arturito_dashboard failed:", dashRes, err)
	}
	b, _ := json.Marshal(dashRes.StructuredContent)
	if !strings.Contains(string(b), `"kind":"dashboard"`) || !strings.Contains(string(b), `"healthy":true`) || !strings.Contains(string(b), `"can_switch":true`) {
		t.Fatal("unexpected dashboard payload:", string(b))
	}
	// Create a new isolated project from the app-only tool and verify live switch.
	createRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_app_create_project", Arguments: createProjectInput{Name: "orders-kafka", Semantic: false}})
	if err != nil || createRes.IsError {
		t.Fatal("arturito_app_create_project failed:", createRes, err)
	}
	cb, _ := json.Marshal(createRes.StructuredContent)
	if !strings.Contains(string(cb), `"project_name":"orders-kafka"`) {
		t.Fatal("expected live switch to orders-kafka:", string(cb))
	}
	// Auto-onboard a local microservice repo with schemas + Kafka listener via app-only AddRepo tool!
	sampleRepo := filepath.Join(dir, "orders-svc")
	if err := os.MkdirAll(filepath.Join(sampleRepo, "schemas"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sampleRepo, "schemas", "OrderPlaced.v1.avsc"), []byte(`{"type":"record","name":"OrderPlacedV1"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sampleRepo, "consumer.go"), []byte(`package orders; var _ = Subscribe("orders.events.v1")`), 0600); err != nil {
		t.Fatal(err)
	}
	var before, after review.DashboardSnapshot
	if err := json.Unmarshal(cb, &before); err != nil || before.EditRevision == "" {
		t.Fatal("missing initial edit revision", err)
	}
	repoRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_app_add_repo", Arguments: addRepoUIInput{Path: sampleRepo, EditRevision: before.EditRevision}})
	if err != nil || repoRes.IsError {
		t.Fatal("arturito_app_add_repo failed:", repoRes, err)
	}
	rb, _ := json.Marshal(repoRes.StructuredContent)
	if !strings.Contains(string(rb), `"orders-svc"`) || !strings.Contains(string(rb), `"orders.events.v1"`) {
		t.Fatal("expected auto-discovered repo and Kafka topic in dashboard:", string(rb))
	}
	if err := json.Unmarshal(rb, &after); err != nil || after.EditRevision == "" || after.EditRevision == before.EditRevision {
		t.Fatal("edit revision was not renewed", err)
	}
	stale, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_app_remove_repo", Arguments: removeRepoUIInput{Name: "orders-svc", EditRevision: before.EditRevision}})
	if err != nil || !stale.IsError {
		t.Fatal("stale dashboard edit must fail", stale, err)
	}
	// Remove the repo via app-only RemoveRepo tool and verify it disappears cleanly.
	remRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_app_remove_repo", Arguments: removeRepoUIInput{Name: "orders-svc", EditRevision: after.EditRevision}})
	if err != nil || remRes.IsError {
		eb, _ := json.Marshal(remRes)
		t.Fatal("arturito_app_remove_repo failed:", string(eb), err)
	}
	rmb, _ := json.Marshal(remRes.StructuredContent)
	if strings.Contains(string(rmb), `"repos":["orders-svc"]`) {
		t.Fatal("expected orders-svc removed from dashboard repos:", string(rmb))
	}
	// Switch back to default live without restarting MCP.
	swRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_app_switch_profile", Arguments: switchProjectInput{Name: "default"}})
	if err != nil || swRes.IsError {
		t.Fatal("arturito_app_switch_profile failed:", swRes, err)
	}
	sb, _ := json.Marshal(swRes.StructuredContent)
	if !strings.Contains(string(sb), `"project_name":"default"`) {
		t.Fatal("expected live switch back to default:", string(sb))
	}
}

func TestAuditRegressionCrossRepoAndSessionDedup(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	exe := filepath.Join(dir, "harness.exe")
	if b, err := exec.CommandContext(ctx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	ws := filepath.Join(dir, "alpha-harness")
	alphaRepo := filepath.Join(dir, "alpha-repo")
	betaRepo := filepath.Join(dir, "beta-repo")
	for _, d := range []string{alphaRepo, betaRepo} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	srcFile := filepath.Join(alphaRepo, "retry.go")
	testFile := filepath.Join(alphaRepo, "retry_test.go")
	if err := os.WriteFile(srcFile, []byte("package alpha // 3 retries"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testFile, []byte("package alpha // test 3 retries"), 0600); err != nil {
		t.Fatal(err)
	}
	initRep, err := review.InitProject(ws, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := review.AddRepo(ctx, initRep.Profile, review.AddRepoInput{Path: alphaRepo, Name: "alpha"}); err != nil {
		t.Fatal(err)
	}
	if _, err := review.AddRule(initRep.Profile, review.AddRuleInput{
		Key: "orders.v1.retry", Fact: "Retry three times", Exception: "Except during replay",
		Source: "retry.go", Test: "retry_test.go", Repo: "alpha",
	}); err != nil {
		t.Fatal(err)
	}

	// Finding 1: Start the MCP server with working directory = betaRepo while profile ONLY registers alphaRepo!
	cmd := exec.CommandContext(ctx, exe, "mcp", "--profile", initRep.Profile, "--prompt-hook")
	cmd.Dir = betaRepo
	client := mcp.NewClient(&mcp.Implementation{Name: "audit-check", Version: "1"}, nil)
	sess, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	callHook := func(in submitInput) string {
		t.Helper()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_prompt", Arguments: in})
		if err != nil || res.IsError {
			t.Fatal(res, err)
		}
		b, _ := json.Marshal(res.StructuredContent)
		return string(b)
	}

	// Beta prompt MUST be blocked with checkout mismatch even though server started in betaRepo!
	betaOut := callHook(submitInput{Prompt: "Order retries v1", CWD: betaRepo, SessionID: "s-beta"})
	if !strings.Contains(betaOut, "checkout mismatch") || strings.Contains(betaOut, "Retry three times") {
		t.Fatal("cross-project leak from server CWD:", betaOut)
	}

	// A normal session gets warnings only. It cannot infer what Codex remembers.
	quiet := submitInput{Prompt: "Order retries v1", CWD: alphaRepo, SessionID: "quiet"}
	for _, in := range []submitInput{quiet, quiet, {Prompt: "Order retries v1", CWD: alphaRepo}} {
		if got := callHook(in); got != "{}" {
			t.Fatal("unexpected prompt payload", got)
		}
	}
	nested := filepath.Join(alphaRepo, "nested")
	if err := os.MkdirAll(filepath.Join(nested, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := callHook(submitInput{Prompt: "order retries", CWD: nested}); !strings.Contains(got, "checkout mismatch") {
		t.Fatal(got)
	}
	zero, one := 0, 1
	// Explicit preloading requires a known compaction generation to reuse.
	for i := 0; i < 2; i++ {
		if got := callHook(submitInput{Prompt: "Order retries v1", CWD: alphaRepo, Preload: true, SessionID: "no-generation"}); !strings.Contains(got, "Retry three times") {
			t.Fatal(got)
		}
	}
	turn1 := callHook(submitInput{Prompt: "Order retries v1", CWD: alphaRepo, SessionID: "s1", Preload: true, CompactionSeq: &zero})
	if !strings.Contains(turn1, "Retry three times") {
		t.Fatal("expected full preload on turn 1:", turn1)
	}
	turn2 := callHook(submitInput{Prompt: "Order retries v1", CWD: alphaRepo, SessionID: "s1", Preload: true, CompactionSeq: &zero})
	if !strings.Contains(turn2, "Reuse earlier session evidence") || len(turn2) >= len(turn1)/2 {
		t.Fatal("expected compact reuse notice on turn 2:", turn2)
	}
	// Context compaction invalidates reuse and re-sends full payload!
	afterCompact := callHook(submitInput{Prompt: "Order retries v1", CWD: alphaRepo, SessionID: "s1", Preload: true, CompactionSeq: &one})
	if !strings.Contains(afterCompact, "Retry three times") {
		t.Fatal("expected full preload after compaction:", afterCompact)
	}
	// Different session never reuses s1's cache!
	otherSess := callHook(submitInput{Prompt: "Order retries v1", CWD: alphaRepo, SessionID: "s2", Preload: true, CompactionSeq: &zero})
	if !strings.Contains(otherSess, "Retry three times") {
		t.Fatal("expected full preload for distinct session:", otherSess)
	}
	// Stale source immediately invalidates and NEVER gets suppressed!
	if err := os.WriteFile(srcFile, []byte("package alpha // 1 retry"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, task := range []string{"Now add tests", "Order retries v1"} {
		quiet.Prompt = task
		got := callHook(quiet)
		if !strings.Contains(got, "orders.v1.retry stale") || strings.Contains(got, "Retry three times") {
			t.Fatal(got)
		}
	}
	if got := callHook(submitInput{Prompt: "Now add tests", CWD: alphaRepo, SessionID: "other"}); got != "{}" {
		t.Fatal("unrelated session saw previous keys", got)
	}
	staleOut := callHook(submitInput{Prompt: "Order retries v1", CWD: alphaRepo, SessionID: "s1", Preload: true, CompactionSeq: &one})
	if !strings.Contains(staleOut, `\"state\":\"stale\"`) || strings.Contains(staleOut, "Reuse earlier") {
		t.Fatal("expected stale warning, got:", staleOut)
	}
}

func TestPromptHookOptIn(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	exe := filepath.Join(dir, "harness.exe")
	if b, err := exec.CommandContext(ctx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	project, err := review.InitProject(filepath.Join(dir, "state"), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARTURITO_PROFILE", project.Profile)
	graphOnly := filepath.Join(filepath.Dir(project.Profile), "graph.profile.json")
	if err := os.WriteFile(graphOnly, []byte(`{"model":"none","vault":"vault","topology":"topology.json"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"mcp", "--prompt-hook"}, {"mcp", "--vault", project.Vault, "--prompt-hook"}} {
		b, err := exec.CommandContext(ctx, exe, args...).CombinedOutput()
		if err == nil || !strings.Contains(string(b), "--prompt-hook requires") {
			t.Fatal(args, err, string(b))
		}
	}
	for name, args := range map[string][]string{
		"profile": {"mcp", "--profile", project.Profile},
		"graph":   {"mcp", "--profile", graphOnly},
		"ui":      {"mcp", "--profile", project.Profile, "--ui"},
		"plugin":  {"mcp", "--plugin-data", filepath.Join(dir, "plugin")},
	} {
		t.Run(name, func(t *testing.T) {
			catalog := func(flags ...string) map[string]bool {
				t.Helper()
				client := mcp.NewClient(&mcp.Implementation{Name: "hook-test", Version: "1"}, nil)
				cmd := exec.CommandContext(ctx, exe, append(args, flags...)...)
				cmd.Dir = dir
				session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				list, err := session.ListTools(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				tools := map[string]bool{}
				for _, tool := range list.Tools {
					tools[tool.Name] = true
				}
				// A hidden tool must not be callable by a client that knows its name.
				res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "arturito_prompt", Arguments: submitInput{Prompt: "Check orders", CWD: dir}})
				if tools["arturito_prompt"] != (err == nil && !res.IsError) {
					t.Fatalf("catalog and handler disagree: %v, %v", res, err)
				}
				list, err = session.ListTools(ctx, nil)
				if err != nil {
					t.Fatal("server unavailable after call", err)
				}
				return tools
			}
			plain := catalog()
			if plain["arturito_prompt"] || !plain["route_context"] || !plain["ask_project"] || plain["recall_reviewed"] != (name != "graph") || !plain["trace_impact"] || plain["arturito_dashboard"] != (name == "ui" || name == "plugin") {
				t.Fatal(plain)
			}
			if disabled := catalog("--prompt-hook=false"); !reflect.DeepEqual(plain, disabled) {
				t.Fatal(disabled)
			}
			plain["arturito_prompt"] = true
			if enabled := catalog("--prompt-hook"); !reflect.DeepEqual(plain, enabled) {
				t.Fatal(enabled)
			}
		})
	}
}
