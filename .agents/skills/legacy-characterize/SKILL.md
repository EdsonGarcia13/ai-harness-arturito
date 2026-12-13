---
name: legacy-characterize
description: Bilingual (EN/ES) playbook to safely onboard onto undocumented legacy modules, extract hidden business invariants, write characterization tests, and record rules in Arturito (analizar código legacy, evitar regresiones y pruebas de caracterización).
---

# Legacy Characterization Playbook

> Work seamlessly in the user's language (English, Spanish, or mixed Spanglish).

Use this workflow when entering an unfamiliar or fragile legacy service where undocumented rules could easily cause regressions.

## 1. Check existing project memory first
- Query `route_context` / `recall_reviewed` (or `harness impact` for service boundaries) so you do not rediscover already-verified rules.
- Treat any `stale` rule as unverified until you inspect the current source code.

## 2. Extract implicit legacy invariants
Read the target module and its callers/persistence layer, specifically hunting for:
- **Boundary conditions & precision:** inclusive vs. exclusive thresholds (`>` vs `>=`), integer cents vs. floats, rounding modes, currency/locale assumptions.
- **Hidden side effects:** DB triggers, shared tables written by multiple services, implicit state transitions, audit rows, external webhooks.
- **Error & retry semantics:** swallowed exceptions, status codes relied on by callers, partial-failure behavior, idempotency assumptions.
- **Silent exceptions / special cases:** country/tenant overrides, legacy flag branches, null vs. empty handling, date/timezone conversions.

## 3. Separate observed behavior from desired behavior
- Never "fix" a weird legacy quirk accidentally while refactoring unless the requirement explicitly asks to change it.
- Write **characterization tests** that pin the current production behavior (happy path + boundaries + special cases) *before* modifying logic.

## 4. Propose Arturito memory records
- If a rule is discovered during analysis and does **not** have a test yet, propose recording it as an `observed` rule (`harness rule add` without `--test`) so future sessions know it exists and still needs a test.
- Once the characterization test passes, propose promoting it to a `reviewed` rule with `--source` and `--test` pinned by SHA-256.
