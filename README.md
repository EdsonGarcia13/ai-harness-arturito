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

Search counts distinct matching words and returns source documents. The graph walk follows declared dependencies and returns one shortest path to each reachable service. The review and its displayed policy share a [versioned contract](internal/review/data/policy.json) expressed in integer USD cents. Both interfaces reject a build whose embedded policy note disagrees with the contract.

## Try a local Markdown folder

Use a dedicated folder of synthetic UTF-8 Markdown files. It can also be an Obsidian vault. Start with a file called `Payments.md` containing a heading `## Retries` followed by a short note. No Obsidian plugin or cloud service is required.

```powershell
$vault = Read-Host "Path to the demo folder"
if ([string]::IsNullOrWhiteSpace($vault)) { throw "Choose a folder" }
$found = go run ./cmd/harness find "Retries" --vault $vault | ConvertFrom-Json
$found.matches
if ($found.matches.Count) {
    go run ./cmd/harness read $found.matches[0].ref --vault $vault
}
```

With no folder, `find` and `read` use the embedded notes. To enable the two additional MCP tools, launch the server with arguments `mcp --vault <folder>`. Only the operator chooses the root. The model can call `find_notes` with a query and `read_section` with a returned reference. The original `search_knowledge`, `trace_dependencies` and `review_refund` always use the built-in fictional catalog.

Search returns up to five matches with a relative path, heading, revision reference and 140-character preview. Check `more` and `truncated` before drawing conclusions. Read a section in pages of 2,000 characters using `--offset` and the previous `next_offset`. Editing or deleting a file invalidates its old references.

Each request rescans the selected folder. Use small vaults of up to 500 notes, 512 KiB per note and 8 MiB total. The scanner skips dot-prefixed names, symbolic links and directories called Attachments or Adjuntos. It splits simple Markdown headings and leaves wiki links as text. It never follows a link from a note. Notes cannot change the executable policy.

Treat all visible text as potentially shared with the calling client. Local file access does not prevent a hosted assistant from receiving excerpts. Use only data approved for that client.

### Optional local semantic search

For paraphrases or multilingual queries, `harness semantic "change the delivery address" --vault <folder>` uses a one-shot CPU encoder. The MCP server adds `semantic_notes` when started with a vault and both absolute environment paths below. Leave them unset to keep keyword search independent of Python.

- `ARTURITO_PYTHON` points to a trusted Python executable. The demo used Python 3.12 with NumPy 2.3.5, ONNX Runtime 1.23.2 and tokenizers 0.22.1.
- `ARTURITO_MODEL_DIR` points to a trusted folder outside the vault with `tokenizer.json` and `model_quint8_avx2.onnx` from [multilingual MiniLM](https://huggingface.co/sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2/tree/e8f8c211226b894fcb81acc59f3b34ba3efd5f42). Copy the ONNX file from its onnx subfolder. Optional Python dependencies may live in a packages subfolder of this trusted directory.

Each request encodes up to 500 nonempty sections in memory. It uses the filename, heading and opening passage, truncated to 128 tokens, mean pooling and cosine ranking with a provisional 0.30 cutoff. Long sections can miss evidence near the end. The encoder makes no network calls and saves no index. A hosted client still receives tool outputs. Review results before relying on them.

### Single-project retrieval

Keep a trusted file such as `pilot.profile.json` outside the vault and Git checkout. Relative paths resolve from this file. Use a separate private directory per project and synthetic Markdown for testing.

```json
{"vault":"../notes","model":"e5","cache":true}
```

Use the same two absolute environment settings as above. In project mode Python 3.11+ needs SQLite and the packages listed above. Select `minilm` for the previous weights or `e5` for [multilingual E5 Small](https://huggingface.co/intfloat/multilingual-e5-small/tree/614241f622f53c4eeff9890bdc4f31cfecc418b3/onnx). Place the latter's `tokenizer.json` and `model_qint8_avx512_vnni.onnx` under `ARTURITO_MODEL_DIR/e5`. The project encoder verifies model assets by SHA-256. Use a trusted Python environment and model directory.

For a separate experimental profile select `gemma2`. Place `tokenizer.json`, `onnx/model_quantized.onnx` and `onnx/model_quantized.onnx_data` from the [pinned community ONNX export of EmbeddingGemma 2](https://huggingface.co/onnx-community/embeddinggemma-2-ONNX/tree/daa72c51243991dfcaf9f9137d2c573d8f7790c0) together in `ARTURITO_MODEL_DIR/gemma2`. Only text is enabled. This configuration uses search and document prefixes, 768 dimensions and a provisional cosine floor of 0.60. Arturito limits each window to 512 tokens to bound CPU work. Start with a small vault. Cold indexing on a CPU can exceed the timeout well below the window limit. Verify that retrieved text explicitly supports each claim, especially values, versions and identities.

```sh
harness ask --profile /path/to/pilot.profile.json --stats -- "OrderConfirmed.v1"
harness read --profile /path/to/pilot.profile.json --offset 0 REF
harness mcp --profile /path/to/pilot.profile.json
```

Project MCP exposes only `ask_project` and `read_section`. Start a new process to change profiles. Query and passage prefixes are applied for E5. The hybrid ranker combines heading and word matches with normalized cosine scores. Floors of 0.30 for MiniLM and 0.80 for E5 are provisional. Exact terms may qualify passages below the floor. Overlapping windows include the end of long sections. Up to three previews share a 1,600-byte compact JSON budget. Read details in pages of 600 characters using the returned offset. Limits per scan are 500 Markdown files, 512 KiB each, 8 MiB total and 4,096 windows. Cold indexing has a three-minute encoder timeout.

Caching is opt-in. A successful search reconciles the current vault with a SQLite file in `.arturito-cache` beside the profile. Files are partitioned by profile path, vault and model. Stored digests and vectors are sensitive and unencrypted. Queries are encoded separately and never cached. The CLI flag `--stats` reports document windows and newly computed vectors on stderr. With caching disabled SQLite operates in memory. Changes to paths or model can leave old files behind. Retire them according to the project's retention rules. Profile selection limits tool access within one trusted process. It does not isolate other local users or tools. Hosted clients can receive retrieved excerpts.

## Reproduce the offline evaluation

Run `go run ./cmd/eval` at the repository root. The [synthetic cases](cmd/eval/cases.go) use only Go's standard library and the embedded catalog. No model, database, API credentials or network access are needed with a compatible local Go toolchain.

| What changes? | Expected result |
| --- | --- |
| 49,999 or 50,000 cents | Standard review |
| 50,001 cents | Second reviewer required |
| Search for an absent approver record | Empty evidence list |
| Unknown service or invalid amount | Explicit error |

The JSON report lists inputs, observed routes, sources, dependency paths and errors. A mismatch includes the expected result and causes a nonzero exit. Invalid embedded policies stop the run before scoring. The `checkout-v1` baseline covers 13 cases and 14 scripted calls. The tests also launch a real MCP session separately.

- `response_bytes` counts compact JSON bytes for domain responses. Errors use a single `error` field. The measurement excludes CLI indentation and MCP framing.
- `domain_ns` times each Go operation once. It excludes startup and serialization. Timing varies across runs.
- These are scripted checks. They do not score model reasoning, tool selection or token use.

### Change a policy

For an intentional change, review the rule and version in `internal/review/data/policy.json`, then run `go generate ./internal/review` to rebuild the note. Review the diff and independently check the expected decisions in the tests and evaluation cases. Rebuild the CLI and restart any MCP process to load the new files.

To reproduce the failure in a disposable checkout, edit only the words “Above 50,000” in `internal/review/data/policy.md` to “At or above 50,000”. Running `go run ./cmd/eval` should now report a disagreement. Regenerate the note to restore it. A code-only change from `>` to `>=` in the exclusive branch of `requiresSecond` instead fails the `at-limit` case.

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

The host supplies the language model. The default harness uses keyword lookup, a hand-authored service graph and an executable rule. Semantic retrieval is optional. The tests compare CLI and MCP outputs. They do not establish the accuracy of an AI assistant's prose. No customer records, live payments or model credentials are needed.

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
