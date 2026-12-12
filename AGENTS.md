# Arturito

Use synthetic fixtures only. Keep real customer data, internal names, access tokens, proprietary examples and machine-specific paths out of commits and screenshots.

## Use project evidence on demand

Skip Arturito when the task is self-contained. Use the [Arturito skill](.agents/skills/arturito/SKILL.md) when requested or when an unresolved project rule, contract or dependency could change the work, even in new code. Reuse current evidence. Keep lookups within the authorized project.

## Making changes

Keep behavior in `internal/review`. Both interfaces must call the same operations. Preserve the JSON contract or update clients and tests together. For policy edits, update the rule, its source and the boundary tests together. Run `go fmt ./...`, `go vet ./...` and `go test ./...` before proposing changes.
