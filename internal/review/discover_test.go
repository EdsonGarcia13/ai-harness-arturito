package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddRepoAutoDiscovery(t *testing.T) {
	dir := t.TempDir()
	ws := filepath.Join(dir, "harness")
	repo := filepath.Join(dir, "orders-service")
	for _, sub := range []string{"schemas", "src/kafka"} {
		if err := os.MkdirAll(filepath.Join(repo, sub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(repo, "pom.xml"), "<project/>")
	put(t, filepath.Join(repo, "schemas", "OrderPlaced.v1.avsc"), `{"type":"record","name":"OrderPlacedV1","fields":[]}`)
	put(t, filepath.Join(repo, "src", "kafka", "OrderConsumer.java"), `@KafkaListener(topics = "orders.events.v1") class OrderConsumer {}`)

	initRep, err := InitProject(ws, "platform")
	if err != nil {
		t.Fatal(err)
	}

	rep, err := AddRepo(t.Context(), initRep.Profile, AddRepoInput{Path: repo})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Repo != "orders-service" || rep.Language != "java" || !rep.WatchAdded || rep.WatchedFiles < 2 || !rep.TopologyAdded {
		t.Fatal("unexpected AddRepo report:", rep)
	}
	if len(rep.DetectedSchemas) != 1 || len(rep.DetectedTopics) != 1 || rep.DetectedTopics[0] != "orders.events.v1" {
		t.Fatal("expected schema & Kafka topic discovery:", rep)
	}

	// Verify the auto-created watch immediately catches a brand-new schema added later!
	p, err := OpenProject(initRep.Profile)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.CheckSources(); err != nil {
		t.Fatal("expected clean baseline after AddRepo:", err)
	}
	put(t, filepath.Join(repo, "schemas", "OrderCancelled.v1.avsc"), `{"type":"record","name":"OrderCancelledV1"}`)
	if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), "OrderCancelled.v1.avsc") {
		t.Fatal("expected auto-created watch to catch newly added schema, got:", err)
	}
}

func TestAddRepoLiquibaseMongoAndLegacyREST(t *testing.T) {
	dir := t.TempDir()
	ws := filepath.Join(dir, "harness")
	initRep, err := InitProject(ws, "platform")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Liquibase SQL migration repository.
	lbRepo := filepath.Join(dir, "payments-db-liquibase")
	if err := os.MkdirAll(filepath.Join(lbRepo, "liquibase", "changesets"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(lbRepo, "db.changelog-master.yaml"), "databaseChangeLog:\n  - includeAll:\n      path: liquibase/changesets\n")
	put(t, filepath.Join(lbRepo, "liquibase", "changesets", "001_create_ledger.sql"), "CREATE TABLE ledger (id BIGINT PRIMARY KEY);")

	lbRep, err := AddRepo(t.Context(), initRep.Profile, AddRepoInput{Path: lbRepo})
	if err != nil {
		t.Fatal(err)
	}
	if lbRep.Language != "liquibase" || !lbRep.WatchAdded || lbRep.WatchedFiles < 2 {
		t.Fatal("unexpected Liquibase AddRepo report:", lbRep)
	}

	// 2. MongoDB / NoSQL migration repository.
	mongoRepo := filepath.Join(dir, "catalog-mongo-migrations")
	if err := os.MkdirAll(filepath.Join(mongoRepo, "mongodb", "collections"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(mongoRepo, "migrate-mongo-config.js"), "module.exports = {};")
	put(t, filepath.Join(mongoRepo, "mongodb", "collections", "products.schema.json"), `{"bsonType":"object"}`)

	mongoRep, err := AddRepo(t.Context(), initRep.Profile, AddRepoInput{Path: mongoRepo})
	if err != nil {
		t.Fatal(err)
	}
	if mongoRep.Language != "mongodb" || !mongoRep.WatchAdded || mongoRep.WatchedFiles < 1 {
		t.Fatal("unexpected MongoDB AddRepo report:", mongoRep)
	}

	// 3. Legacy REST microservice without OpenAPI/Kafka falls back to watching controllers/.
	restRepo := filepath.Join(dir, "legacy-billing-api")
	if err := os.MkdirAll(filepath.Join(restRepo, "src", "controllers"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(restRepo, "go.mod"), "module billing\n")
	put(t, filepath.Join(restRepo, "src", "controllers", "invoice_controller.go"), "package controllers\n")

	restRep, err := AddRepo(t.Context(), initRep.Profile, AddRepoInput{Path: restRepo})
	if err != nil {
		t.Fatal(err)
	}
	if restRep.Language != "go" || !restRep.WatchAdded || len(restRep.WatchPatterns) != 1 || restRep.WatchPatterns[0] != "**/controllers/**/*" {
		t.Fatal("unexpected legacy REST fallback report:", restRep)
	}

	// Verify newly added Liquibase changeset triggers drift immediately!
	p, err := OpenProject(initRep.Profile)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.CheckSources(); err != nil {
		t.Fatal("expected clean baseline:", err)
	}
	put(t, filepath.Join(lbRepo, "liquibase", "changesets", "002_add_outbox.sql"), "CREATE TABLE outbox (id UUID PRIMARY KEY);")
	if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), "002_add_outbox.sql") {
		t.Fatal("expected Liquibase watch drift on new SQL changeset, got:", err)
	}
}

func TestAddRepoPreservesPendingDriftAndCaseREST(t *testing.T) {
	dir := t.TempDir()
	ws := filepath.Join(dir, "harness")
	initRep, err := InitProject(ws, "audit")
	if err != nil {
		t.Fatal(err)
	}

	// Register Alpha with a schema watch, then introduce unreviewed drift on Alpha.
	alpha := filepath.Join(dir, "alpha")
	if err := os.MkdirAll(filepath.Join(alpha, "schemas"), 0700); err != nil {
		t.Fatal(err)
	}
	alphaSchema := filepath.Join(alpha, "schemas", "OrderPlaced.v1.avsc")
	put(t, alphaSchema, `{"type":"record","name":"OrderPlacedV1"}`)
	if _, err := AddRepo(t.Context(), initRep.Profile, AddRepoInput{Path: alpha}); err != nil {
		t.Fatal(err)
	}
	put(t, alphaSchema, `{"type":"record","name":"OrderPlacedV1","doc":"drifted"}`)

	// Finding 6: Beta has mixed-case Controllers/ alongside SQL migrations.
	beta := filepath.Join(dir, "beta")
	for _, sub := range []string{"src/Controllers", "db/migrations"} {
		if err := os.MkdirAll(filepath.Join(beta, sub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctrlFile := filepath.Join(beta, "src", "Controllers", "OrderController.cs")
	put(t, ctrlFile, "public class OrderController {}")
	put(t, filepath.Join(beta, "db", "migrations", "001_init.sql"), "CREATE TABLE t(id INT);")

	betaRep, err := AddRepo(t.Context(), initRep.Profile, AddRepoInput{Path: beta})
	if err != nil {
		t.Fatal(err)
	}
	joinedSample := strings.Join(betaRep.WatchedSample, ",")
	if !strings.Contains(joinedSample, "src/Controllers/OrderController.cs") || !strings.Contains(joinedSample, "db/migrations/001_init.sql") {
		t.Fatal("expected both Controllers/ and SQL migrations in WatchedSample:", betaRep)
	}

	// Finding 2: Adding Beta MUST NOT clear Alpha's pending drift!
	p, err := OpenProject(initRep.Profile)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), "alpha-contracts") {
		t.Fatal("expected Alpha pending drift to remain blocked after adding Beta, got:", err)
	}

	// After restoring Alpha, editing Beta's mixed-case Controller MUST trigger drift!
	put(t, alphaSchema, `{"type":"record","name":"OrderPlacedV1"}`)
	if err := p.CheckSources(); err != nil {
		t.Fatal("expected clean state after restoring Alpha:", err)
	}
	put(t, ctrlFile, "public class OrderController { /* changed */ }")
	if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), "OrderController.cs") {
		t.Fatal("expected case-preserving Controllers/ watch to catch edit, got:", err)
	}

	// RemoveRepo works even after Beta's folder was deleted from disk, and preserves Alpha's pending drift!
	put(t, alphaSchema, `{"type":"record","name":"OrderPlacedV1","doc":"drifted-again"}`)
	if err := os.RemoveAll(beta); err != nil {
		t.Fatal(err)
	}
	remRep, err := RemoveRepo(t.Context(), initRep.Profile, "beta")
	if err != nil || remRep.Repo != "beta" || len(remRep.RemovedWatches) != 1 || !remRep.TopologyUpdated {
		t.Fatal("unexpected RemoveRepo report:", remRep, err)
	}
	if err := p.CheckSources(); err == nil || !strings.Contains(err.Error(), "alpha-contracts") {
		t.Fatal("RemoveRepo must preserve Alpha pending drift, got:", err)
	}
	// Restoring Alpha leaves the project completely healthy without Beta.
	put(t, alphaSchema, `{"type":"record","name":"OrderPlacedV1"}`)
	if err := p.CheckSources(); err != nil {
		t.Fatal("expected clean state after restoring Alpha:", err)
	}
}
