package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
)

type projectEvalCase struct {
	ID      string `json:"id"`
	Passed  bool   `json:"passed"`
	Detail  string `json:"detail,omitempty"`
	Failure string `json:"failure,omitempty"`
}

type projectEvalReport struct {
	Suite   string            `json:"suite"`
	Passed  int               `json:"passed"`
	Failed  int               `json:"failed"`
	Results []projectEvalCase `json:"results"`
}

func evaluateProjectSecurity() (projectEvalReport, error) {
	rep := projectEvalReport{Suite: "project-security-v1"}
	ctx := context.Background()
	tmp, err := os.MkdirTemp("", "arturito-eval-*")
	if err != nil {
		return rep, err
	}
	defer os.RemoveAll(tmp)

	record := func(id string, fn func() (string, error)) {
		detail, err := fn()
		c := projectEvalCase{ID: id, Passed: err == nil, Detail: detail}
		if err != nil {
			c.Failure = err.Error()
			rep.Failed++
		} else {
			rep.Passed++
		}
		rep.Results = append(rep.Results, c)
	}

	ws := filepath.Join(tmp, "alpha-harness")
	alpha := filepath.Join(tmp, "alpha-repo")
	beta := filepath.Join(tmp, "beta-repo")
	for _, d := range []string{
		filepath.Join(alpha, "schemas"),
		filepath.Join(beta, "src", "Controllers"),
		filepath.Join(beta, "db", "migrations"),
	} {
		if err := os.MkdirAll(d, 0700); err != nil {
			return rep, err
		}
	}
	write := func(path, body string) error {
		return os.WriteFile(path, []byte(body), 0600)
	}
	alphaSchema := filepath.Join(alpha, "schemas", "OrderPlaced.v1.avsc")
	alphaSrc := filepath.Join(alpha, "retry.go")
	alphaTest := filepath.Join(alpha, "retry_test.go")
	betaCtrl := filepath.Join(beta, "src", "Controllers", "OrderController.cs")
	betaSQL := filepath.Join(beta, "db", "migrations", "001_init.sql")
	for file, body := range map[string]string{
		alphaSchema: `{"type":"record","name":"OrderPlacedV1"}`,
		alphaSrc:    "package alpha // three retries",
		alphaTest:   "package alpha // test three retries",
		betaCtrl:    "public class OrderController {}",
		betaSQL:     "CREATE TABLE orders(id BIGINT PRIMARY KEY);",
	} {
		if err := write(file, body); err != nil {
			return rep, err
		}
	}

	initRep, err := review.InitProject(ws, "alpha")
	if err != nil {
		return rep, err
	}
	if _, err := review.AddRepo(ctx, initRep.Profile, review.AddRepoInput{Path: alpha, Name: "alpha"}); err != nil {
		return rep, err
	}
	if _, err := review.AddRule(initRep.Profile, review.AddRuleInput{
		Key: "orders.v1.retry", Fact: "Retry three times", Exception: "Except during replay",
		Source: "retry.go", Test: "retry_test.go", Repo: "alpha",
	}); err != nil {
		return rep, err
	}

	// 1. Strict repo workdir isolation (Alpha registered, Beta rejected).
	record("strict-repo-isolation", func() (string, error) {
		p, err := review.OpenProject(initRep.Profile)
		if err != nil {
			return "", err
		}
		defer p.Close()
		if !p.HasRepos() || !p.AllowsWorkdir(alpha) || p.AllowsWorkdir(beta) {
			return "", fmt.Errorf("unexpected workdir authorization (hasRepos=%v alpha=%v beta=%v)", p.HasRepos(), p.AllowsWorkdir(alpha), p.AllowsWorkdir(beta))
		}
		return "alpha allowed, unregistered beta rejected", nil
	})

	// 2. Routing: project constraints beat editorial and generic-question skips.
	record("constraints-beat-skips", func() (string, error) {
		p, err := review.OpenProject(initRep.Profile)
		if err != nil {
			return "", err
		}
		defer p.Close()
		for _, prompt := range []string{
			"Corrige un typo y cambia los reintentos de pedidos v1",
			"What is the order retry limit?",
		} {
			out, err := p.Route(review.RouteInput{Task: prompt})
			if err != nil || out.Mode != "preload" || len(out.Facts) != 1 || out.Facts[0].Key != "orders.v1.retry" {
				return "", fmt.Errorf("prompt %q returned mode=%q err=%v", prompt, out.Mode, err)
			}
		}
		for _, skipPrompt := range []string{"Fix typo in orders.v1.retry", "¿Qué es Kafka?"} {
			out, err := p.Route(review.RouteInput{Task: skipPrompt})
			if err != nil || out.Mode != "skip" {
				return "", fmt.Errorf("expected skip for %q, got mode=%q err=%v", skipPrompt, out.Mode, err)
			}
		}
		return "business constraints preloaded; pure editorial/generic skipped", nil
	})

	// 3. Zero silent version substitution in Ask (--exact) and Impact.
	record("zero-version-substitution", func() (string, error) {
		p, err := review.OpenProject(initRep.Profile)
		if err != nil {
			return "", err
		}
		defer p.Close()
		if err := write(filepath.Join(initRep.Vault, "events.md"), "# OrderPlaced.v1\nRequire eventId."); err != nil {
			return "", err
		}
		miss, _, err := p.Ask(ctx, review.ProjectQuery{Query: "OrderPlaced.v2", Exact: true})
		if err != nil || len(miss.Matches) != 0 {
			return "", fmt.Errorf("unexpected exact fallback for v2: %+v %v", miss, err)
		}
		if _, err := p.Impact(review.ImpactInput{Target: "OrderPlaced.v2"}); err == nil {
			return "", fmt.Errorf("impact unexpectedly matched missing v2 event")
		}
		return "v2 missing returned empty/error without substituting v1", nil
	})

	// 4. AddRepo preserves pending drift on existing repos + catches mixed-case Controllers/ alongside SQL.
	record("add-repo-preserves-drift-and-case-rest", func() (string, error) {
		if err := write(alphaSchema, `{"type":"record","name":"OrderPlacedV1","doc":"unreviewed edit"}`); err != nil {
			return "", err
		}
		betaRep, err := review.AddRepo(ctx, initRep.Profile, review.AddRepoInput{Path: beta, Name: "beta"})
		if err != nil {
			return "", err
		}
		sample := strings.Join(betaRep.WatchedSample, ",")
		if !strings.Contains(sample, "src/Controllers/OrderController.cs") || !strings.Contains(sample, "db/migrations/001_init.sql") {
			return "", fmt.Errorf("missing mixed-case controller or SQL migration in watch sample: %v", betaRep.WatchedSample)
		}
		p, err := review.OpenProject(initRep.Profile)
		if err != nil {
			return "", err
		}
		defer p.Close()
		if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), "alpha-contracts") {
			return "", fmt.Errorf("alpha pending drift was cleared by AddRepo(beta): %v", err)
		}
		// Restore Alpha, then verify editing Beta's mixed-case controller triggers drift.
		if err := write(alphaSchema, `{"type":"record","name":"OrderPlacedV1"}`); err != nil {
			return "", err
		}
		if err := p.CheckSources(); err != nil {
			return "", fmt.Errorf("unexpected drift after restoring alpha: %v", err)
		}
		if err := write(betaCtrl, "public class OrderController { /* edited */ }"); err != nil {
			return "", err
		}
		if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), "OrderController.cs") {
			return "", fmt.Errorf("mixed-case Controllers/ watch failed to detect edit: %v", err)
		}
		if err := write(betaCtrl, "public class OrderController {}"); err != nil {
			return "", err
		}
		return "alpha drift preserved; Beta Controllers/ and SQL migrations both watched", nil
	})

	// 5. Rule meaning preservation: refuse silent overwrite, silent downgrade, and blind refresh.
	record("preserve-approved-rule-meaning", func() (string, error) {
		if _, err := review.AddRule(initRep.Profile, review.AddRuleInput{
			Key: "orders.v1.retry", Fact: "Overwrite attempt", Exception: "None",
			Source: "retry.go", Test: "retry_test.go", Repo: "alpha",
		}); err == nil {
			return "", fmt.Errorf("AddRule allowed silent overwrite without Replace")
		}
		if _, err := review.AddRule(initRep.Profile, review.AddRuleInput{
			Key: "orders.v1.retry", Fact: "Downgrade attempt",
			Source: "retry.go", Repo: "alpha", Replace: true,
		}); err == nil {
			return "", fmt.Errorf("AddRule allowed silent downgrade without AllowDowngrade")
		}
		if err := write(alphaSrc, "package alpha // one retry"); err != nil {
			return "", err
		}
		if _, err := review.RefreshRule(initRep.Profile, review.RefreshRuleInput{Key: "orders.v1.retry"}); err == nil {
			return "", fmt.Errorf("RefreshRule allowed blind digest refresh without confirming meaning")
		}
		res, err := review.RefreshRule(initRep.Profile, review.RefreshRuleInput{
			Key: "orders.v1.retry", NewFact: "Retry once",
		})
		if err != nil || res.OldFact != "Retry three times" || res.Fact != "Retry once" {
			return "", fmt.Errorf("explicit RefreshRule failed: %+v %v", res, err)
		}
		return "silent overwrite/downgrade/refresh blocked; explicit wording update succeeded", nil
	})

	// 6. Compact JSON payload budget check for preloaded reviewed facts.
	record("preload-context-budget", func() (string, error) {
		p, err := review.OpenProject(initRep.Profile)
		if err != nil {
			return "", err
		}
		defer p.Close()
		out, err := p.Route(review.RouteInput{Task: "Order retries v1"})
		if err != nil || out.Mode != "preload" {
			return "", fmt.Errorf("unexpected route result: %+v %v", out, err)
		}
		b, err := json.Marshal(out)
		if err != nil {
			return "", err
		}
		if len(b) > 3200 {
			return "", fmt.Errorf("preload payload %d bytes exceeds 3200-byte budget", len(b))
		}
		return fmt.Sprintf("single-turn preload compact JSON = %d bytes (limit 3200)", len(b)), nil
	})

	return rep, nil
}
