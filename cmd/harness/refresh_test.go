package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
)

func blockIndexCache(t *testing.T, cache string) func() {
	t.Helper()
	const hold = `
import sqlite3,sys
with sqlite3.connect(sys.argv[1]) as db:
    db.execute("BEGIN IMMEDIATE")
    print("locked",flush=True)
    sys.stdin.read()
`
	ctx, cancel := context.WithTimeout(t.Context(), 18*time.Second)
	cmd := exec.CommandContext(ctx, os.Getenv("ARTURITO_PYTHON"), "-I", "-B", "-c", hold, cache)
	stop, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	release := func() { _ = stop.Close(); _ = cmd.Wait(); cancel() }
	done := false
	unlock := func() {
		if !done {
			done = true
			release()
		}
	}
	t.Cleanup(unlock)
	if ready, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || strings.TrimSpace(ready) != "locked" {
		t.Fatalf("cannot lock SQLite fixture: %q %v", ready, err)
	}
	return unlock
}

func TestSharedHostEditsWhileGemmaIsWaiting(t *testing.T) {
	if !review.ModelConfigured() {
		t.Skip("requires local Gemma")
	}
	t.Setenv("ARTURITO_HOST", "codex")
	t.Setenv("ARTURITO_PROFILE", "")
	library := t.TempDir()
	h, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	ctx := t.Context()
	start, err := h.CreateProject(ctx, createProjectInput{Name: "orders", Semantic: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Current().Index(ctx); err != nil {
		t.Fatal(err)
	}
	databases, err := filepath.Glob(filepath.Join(filepath.Dir(start.Profile), ".arturito-cache", "*.sqlite3"))
	if err != nil || len(databases) != 1 {
		t.Fatal(databases, err)
	}

	checkout := t.TempDir()
	if err := os.WriteFile(filepath.Join(checkout, "package.json"), []byte(`{"dependencies":{"event-bus":"1.0.0"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	type result struct {
		snap review.DashboardSnapshot
		err  error
	}
	waitForBinding := func(exists bool) {
		t.Helper()
		timeout := time.Now().Add(4 * time.Second)
		for {
			data, err := os.ReadFile(start.Profile)
			if err == nil && strings.Contains(string(data), `"extract": true`) == exists {
				return
			}
			if time.Now().After(timeout) {
				t.Fatalf("binding did not reach expected state %v", exists)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	resultOf := func(done <-chan result, timeout time.Duration) result {
		t.Helper()
		select {
		case r := <-done:
			return r
		case <-time.After(timeout):
			t.Fatal("dashboard operation stayed blocked")
		}
		return result{}
	}

	unlock := blockIndexCache(t, databases[0])
	added := make(chan result, 1)
	go func() {
		snap, err := h.AddRepo(ctx, addRepoUIInput{EditRevision: start.EditRevision, Name: "orders", Path: checkout})
		added <- result{snap, err}
	}()
	waitForBinding(true)
	select {
	case r := <-added:
		t.Fatalf("index should still be waiting: %+v", r)
	default:
	}
	refreshed := make(chan result, 1)
	go func() {
		snap, err := h.Dashboard(ctx)
		refreshed <- result{snap, err}
	}()
	if r := resultOf(refreshed, 4*time.Second); r.err != nil || len(r.snap.Repos) != 1 {
		t.Fatal(r)
	}
	// Another host can acquire the library lock while the first one indexes.
	t.Setenv("ARTURITO_HOST", "antigravity")
	other, err := openPluginHost(library)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.CreateProject(ctx, createProjectInput{Name: "payments"}); err != nil {
		t.Fatal(err)
	}
	unlock()
	r := resultOf(added, 12*time.Second)
	if r.err != nil || r.snap.Index == nil || r.snap.Index.Computed != 1 {
		t.Fatal(r)
	}

	unlock = blockIndexCache(t, databases[0])
	defer unlock()
	removeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	removed := make(chan result, 1)
	go func() {
		snap, err := h.RemoveRepo(removeCtx, removeRepoUIInput{EditRevision: r.snap.EditRevision, Name: "orders"})
		removed <- result{snap, err}
	}()
	waitForBinding(false)
	cancel()
	r = resultOf(removed, 4*time.Second)
	if r.err != nil || len(r.snap.Repos) != 0 || r.snap.IndexWarning != context.Canceled.Error() {
		t.Fatalf("expected removal to persist with cancelled index refresh: %+v", r)
	}
}
