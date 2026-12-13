# Arturito

Use synthetic fixtures only. Keep real customer data, internal names, access tokens, proprietary examples and machine-specific paths out of commits and screenshots.

## Use project evidence on demand

Skip Arturito when the task is self-contained. Use the [Arturito skill](.agents/skills/arturito/SKILL.md) when requested or when an unresolved project rule, contract or dependency could change the work, even in new code. Prefer CLI-first on-demand lookups and session reuse; reserve hooks for drift detection, invalidation, and non-redundant preloads. Keep lookups within the authorized project.

## Non-negotiable invariants

Never weaken any of these invariants for convenience:

1. **Strict project isolation:** When a profile declares `repos`, only those registered checkouts are authorized in `arturito_prompt`—never fall back to the MCP process's launch CWD. Never share session reuse state across projects or sessions.
2. **Never silently clear pending drift:** Onboarding a new repo (`repo add`) or editing unrelated config must never accept or clear pending `checks` or `watches` drift on existing repos.
3. **Preserve approved meaning:** Never overwrite an existing rule without `--replace`, never downgrade `reviewed` -> `observed` without `--allow-downgrade`, and never allow blind bulk digest refresh (`--all`) without confirming or updating the rule wording (`--unchanged` or `--fact`/`--exception`).
4. **Preserve path casing and multi-OS fidelity:** Always preserve real directory casing (e.g. `Controllers/OrderController.cs`) in watch patterns and test mixed-case paths alongside SQL/NoSQL/Kafka artifacts.
5. **Project constraints beat skip heuristics & respect multi-turn token budgets:** Never let editorial/generic-question skips hide matching business rules; never suppress `stale` or `verify` warnings; measure multi-turn context size instead of assuming 1-turn wins hold across repeated turns.

## Making changes

Keep behavior in `internal/review`. Both interfaces must call the same operations. Preserve the JSON contract or update clients and tests together. For policy edits, update the rule, its source and the boundary tests together. For security, routing, memory, or drift changes, pair implementation with adversarial regression tests and run an independent audit before merging.

Run before proposing changes:

```sh
go mod verify
go fmt ./...
go vet ./...
go test -race ./...
go run ./cmd/eval
go run ./cmd/eval -suite project-security-v1
```
