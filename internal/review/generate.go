//go:build ignore

package main

import (
	"log"
	"os"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
)

func main() {
	note, err := review.PolicyMarkdown()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("data/policy.md", []byte(note), 0644); err != nil {
		log.Fatal(err)
	}
}
