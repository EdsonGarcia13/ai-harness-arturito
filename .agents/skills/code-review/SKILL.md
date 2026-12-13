---
name: code-review
description: Bilingual (EN/ES) adversarial code review and verification playbook to audit diffs, catch bugs, regressions, security/isolation gaps, distributed contract drift, and missing edge-case tests before merging (revisión de código, auditoría de cambios, validar bugs, regresiones y pruebas).
---

# Adversarial Code Review & Verification Playbook

> Work seamlessly in the user's language (English, Spanish, or mixed Spanglish). Be genuinely skeptical: passing happy-path tests does not prove a change is bug-free.

Use this workflow whenever the user asks to review, audit, or validate an implementation, commit range, pull request, or bug fix.

## 1. Ground the review in the real diff & invariants
- Inspect the exact change set (`git status`, `git diff`, or target commit range) line by line — never review from summaries alone.
- Read repository guardrails first (e.g., `AGENTS.md`, `CLAUDE.md`, contributing/security docs).
- When Arturito is configured for the project and changes touch domain rules, service boundaries, schemas, or migrations, run `route_context` / `trace_impact` once to pull verified rules, 1-hop neighbor rules, and contract pointers.

## 2. Hunt systematically across 6 failure classes
Check every modified file and its immediate callers for:
1. **Logic, state & nil/null safety:** overwritten fallbacks, nil/null dereferences, off-by-one/boundary checks (`>` vs `>=`), swallowed errors, stale cached config/state in long-lived processes.
2. **Security, isolation & fail-closed behavior:** cross-project or cross-tenant leakage, path traversal/symlink escapes, missing authorization/binding checks, unintended mutation paths in read-only surfaces.
3. **Distributed, API & data contracts:** Kafka schema backward compatibility, missing `outbox` on `dual_write`, missing `partition_key` / `idempotency_key` / `dlq`, breaking REST/gRPC payloads, unsafe SQL/Liquibase/MongoDB migrations.
4. **Cross-OS & encoding edge cases:** Windows vs. POSIX paths, case-sensitive path preservation (e.g. `Controllers/`), UTF-8/accented text/Markdown backticks/BOM, file locking during live updates.
5. **UI, CLI & MCP parity:** mismatched JSON field names, missing/renamed CSS classes, broken client/server payloads, drift between CLI and MCP behaviors.
6. **Resource & token efficiency:** redundant repeated lookups, unbounded payloads/loops, cold-start latency in hot paths, violating context/memory budgets.

## 3. Audit test coverage adversarially
- Verify that tests exercise **failure modes, boundaries, stale/drift paths, and cross-component interactions**, not just the happy path.
- Flag any new invariant, security boundary, or bug fix that lacks a targeted regression test.

## 4. Run real verification commands
- Execute the project's actual build, format, lint/static analysis, unit/integration tests, and evaluation suites (e.g., `go mod verify`, `go fmt ./...`, `go vet ./...`, `go test ./...`, eval suites; or `mvn test` / `dotnet test` / `pytest` / `npm test`).
- Report the exact commands run and their real pass/fail output. Never claim verification passed if a check was skipped or could not run (state residual gaps explicitly).

## 5. Present a crisp, prioritized audit report
- List findings in a severity table (**Critical / High / Medium / Low**) with clickable `file:line` references, the concrete failure scenario, and the exact fix needed.
- Keep confirmed bugs clearly separated from optional polish or open questions.
- If no bugs are found, say so directly and summarize what was checked plus any unverified environments (e.g., live broker or race detector unavailable).

## 6. Fix-and-reverify loop (when fixes are requested)
- Fix confirmed Critical, High, and Medium findings first (plus any quick Low defects).
- Add a focused regression test for every fixed bug so it cannot return silently.
- Re-run the full verification suite and confirm a clean diff before committing, updating plugins/binaries, or merging.
