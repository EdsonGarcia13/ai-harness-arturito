---
name: code-review
description: Bilingual (EN/ES) Staff-level adversarial code review and verification playbook to audit diffs, Big-O/N+1 complexity, concurrency/locks, partial-failure rollbacks, security/isolation gaps, distributed contract drift, and missing edge-case tests before merging (revisión de código, auditoría nivel staff, validar bugs, complejidad Big-O, concurrencia, regresiones y pruebas).
---

# Staff-Level Adversarial Code Review & Verification Playbook

> Work seamlessly in the user's language (English, Spanish, or mixed Spanglish). Be genuinely skeptical: passing happy-path tests does not prove a change is production-safe. Never report a bug without reading the actual code and callers/callees first.

Use this workflow whenever the user asks to review, audit, or validate an implementation, commit range, pull request, or bug fix.

## 1. Ground the review in the real diff & invariants
- Inspect **every modified file** in the exact change set (`git status`, `git diff`, or target commit range) line by line — never review from summaries alone, and never skip small fallback/glue files you authored yourself (avoid self-author bias).
- Read repository guardrails first (e.g., `AGENTS.md`, `CLAUDE.md`, security/architecture docs).
- When Arturito is configured for the project and changes touch domain rules, service boundaries, schemas, or migrations, run `route_context` / `trace_impact` once to pull verified rules, 1-hop neighbor rules, and contract pointers.

## 2. Hunt systematically across 8 Staff-level failure classes
Check every modified file and its immediate callers/callees for:
1. **Logic, state & nil/null safety:** overwritten fallbacks, nil/null dereferences, off-by-one/boundary checks (`>` vs `>=`), swallowed errors, stale cached config/state in long-lived processes.
2. **Algorithmic complexity (Big-O) & hot-path efficiency:** nested `O(n²)` loops replaceable by `O(n)` maps/sets, **N+1** DB/HTTP/Kafka/disk-stat calls inside loops, unbounded memory loading instead of streaming/limits/pagination, regexes compiled inside loops or vulnerable to catastrophic backtracking (ReDoS), redundant context/token bloat.
3. **Concurrency, locks & resource leaks:** holding locks across slow I/O, network calls, or subprocesses (lock contention / timeouts), inconsistent lock ordering (deadlocks), race conditions, non-atomic writes (`truncate+write`) under concurrent readers, leaked file handles/connections/HTTP bodies/goroutines, missing `ctx` cancellation or timeouts. **TOCTOU & freshness check:** whenever a read and a write are separated across a transaction or lock boundary, ask *"What happens if another process modifies or deletes what I read before I commit?"*, reproduce that interleaving, and assert the **persisted state** (not only the success return value). **Validate that source data remains current before persisting derived state or returning evidence, especially after long-running operations.**
4. **Partial failures, rollbacks, state migration & zero-downtime deployability:** multi-step mutations that leave corrupt half-updated state when step 2 of 3 fails (verify backup/rollback or atomic commit, and confirm recovery backups are preserved if rollback itself fails); **legacy fallback / state migration order-of-operations** (verify state is validated/opened *before* persisting the migrated pointer/config — force a validation failure, fix the upstream source, restart, and verify clean recovery; also trace restart + concurrent edits to the legacy source by another actor); rolling-deploy / expand-contract compatibility (old + new code running concurrently against updated SQL/Liquibase/Avro/API schemas); unbounded retries without backoff/jitter (retry storms).
5. **Security, isolation & fail-closed behavior:** cross-project or cross-tenant leakage, path traversal/symlink escapes, missing authorization/binding checks, unintended mutation paths in read-only surfaces, logging secrets/tokens/PII.
6. **Distributed, API & data contracts:** Kafka schema backward compatibility, missing `outbox` on `dual_write`, missing `partition_key` / `idempotency_key` / `dlq`, breaking REST/gRPC payloads, unsafe SQL/Liquibase/MongoDB migrations.
7. **Cross-OS & encoding edge cases:** Windows vs. POSIX paths, case-sensitive path preservation (e.g. `Controllers/`), UTF-8/accented text/Markdown backticks/BOM/mojibake, file/directory locking during live updates.
8. **UI, CLI & MCP parity + Staff judgment:** mismatched JSON fields, missing CSS classes, flag/installer inconsistencies across hosts, premature over-engineering or unnecessary dependencies.

## 3. Audit test coverage adversarially
- Verify that tests exercise **failure modes, boundaries, concurrency, rollback, stale/drift paths, and cross-component interactions**, not just the happy path.
- Flag any new invariant, security boundary, or bug fix that lacks a targeted regression test.

## 4. Run real verification commands
- Execute the project's actual build, format, lint/static analysis, unit/integration/race tests, and evaluation suites (e.g., `go mod verify`, `go fmt ./...`, `go vet ./...`, `go test ./...`, eval suites; or `mvn test` / `dotnet test` / `pytest` / `npm test`).
- Report the exact commands run and their real pass/fail output. Never claim verification passed if a check was skipped or could not run (state residual gaps explicitly).

## 5. Present a crisp, prioritized audit report
- List findings in a severity table (**Critical / High / Medium / Low**) with clickable `file:line` references, the concrete reproduced or proven failure scenario, and the exact fix needed.
- Strictly separate **production blockers** (`Critical`/`High`) from **medium defects** and **optional polish/nits** (`Low`).
- If no bugs are found, say so directly and summarize what was checked plus any unverified environments (e.g., live broker or race detector unavailable).

## 6. Fix-and-reverify loop (when fixes are requested)
- Fix confirmed Critical, High, and Medium findings first (plus any quick Low defects).
- Add a focused regression test for every fixed bug so it cannot return silently.
- Re-run the full verification suite and confirm a clean diff before committing, updating plugins/binaries, or merging.
