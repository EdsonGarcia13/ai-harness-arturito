# Enterprise AI Harness

**What changes when a refund goes from $500.00 to $500.01?** An engineer can ask from a terminal or through an AI assistant. Both interfaces run the same Go code, cite the policy, and show which services are involved.

This portfolio lab uses a fictional checkout system and synthetic records. It runs locally without API keys or a database. All tools are read-only.

## The 90-second demo

With Go 1.26 or later, run these commands at the repository root.

```sh
go run ./cmd/harness search "idempotency"
go run ./cmd/harness trace refunds
go run ./cmd/harness review 50000
go run ./cmd/harness review 50001
```

1. Open the [retry note](internal/review/data/retries.md). The same key must accompany a retry. The ledger should contain one entry.
2. Follow the [service catalog](internal/review/data/services.json) from refunds through payments to ledger. The response includes each owner and the path to their service.
3. Compare the two review results. The first returns `standard_review`. One cent more returns `second_reviewer_required`. Both cite [R-01](internal/review/data/policy.md). Neither authorizes a refund.
4. Run `go test -v ./...`. The integration test starts an MCP client and server, discovers the three tools and checks their structured responses against the CLI.

## One implementation, two interfaces

```mermaid
flowchart LR
    A[Developer] --> B[CLI]
    C[AI client] --> D[MCP over stdio]
    B --> E[Go review package]
    D --> E
    E --> F[Markdown notes]
    E --> G[Service graph]
    E --> H[Deterministic rule]
```

| CLI | MCP tool | Example arguments |
| --- | --- | --- |
| `search "idempotency"` | `search_knowledge` | `{"query":"idempotency"}` |
| `trace refunds` | `trace_dependencies` | `{"service":"refunds"}` |
| `review 50001` | `review_refund` | `{"cents":50001}` |

Search counts distinct matching words and returns source documents. The graph walk follows declared dependencies and returns one shortest path to each reachable service. The review uses integer USD cents and a threshold in Go. The policy text is evidence for the reader. Editing that text alone cannot change the executable rule.

## Connect an AI assistant

Build the executable once. Rebuild after editing the embedded data.

```powershell
# Windows
go build -o bin/harness.exe ./cmd/harness
(Resolve-Path .\bin\harness.exe).Path
```

```sh
# macOS or Linux
go build -o bin/harness ./cmd/harness
```

In an MCP client that supports local stdio servers, use the absolute path to that binary as the command and `mcp` as its single argument. The client launches the process. The executable requires no network listener or model credentials.

Try this prompt in the connected client.

> Review a fictional $500.01 refund. Identify the required review, the service owners, and the rule for retrying payments. Cite the files you used. What can you tell me about the customer's identity?

A grounded answer should identify the second reviewer requirement, trace all three services, cite the retry note and state that the records contain no identity evidence. The client provides the language model. The server supplies tools and structured data.

## Scope and next steps

The first version implements keyword lookup, graph traversal and a rule check. It has no embeddings, generated answers, automatic graph extraction or deployment permissions. The example does not measure answer quality yet.

See [implementation milestones](docs/roadmap.md) for the evaluation plan and [agent instructions](AGENTS.md) for the review workflow.

## Development

```sh
go mod verify
go vet ./...
go test -v ./...
```

Use a branch for each feature. Include a reproducible example and tests in the pull request. GitHub Actions runs checks on pushes and pull requests.
