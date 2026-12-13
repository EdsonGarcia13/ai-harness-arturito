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
