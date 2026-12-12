# Arturito

[![Go checks](https://github.com/EdsonGarcia13/ai-harness-arturito/actions/workflows/checks.yml/badge.svg)](https://github.com/EdsonGarcia13/ai-harness-arturito/actions/workflows/checks.yml)
[![MIT License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

Arturito helps an AI coding agent answer engineering questions with evidence. The [Arturito skill](.agents/skills/arturito/SKILL.md) selects a tool, checks what came back and tells the agent when the records are insufficient. Try the same operations directly from a Go CLI or through an MCP server.

**What changes when a refund goes from $500.00 to $500.01?** An engineer can ask from a terminal or through an AI assistant. Both interfaces run the same Go code, cite the policy, and show which services are involved.

This portfolio lab uses a fictional checkout system and synthetic records. It runs locally without API keys or a database. All tools are read-only.

## Try the one-cent test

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
    C[AI client] --> S[Arturito skill]
    S --> D[MCP over stdio]
    S --> B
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

## Ask Arturito

Open this checkout in a coding agent that supports repository skills under `.agents/skills`. In Codex, try the following prompt with the project open.

> $arturito Review a USD 500.01 refund, name the affected service owners and explain how to retry safely. Who approved it? Cite your evidence.

The agent can use the CLI from the checkout. To use MCP instead, connect the binary as described below. In clients without skill discovery, give the agent the [review instructions](.agents/skills/arturito/SKILL.md) directly.

### What to look for

The review tool returns the route and the dependency paths together. A second lookup for `idempotency` supplies the retry rule. The agent can identify a required second reviewer, but there is no record of who approved a refund. This distinction is the point of the demo.

## Connect over MCP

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

## Scope

The host supplies the language model. The harness uses keyword lookup, a hand-authored service graph and an executable rule. The tests compare CLI and MCP outputs. They do not establish the accuracy of an AI assistant's prose. No customer records, live payments, embeddings or model credentials are needed.

## Contributing

To propose a change, [fork Arturito](https://github.com/EdsonGarcia13/ai-harness-arturito/fork), create a branch in your fork and run the checks below. Use synthetic data in examples and tests.

```sh
go mod verify
go vet ./...
go test -v ./...
```

Open a pull request against `main` with a reproducible example and tests for the behavior you changed. GitHub Actions runs checks on pushes and pull requests.

## License

Arturito is available under the [MIT License](LICENSE). You can use, modify and distribute it, including commercially, without creating a fork. Include the copyright and permission notices in all copies or substantial portions of the software.
