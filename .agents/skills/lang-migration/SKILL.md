---
name: lang-migration
description: Bilingual (EN/ES) playbook to migrate a legacy service or module to another programming language with behavioral parity, contract/golden tests, and strangler-fig rollout (migrar servicio legacy a otro lenguaje sin regresiones).
---

# Language Migration Playbook

> Work seamlessly in the user's language (English, Spanish, or mixed Spanglish).

Use this workflow when rewriting or porting a legacy service/module to another language (e.g. Java/PHP/.NET/Node -> Go/TypeScript/Java/etc.) without introducing subtle regressions.

## 1. Lock the contract & blast radius
1. Run `trace_impact` on the target service to list all upstream sync callers, downstream dependencies, Kafka topics, and linked rules.
2. Recall all `reviewed` and `observed` rules for the service domain. Any `observed` rule must get a characterization or golden-file test before porting.

## 2. Verify high-risk cross-language parity traps
Check and explicitly test each parity dimension:
- **Numeric precision & rounding:** integer cents/minor units vs. floating point, `BigDecimal`/decimal rounding mode, 32-bit vs. 64-bit integer overflow.
- **Serialization & wire contract:** field casing, omitted vs. `null` vs. empty string/array, unknown-field handling, JSON number vs. string encoding, Avro/Protobuf defaults.
- **Dates, timezones & encoding:** UTC vs. server-local timezone, ISO-8601/RFC 3339 fractional seconds, UTF-8/BOM/collation behavior.
- **Error & HTTP/gRPC status mapping:** exact error codes, retryable vs. non-retryable status codes, timeout defaults.
- **Concurrency & transaction boundaries:** isolation levels, lock ordering, connection pool limits, graceful shutdown/in-flight drain.

## 3. Prove parity with golden/contract tests
- Capture language-agnostic **golden test fixtures** (inputs + expected wire outputs / DB state / Kafka payloads) from the legacy implementation and execute the exact same suite against the new implementation.
- Prefer a **strangler-fig** rollout (endpoint-by-endpoint or consumer-by-consumer with shadow/canary comparison) rather than an untested cutover.

## 4. Update Arturito upon cutover
- Propose updating `topology.json` (`language`, `repo`, `migration_state`), watched source globs, and rule `source`/`test` pointers after human review.
