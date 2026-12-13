# Local Workflow for Distributed & Legacy Systems

This guide covers using Arturito locally on day-to-day engineering work involving legacy codebases, language migrations, and synchronous-to-event-driven (Kafka) microservice migrations—without requiring Jira, Confluence, Python, or hosted infrastructure.

## 1. Scaffold an isolated project workspace outside Git

Keep each project or domain strictly isolated in its own local folder outside Git checkouts:

```sh
harness init ../my-project-harness --name my-project
```

This creates:
- `my-project.profile.json` (`model: "none"` for zero-Python pure-Go keyword + exact lookups, plus a unique 32-hex `memory` scope)
- `topology.json` (service sync calls + Kafka producer/consumer graph)
- `vault/` (Markdown notes/ADRs/contracts)
- `memory/<scope>/approved/` (SHA-256-verified rules)

## 2. Register repos & auto-detect watches (microservices, Kafka, Liquibase, SQL & MongoDB)

The fastest way to onboard any local repository—whether it's a Kafka microservice, a legacy REST API, a Liquibase/Flyway/Prisma SQL migration repo, or a MongoDB/NoSQL migration repo—is:

```sh
harness repo add ../repos/orders-service --profile ../my-project-harness/my-project.profile.json
harness repo add ../repos/payments-db-liquibase --profile ../my-project-harness/my-project.profile.json
harness repo add ../repos/catalog-mongo-migrations --profile ../my-project-harness/my-project.profile.json
```

Or click **`+ Add Repo`** inside the Antigravity **Arturito** dashboard. Arturito automatically detects the language/stack, Git tracking branch, schema/contract/migration globs (`.avsc`, `.proto`, OpenAPI/Swagger, AsyncAPI, Liquibase changelogs, SQL/Flyway/Prisma migrations, MongoDB/Mongock folders, or REST `controllers/`/`routes/`/`handlers/` fallback), computes the initial `manifest_sha256`, and adds a starter entry to `topology.json`.

You can also edit `my-project.profile.json` directly to customize `repos`, `watches`, and custom domain `aliases` for `route_context`:

```json
{
  "memory": "<generated-32-hex-id>",
  "vault": "vault",
  "model": "none",
  "topology": "topology.json",
  "repos": [
    { "name": "orders", "path": "../repos/orders-service", "branch": "origin/main", "max_age_hours": 72 },
    { "name": "payments", "path": "../repos/payments-service", "branch": "origin/main", "max_age_hours": 72 }
  ],
  "watches": [
    {
      "name": "orders-schemas",
      "repo": "orders",
      "patterns": ["schemas/**/*.avsc", "src/**/kafka/**"],
      "exclude": ["**/*_test.go"]
    }
  ],
  "aliases": {
    "factura": "billing",
    "envio": "shipping"
  }
}
```

Initialize watch manifests and sync state after reviewing the current code:

```sh
harness sync --profile ../my-project-harness/my-project.profile.json --accept
```

## 3. Model sync calls & Kafka contracts in `topology.json`

```json
{
  "services": {
    "orders": {
      "owner": "Checkout",
      "repo": "orders",
      "language": "java",
      "migration_state": "dual_write",
      "sync_calls": [
        {
          "target": "payments",
          "protocol": "http",
          "endpoint": "POST /v1/charge",
          "migration_state": "migrating",
          "replaced_by_event": "OrderPlaced.v1"
        }
      ],
      "produces": [
        {
          "topic": "orders.events.v1",
          "event": "OrderPlaced.v1",
          "schema": "schemas/OrderPlaced.v1.avsc",
          "partition_key": "order_id",
          "outbox": true,
          "delivery": "at_least_once"
        }
      ],
      "rules": ["orders.v1.outbox"],
      "external_refs": ["ADR-12", "TICKET-101"]
    },
    "payments": {
      "owner": "Transactions",
      "repo": "payments",
      "migration_state": "shadow_consume",
      "consumes": [
        {
          "topic": "orders.events.v1",
          "event": "OrderPlaced.v1",
          "consumer_group": "payments-orders-cg",
          "idempotency_key": "event_id",
          "dlq": "payments.orders.dlq",
          "ordering": "per_order_id"
        }
      ]
    }
  }
}
```

Query the full distributed blast radius in one call (via CLI or MCP `trace_impact`):

```sh
harness impact --profile ../my-project-harness/my-project.profile.json orders
harness impact --profile ../my-project-harness/my-project.profile.json OrderPlaced.v1
harness impact --profile ../my-project-harness/my-project.profile.json orders.events.v1
```

## 4. Capture legacy rules (`observed` -> `reviewed`)

When onboarding onto legacy code **without tests yet**, record an `observed` rule (pinned by source SHA-256; signals the AI to write a characterization test before changing behavior):

```sh
harness rule add --profile ../my-project-harness/my-project.profile.json \
  --key orders.v1.outbox \
  --fact "Publish OrderPlaced.v1 only via the transactional outbox table" \
  --source src/orders/outbox.go \
  --repo orders \
  --refs ADR-12,TICKET-101
```

Once a characterization/regression test exists, upgrade it to `reviewed` by supplying `--test` and `--exception`:

```sh
harness rule add --profile ../my-project-harness/my-project.profile.json \
  --key orders.v1.outbox \
  --fact "Publish OrderPlaced.v1 only via the transactional outbox table" \
  --exception "None" \
  --source src/orders/outbox.go \
  --test src/orders/outbox_test.go \
  --repo orders \
  --refs ADR-12,TICKET-101
```

## 5. Daily anti-staleness loop (avoiding outdated context)

Before starting a coding session or after another team merges changes to other microservices:

```sh
# 1. Read-only git fetch across registered repos + check all watches, checks, and rules
harness sync --profile ../my-project-harness/my-project.profile.json --fetch

# 2. Run full pre-flight diagnostics (stale rules, observed rules needing tests, duplicate headings, topology risks)
harness doctor --profile ../my-project-harness/my-project.profile.json
```

If another microservice added a new schema (`OrderCancelled.v1.avsc`) or modified a watched file:
- Project lookups validate tracked sources on demand. Use `harness sync` to inspect pending changes. For automatic warnings, [enable the optional hook](../README.md#optional-prompt-hook) with `--prompt-hook` and configure the host trigger.
- Review the diff, update your notes/topology/rules, and explicitly accept the new state:

```sh
harness rule refresh orders.v1.outbox --profile ../my-project-harness/my-project.profile.json --unchanged
# or if the rule behavior changed:
# harness rule refresh orders.v1.outbox --profile ../my-project-harness/my-project.profile.json --fact "Updated rule wording"
harness sync --profile ../my-project-harness/my-project.profile.json --accept
```

Long-lived `harness mcp --profile ...` sessions automatically detect profile updates on disk—no restart required after accepting reviewed digests.

## 6. Reusable Skills (avoiding repeated prompts)

Connect the repository skills under `.agents/skills/` in Antigravity, Codex, or other compatible agents:
- `arturito`: Scoped evidence retrieval, `trace_impact`, drift handling, and approval flow.
- `sync-to-kafka`: Sync-to-Kafka migration playbook (Outbox, idempotency, partition key, DLQ, phased cutover).
- `legacy-characterize`: Legacy invariant extraction + characterization tests before refactoring.
- `lang-migration`: Language migration parity traps and golden/strangler rollout.

## 7. Local today, Enterprise-ready tomorrow

`internal/review/ports.go` defines four small interfaces (`KnowledgeStore`, `RuleStore`, `TopologyStore`, `DriftChecker`) implemented locally by `*Project` today. Optional `external_refs` fields on rules and topology services keep ticket/ADR traceability ready for a future enterprise edition (Jira, Confluence, Backstage, Kafka Schema Registry, and CI webhooks) without adding server/auth complexity today.
