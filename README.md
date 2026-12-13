# Arturito

[![Go checks](https://github.com/EdsonGarcia13/ai-harness-arturito/actions/workflows/checks.yml/badge.svg)](https://github.com/EdsonGarcia13/ai-harness-arturito/actions/workflows/checks.yml)
[![MIT License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

Arturito helps an AI coding agent answer engineering questions with evidence. The [Arturito skill](.agents/skills/arturito/SKILL.md) selects a tool, checks what came back and tells the agent when the records are insufficient. Try the same operations directly from a Go CLI or through an MCP server.

**What changes when a refund goes from $500.00 to $500.01?** An engineer can ask from a terminal or through an AI assistant. Both interfaces run the same Go code, cite the policy, and show which services are involved.

This portfolio lab uses a fictional checkout system and synthetic records. The demo runs locally without API keys or a database. Project tools read your notes and can optionally write a local vector cache.

**[Use Arturito on a project](docs/usage.md)** for a runnable local example, guidance on when to retrieve evidence and the controls needed before sharing a service.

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

### Local retrieval with EmbeddingGemma 2

All embedding paths use the text component of EmbeddingGemma 2. The Go keyword commands still work without Python. For semantic search, supply these process settings from a trusted environment.

- `ARTURITO_PYTHON` points to an absolute Python 3.11+ executable with SQLite. Tested on Python 3.12 with NumPy 2.3.5, ONNX Runtime 1.23.2 and tokenizers 0.22.1.
- `ARTURITO_MODEL_DIR` points to a trusted absolute directory outside the vault. Put `tokenizer.json`, `onnx/model_quantized.onnx` and `onnx/model_quantized.onnx_data` from the [pinned ONNX export](https://huggingface.co/onnx-community/embeddinggemma-2-ONNX/tree/daa72c51243991dfcaf9f9137d2c573d8f7790c0) together directly under its `gemma2` subdirectory. Dependencies can live under its `packages` subdirectory. The encoder checks asset hashes before inference.

Standalone `harness semantic "delivery address" --vault <folder>` and `semantic_notes` use the same 768-dimensional encoder and overlapping 512-token windows in memory. The standalone API ranks by cosine similarity. Use project mode for a persistent cache, hybrid ranking, scoped references and source checks.

### Single-project retrieval

Create a trusted profile outside the vault and checkout. Relative paths resolve from the profile location. For a new profile the model defaults to `gemma2`. Update old profiles explicitly before using them.

```json
{"vault":"../notes","model":"gemma2","cache":true}
```

```sh
harness index --profile /path/to/pilot.profile.json
harness ask --profile /path/to/pilot.profile.json --exact --stats -- "OrderConfirmed.v1"
harness read --profile /path/to/pilot.profile.json --offset 0 REF
harness mcp --profile /path/to/pilot.profile.json
```

Use stable, unique headings for event IDs, decisions, and business rules. An exact match returns one excerpt without embedding or refreshing the index. Duplicate headings for that query produce an ambiguity error. Other queries combine keyword and vector scores. The cosine floor of 0.60 is provisional and high lexical overlap can also qualify a result. Validate a passage before relying on any value or exception.

Use `--exact` or `ask_project` with `{"query":"OrderConfirmed.v1","exact":true}` to require a unique heading. Matching ignores case and surrounding whitespace. A missing heading returns zero matches and duplicate headings raise an error. This path works without the embedding model. Omit the flag to allow hybrid search when there is no heading match.

Project MCP exposes `ask_project` and `read_section` by default. A profile with [reviewed memory](#reviewed-memory) also exposes `recall_reviewed`, `route_context` and the optional `arturito_prompt` hook handler. Restart to change profiles. Three previews share a 1,600-byte compact JSON budget. Use the returned ref and offset to read a detail page of up to 600 characters. Project scans are limited to 500 Markdown files, 512 KiB each, 8 MiB total and 4,096 nonempty sections or model windows. The encoder timeout is three minutes for queries and 30 minutes for explicit indexing. Split large projects by domain.

Caching is opt-in. `index` needs caching and returns counts only. It can warm the cache before the first question. Each successful index or hybrid search rescans current notes, computes only missing window vectors and prunes unused entries. Queries are never cached. Stats on stderr distinguish exact matches and newly computed vectors. SQLite files in `.arturito-cache` beside the profile are partitioned by profile path, vault and model. They contain sensitive unencrypted digests and vectors. Retire old caches explicitly. A profile does not isolate other local users or tools. Hosted clients can receive retrieved text.

### Fast term search

Use `harness ask --profile /path/to/pilot.profile.json --keywords -- "outbox relay"` or `ask_project` with `{"query":"outbox relay","keywords":true}` for inexpensive discovery. This mode uses the existing Go term scorer, favors heading hits and skips Python and model inference. A profile with `"model":"none"` selects this behavior by default and disables vector indexing. Other profiles still use Gemma for general questions. Encoder failures remain visible. Use `--exact` alone when looking up a specific version. Keyword hits can include other versions.

### Reviewed memory

For an opt-in local profile, the operator sets `memory` to a unique random 32-character lowercase hexadecimal identifier and maintains a trusted directory `memory/<identifier>/approved` beside the profile, outside the vault and Git. The Go API is read-only. Keep draft and rejected records outside both the approved directory and the Markdown vault.

#### Select context for a task

```sh
echo 'Review order retries v1' | harness route --profile /path/to/pilot.profile.json
```

The equivalent MCP call is `route_context` with `{"task":"Review order retries v1"}`. The selector matches a domain and topic against approved key names such as `orders.v1.retry`, using limited English and Spanish aliases. It skips model inference. Keep the task under 32 KiB. A host can use the result to decide what to include.

- `skip` adds no evidence for a self-contained task.
- `preload` supplies up to four reviewed rules within 3,200 bytes of compact JSON. Reuse their exceptions and citations.
- `verify` withholds invalid claims. Check their sources before use.
- `mcp` leaves unresolved questions to scoped discovery. Confirm ambiguous versions before selecting one.

The optional `arturito_prompt` handler accepts a host's `prompt` and `cwd` for a `UserPromptSubmit` hook. Start the local MCP process in the trusted project root. A different working directory suppresses enrichment. Enable this only when the operator approves passing the entire prompt to that server and selected evidence to the host. No hook is installed automatically. Routing is heuristic and can miss constraints. Verify consequential behavior against the code and tests.

#### Look up reviewed keys

```sh
harness recall --profile /path/to/pilot.profile.json -- 'orders.*'
harness recall --profile /path/to/pilot.profile.json --after orders.v1.retry -- 'orders.*'
harness recall --profile /path/to/pilot.profile.json -- 'orders.v1.retry,orders.v1.replay'
```

The corresponding MCP input is `{"keys":"orders.v1.retry,orders.v1.replay"}`. A prefix returns up to 12 names only. If `more` is true, pass the returned `next_after` as `--after` or the MCP field `after` with the same prefix. Exact lookup checks up to six keys without an encoder. Each trusted `<key>.json` contains the matching `scope` and `key`, a concise `fact`, its `exception`, an RFC 3339 `reviewed` timestamp, and distinct `source` and `test` objects. Each object uses a repository-relative display `name`, absolute `file` and reviewed `sha256`. These files are local operator state. Restrict write access to the operator.

Only `reviewed` results return claims. A missing record, invalid record or changed input returns `missing`, `unverified` or `stale` respectively. Project-wide source check errors block the request. A matching digest confirms the reviewed file bytes. Check that the cited test passes, the rule applies and the implementation is deployed before claiming those outcomes.

### Keeping notes current

Optionally add `checks` to a trusted profile. Each item contains a unique `name`, a `file` path to a reviewed local file, and its full hexadecimal `sha256`. Use at most 24 regular files of up to 4 MiB each. Select high-impact inputs such as event schemas, manifests and contract tests. Only the profile can select these files. Their contents are hashed locally and never sent to the encoder.

If any tracked file changes or becomes unavailable, project searches, reads and indexing stop with the corresponding label. Review the change, correct the affected note, run the relevant tests, then update the digest and restart MCP. Never refresh fingerprints automatically. Untracked changes still require review. These checks detect byte changes and do not prove the notes are complete or correct. Standalone vault commands bypass profile checks, so use the project interface for scoped work.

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
