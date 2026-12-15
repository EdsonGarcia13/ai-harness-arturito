---
name: code-review
description: Review diffs, PRs and fixes in English or Spanish (revisión de código, validar regresiones). Choose depth by risk and recheck prior findings. Works standalone or with Arturito.
---

Use repository evidence first. Only if a missing rule or contract affects the verdict and Arturito is enabled and authorized for this project, use a scoped lookup such as `route_context` or `trace_impact`. Reuse the result. Respect requests to skip retrieval. Never enable a plugin or switch projects for a review.

# Risk-based code review

Review in the user's language. Follow repository instructions and the requested scope. Keep reviews read-only unless fixes are requested. Use isolated fixtures for extra tests.

## Scope and reuse

- Establish the base and target. For local work include staged, unstaged and relevant untracked changes. For a PR use its merge base. Inventory all paths, then inspect every hunk in scope, including tests, configuration and small glue changes. Split large diffs by component and disclose any gaps.
- For a follow-up, verify the last reviewed revision is an ancestor and the earlier findings and scope are available. Inspect the delta since that revision and retest every open finding, including unchanged paths. Rebuild the affected baseline after a rebase, changed assumptions or missing evidence.
- Read each diff once. Open only the surrounding definitions, callers, contracts and tests needed to resolve a question. Reuse verified evidence while its sources remain current. Expand when behavior crosses boundaries or evidence conflicts.

## Choose depth per change

Classify by impact, even for a one-line change. Honor requests for deeper review. Escalate uncertain behavior and follow the highest risk across connected changes.

| Risk | Examples | Verification |
| --- | --- | --- |
| Low | Prose, formatting, purely cosmetic edits | Check meaning, links, examples and relevant formatting. Treat executable instructions and changed defaults by their effect. |
| Medium | Local behavior, refactors, new features | Trace affected callers and failure paths. Check boundaries and run focused tests for changed behavior and adjacent regressions. |
| High | Concurrency, permissions, money, persistence, migrations, shared contracts | Read critical logic and affected dependencies line by line. Trace invariants end to end. Exercise adverse sequences and verify both responses and durable state. |

## Apply relevant checks

- **Correctness** — Check boundaries, nil values, fallbacks, stale state and unintended behavior changes.
- **Performance** — Check complexity, repeated I/O, N+1 queries, resource limits and unnecessary context.
- **Concurrency** — Check cancellation, lock scope and atomicity. Interleave a second actor between read and commit. Try additions, changes and deletions. Verify freshness before persisting derived state and returning evidence, then inspect stored data and retry.
- **Recovery** — Fail a middle step and rollback. Verify backup survival, retries, backoff and recovery after restart. Validate before migrating a pointer. Repair the source, restart and check independent selections.
- **Isolation** — Verify authorization, project boundaries, path handling, read-only operations and sensitive output.
- **Contracts** — Check old and new producers and consumers, schema compatibility, atomic publication, ordering, idempotency and failed delivery.
- **Portability** — Check casing, Unicode, links, junctions and file locks where relevant.
- **Interfaces** — Compare CLI, UI, API and MCP behavior, defaults and error handling. Question unnecessary dependencies.

## Verify and report

Run required project checks at every risk level. Start with the smallest test that can disprove the assumption. Prefer a failing baseline and passing fix. Check for missing regression coverage. Broaden verification for shared changes or unexpected failures. Run the required full suite before recommending a merge.

Keep successful logs compact. Inspect failure details where needed. Lead with confirmed findings by severity, file and line, trigger, impact and smallest fix. Distinguish open risks from proven bugs. For follow-ups mark each prior issue fixed, open or unverified. Include reviewed scope, exact commands and outcomes, skipped checks and residual gaps. If clean, say so briefly.

When asked to fix issues, add regression tests, rerun affected and required checks, and inspect the final diff.
