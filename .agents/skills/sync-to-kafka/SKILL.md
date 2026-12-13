---
name: sync-to-kafka
description: Bilingual (EN/ES) playbook to migrate legacy synchronous microservice calls (HTTP/gRPC/shared DB) to Event-Driven Architecture with Kafka (migrar microservicios síncronos a arquitectura orientada a eventos, outbox, idempotencia, DLQ y cutover seguro).
---

# Sync-to-Kafka Migration Playbook

> Work seamlessly in the user's language (English, Spanish, or mixed Spanglish).

Use this workflow whenever replacing a synchronous microservice integration with Kafka events, adding a new producer/consumer, or evolving an existing event contract.

## 1. Establish blast radius & current invariants (before editing code)
1. Run `trace_impact` (or `harness impact --profile <file> <service|topic|event>`) to map:
   - All **upstream sync callers** and **downstream sync dependencies**.
   - Existing **producers/consumers**, consumer groups, schemas, and `migration_state`.
   - Linked rules (`reviewed`, `observed`, `stale`) and topology warnings.
2. If any watched schema or rule is `stale` or drifted, inspect the actual source diff first. Do not design against stale assumptions.
3. For any `observed` rule (`needs_test: true`) in the affected path, write a characterization test **before** changing production logic.

## 2. Design against the Event-Driven reliability checklist
Verify and explicitly document every item below before implementing:
- **Atomicity / Dual-Write Safety:** Never write to the DB and call `kafka.send()` in separate non-atomic steps without an explicit **Transactional Outbox** (or CDC) strategy. Flag any `dual_write` producer missing `outbox: true`.
- **Event Contract & Versioning:** Use an explicit versioned event name (e.g. `OrderPlaced.v1`), backward-compatible schema evolution (Avro/Protobuf/JSON Schema), and never silently substitute `v1` for `v2`.
- **Ordering & Partition Key:** Define the exact `partition_key` (e.g. `order_id` or `account_id`) required to preserve causal ordering. Note cross-entity ordering limitations explicitly.
- **Consumer Idempotency:** Every Kafka consumer operates under at-least-once delivery unless proven otherwise. Enforce a durable `idempotency_key` (e.g. `event_id` deduplication table/store or naturally idempotent upsert) and test **duplicate delivery** + **out-of-order delivery** + **replay**.
- **Failure Handling & DLQ:** Define retryable vs. non-retryable (poison-pill) errors, bounded backoff/retries, and a dedicated Dead Letter Queue (`dlq`) topic with original headers and failure reason.
- **Observability & Correlation:** Propagate `event_id`, `correlation_id` / trace context, producer version, and `occurred_at` UTC timestamps.

## 3. Execute a safe phased cutover
Prefer incremental, reversible phases over big-bang rewrites:
1. **`legacy_sync` -> `dual_write`**: Publish events via Outbox while keeping the legacy sync path authoritative.
2. **`shadow_consume`**: Consumer processes events idempotently and compares/logs parity against legacy state without user-visible side effects.
3. **`cutover`**: Switch consumers to authoritative event processing behind a feature flag with a tested rollback switch.
4. **`retired`**: Remove legacy sync calls only after parity metrics, DLQ health, and replay tests pass.

## 4. Test boundaries & propose harness updates
- Add tests covering: duplicate event delivery, out-of-order delivery, poison-pill routing to DLQ, schema serialization/deserialization, and outbox commit/rollback atomicity.
- At task completion, propose concise operator updates for:
  - `topology.json` (new producer/consumer edges, `migration_state`, `partition_key`, `idempotency_key`, `dlq`)
  - Approved rules (`harness rule add` / `harness rule refresh`) and watched schema globs (`harness sync --accept`).
