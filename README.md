<div align="center">

<img src="docs/assets/arturito-hero.jpg" alt="Arturito — Local Plug-In Engineering Bot for Legacy & Distributed Systems" width="100%" />

# Arturito

**Your local plug-in engineering bot for legacy codebases & distributed microservices.**  
*SHA-256-verified rules, Kafka blast-radius tracing, glob schema watches, and drift-proof memory for AI coding agents.*

[![Go checks](https://github.com/EdsonGarcia13/ai-harness-arturito/actions/workflows/checks.yml/badge.svg)](https://github.com/EdsonGarcia13/ai-harness-arturito/actions/workflows/checks.yml)
[![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![MCP Ready](https://img.shields.io/badge/MCP-stdio%20read--only-F59E0B)](cmd/harness/mcp.go)
[![Local-First](https://img.shields.io/badge/mode-local--first%20%7C%20zero--cloud-14B8A6)](docs/distributed-workflow.md)
[![MIT License](https://img.shields.io/badge/license-MIT-22C55E.svg)](LICENSE)

[Preview](#-quick-preview) · [Why Arturito](#-why-arturito) · [How It Works](#-how-it-works) · [Drift Protection](#-how-arturito-prevents-stale-context) · [Installation](#-installation) · [5-Min Quickstart](#-5-minute-quickstart) · [CLI vs MCP](#-cli-first-vs-mcp-saving-tokens) · [Playbooks](#-reusable-migration-playbooks) · [Offline Demo](#-try-the-offline-one-cent-demo)

</div>

---

<table>
<tr>
<td width="110" align="center" valign="middle">
<img src="docs/assets/arturito-mascot.jpg" alt="Arturito Plug-In Bot" width="88" />
</td>
<td valign="middle">
<strong>Bzz-click! Meet Arturito.</strong><br/>
Arturito is a compact, local-first plug-in harness built in Go. Plug it into <strong>Antigravity</strong>, <strong>Codex</strong>, or any MCP/CLI coding agent so it stops guessing legacy business rules, stops re-reading 5 microservice repos every session, and stops breaking Kafka consumers with stale context.
</td>
</tr>
</table>

---

## 🎬 Quick Preview

<div align="center">
  <img src="docs/assets/arturito-preview.gif" alt="Arturito 20-Second Reels Preview: Auto-Discovery, Token Savings, 1-Call Kafka Blast Radius, 1-Hop Neighbor Rules & SHA-256 Drift Guard" width="100%" />
  <br/>
  <sub><em>20-second loop: Repo Auto-Discovery (Kafka · Avro · Liquibase · MongoDB · REST) → Smart Preload (−80% repeated tokens) → 1-Call Blast Radius + 1-Hop Neighbor Rules + Vault Contract Refs → SHA-256 Drift Halt.</em></sub>
</div>

<details>
<summary><strong>📱 Vertical 9:16 Happy-Path Walkthrough (Create Project → Register Repos → Ship Safely) + MP4 Download</strong></summary>
<br/>
<div align="center">
  <img src="docs/assets/arturito-reel-vertical.gif" alt="Arturito 9:16 Vertical Walkthrough: New Project, Add Repos, Happy-Path Prompt, Blast Radius & Verified Ship" width="360" />
  <br/>
  <sub><em>Download the H.264 MP4 for Reels / Shorts / LinkedIn: <a href="docs/assets/arturito-reel-vertical.mp4">docs/assets/arturito-reel-vertical.mp4</a></em></sub>
</div>
</details>

---

## ⚡ Why Arturito?

Built-in AI agent memory stores prose that silently rots as code changes. Arturito verifies every rule and contract against **real files on disk** before handing it to your AI agent.

| Pain Point on Legacy & Distributed Projects | Without Arturito | With Arturito |
| --- | --- | --- |
| **Stale AI memory** | Agent confidently applies a 3-week-old rule and ships a regression. | Every rule pins `source` + `test` **SHA-256 digests** — changed code flips to `stale` automatically. |
| **Multi-repo Kafka migrations** | Agent burns 20+ grep/read calls and still misses consumers in other repos. | **1 call** to `trace_impact` maps upstream sync callers, Kafka producers/consumers, 1-hop neighbor rules, exact vault contract refs & EDA warnings. |
| **New schemas added by other teams** | Single-file notes never notice `OrderCancelled.v2.avsc` appeared. | **Glob `watches`** hash entire schema/consumer folders (`added`, `modified`, `removed`) + `sync --fetch` checks remote git drift. |
| **Silent version mix-ups** | Vector search blurs `OrderConfirmed.v1` into `v2`. | `exact: true` & version-aware routing refuse silent version substitution. |
| **Repeating the same prompts** | Copy-pasting migration & review checklists across repos and tickets. | Portable [Skills](.agents/skills/) (`arturito`, `code-review`, `sync-to-kafka`, `legacy-characterize`, `lang-migration`) travel across agents. |
| **Wasted tokens on trivial edits** | Always-on context dumps bloat every turn. | Reuse verified evidence and query the CLI for missing facts. Prompt hooks are off by default. |

---

## 🧠 How It Works

**One Go implementation, two interfaces** — the CLI and read-only MCP server run the exact same operations over isolated, per-project local workspaces.

```mermaid
flowchart LR
    subgraph Agents["AI Coding Agents"]
        A1["Antigravity / Codex / Claude"]
        A2["Reusable Playbooks\n(.agents/skills/*)"]
        A3["Optional prompt hook\n(--prompt-hook)"]
        A1 --> A2
        A1 --> A3
    end

    subgraph Core["Arturito Local Go Binary"]
        B1["Read-Only MCP\n(stdio)"]
        B2["CLI + Operator Tools\n(init · sync · rule · doctor)"]
        B3["Go Review Engine\n(route · recall · impact · ask)"]
        B1 --> B3
        B2 --> B3
    end

    subgraph Brain["Isolated Project Workspace (Outside Git)"]
        C1["topology.json\nSync + Kafka Graph"]
        C2["approved/*.json\nSHA-256 Rules\n(reviewed / observed)"]
        C3["checks & watches\nFile + Glob Digests"]
        C4["Markdown Vault\nExact · Keyword · Optional Gemma2"]
    end

    A2 -->|"CLI or MCP"| B1
    A2 -->|"Zero-schema CLI"| B2
    A3 -->|"Preload / Skip / Drift Alert"| B1
    B3 --> C1
    B3 --> C2
    B3 --> C3
    B3 --> C4

    classDef agent fill:#1e293b,stroke:#38bdf8,color:#f8fafc,stroke-width:1.5px;
    classDef core fill:#134e4a,stroke:#2dd4bf,color:#f0fdfa,stroke-width:1.5px;
    classDef data fill:#1c1917,stroke:#f59e0b,color:#fef3c7,stroke-width:1.5px;
    class A1,A2,A3 agent;
    class B1,B2,B3 core;
    class C1,C2,C3,C4 data;
```

---

## 🛡️ How Arturito Prevents Stale Context

When another microservice team modifies a contract or adds a brand-new Kafka schema, Arturito **halts stale lookups automatically** and tells you exactly what changed:

```mermaid
flowchart LR
    D1["1. Other Service Changes\nNew schema OrderCancelled.v1.avsc\nor edited business logic"]
    D2["2. Automatic Detection\nGlob watch / SHA-256 check /\nharness sync --fetch"]
    D3["3. Hard Guardrail\nMCP & hook stop stale preload\nand name the exact changed files"]
    D4["4. Human Review\nInspect diff & run tests\n(never auto-refreshed)"]
    D5["5. Operator Accept\nharness rule refresh KEY --unchanged | --fact ...\nharness sync --accept\n(MCP hot-reloads)"]

    D1 --> D2 --> D3 --> D4 --> D5

    classDef warn fill:#451a03,stroke:#f59e0b,color:#fef3c7,stroke-width:1.5px;
    classDef stop fill:#450a0a,stroke:#f87171,color:#fee2e2,stroke-width:1.5px;
    classDef ok fill:#064e3b,stroke:#34d399,color:#ecfdf5,stroke-width:1.5px;
    class D1,D2 warn;
    class D3 stop;
    class D4,D5 ok;
```

> [!IMPORTANT]
> **MCP is strictly read-only.** AI agents can query rules, trace Kafka blast radius, and propose rule drafts — only the human operator can write or refresh hashes via local CLI commands (`init`, `rule add`, `rule refresh`, `sync --accept`).

---

## 📦 Installation

Installers preserve unrelated skills and locally modified copies. They only replace a skill when its contents still match the installer’s `.arturito-sha256` marker. Older installations without a marker are preserved too. Review any skipped directory and move it aside if you want the bundled version.

When switching projects, refresh open dashboard cards before editing repositories. Changing a profile’s vault requires reopening the project or restarting MCP. Unregistering a checkout retains its service and Kafka connections in the topology.

Choose **Core Install** (1 minute, pure Go — zero Python or model downloads) or **Full Install** (adds local bilingual semantic search with EmbeddingGemma 2 + built-in SQLite vector cache for large architecture vaults).

| Component | Core Install | Full Install | Purpose |
| --- | :---: | :---: | --- |
| **Go 1.26+** | Required | Required | Builds the `harness` binary (`exact`, `keywords`, `route`, `recall`, `impact`, `sync`, `doctor`, `mcp`) |
| **Git** | Recommended | Recommended | Enables `harness sync --fetch` multi-repo remote drift checks |
| **Python 3.11+ & EmbeddingGemma 2** | — | Required | Local bilingual semantic search (`"model": "gemma2"`) with SHA-256-verified ONNX weights |
| **SQLite** | — | Built into Python | No separate SQLite install needed — Python's `sqlite3` handles the local vector cache automatically |
| **Obsidian** | Optional | Optional | Friendly UI for browsing/editing `vault/` Markdown files (**no plugin required**; VS Code or any editor works too) |

### 1. Core Install (Pure Go — Fast Start)

```powershell
# Windows (PowerShell)
git clone https://github.com/EdsonGarcia13/ai-harness-arturito.git
cd ai-harness-arturito
go build -o bin/harness.exe ./cmd/harness
.\bin\harness.exe about
```
```sh
# macOS / Linux
git clone https://github.com/EdsonGarcia13/ai-harness-arturito.git
cd ai-harness-arturito
go build -o bin/harness ./cmd/harness
./bin/harness about
```

Or install globally into `$GOPATH/bin`:
```sh
go install github.com/EdsonGarcia13/ai-harness-arturito/cmd/harness@latest
```

### Share a project between local hosts

Point both MCP configurations at the same private, local directory with `harness mcp --plugin-data <library>`. Set `ARTURITO_HOST` to `codex` in one and `antigravity` in the other. Leave `ARTURITO_PROFILE` unset for the project switcher. Both hosts need the same Python runtime and verified model. Keep the library outside checkouts and synced vaults. Only share it across hosts authorized for the same work.

Create a project once, then select it in the other dashboard. Use **Link Profile** for an existing project. Each host remembers its own selection. Shared profiles use the same vault, approved memory and per-project SQLite cache. Refresh old dashboard cards before editing. Keep different organizations and codebases in separate projects.

**Add Repo** in a cached Gemma project enables `"extract": true` on that registration. Existing registrations remain unchanged until you add that field to the desired repo entry. Core projects retain the original workflow. The dashboard preselects semantic search when local model paths are configured.

- Discovery extracts selected names from npm, Maven, Gradle and Go manifests, Compose services, OpenAPI paths, AsyncAPI channels, Kafka hints, Avro records and fields, Protobuf declarations, Prisma models and SQL migrations. This is a bounded heuristic scan. It skips hidden and build directories, nested Git checkouts, links and files over 256 KiB. Simple YAML mappings are supported. Complex syntax and computed values can be missed.
- Search returns virtual `repo://` observations with revision references. Check the original file before use. Observations never become exact contract matches, approved rules or generated Markdown. No build scripts run.
- Add, remove, `sync --accept`, `index` and semantic searches update the cache. Changes to watched contracts block reuse until reviewed. Verify changes before accepting them. Unchanged windows reuse vectors and successful indexing evicts removed windows. The index report shows new computations and total windows. On a warning, resolve the cause and retry `index` without repeating the edit.
- No background watcher runs. Lookups rescan candidate files for changes. Limits include 100,000 files visited, 4,096 candidate artifacts, 32 MiB of candidate data and 4,096 total model windows per project. Use smaller roots for large monorepos.

### 2. Full Install (Adds Local Semantic Search with EmbeddingGemma 2)

After the Core Install, run the **one-command setup script** to install the pinned Python packages (`numpy`, `onnxruntime`, `tokenizers`), download and SHA-256-verify the 3 EmbeddingGemma 2 ONNX files, and check Python's built-in `sqlite3`:

```powershell
# Windows (PowerShell) — add -PersistEnv to save ARTURITO_PYTHON & ARTURITO_MODEL_DIR permanently
.\scripts\setup-semantic.ps1 -PersistEnv
```
```sh
# macOS / Linux
chmod +x ./scripts/setup-semantic.sh
./scripts/setup-semantic.sh
```

Then initialize your project with `--semantic` (sets `"model": "gemma2"` and `"cache": true`) and warm the local vector cache:
```sh
./bin/harness init ../my-project-harness --name my-project --semantic
./bin/harness index --profile ../my-project-harness/my-project.profile.json
```

> [!TIP]
> Even in **Full Install** mode (`"model": "gemma2"`), fast lookups (`route`, `recall`, `impact`, `--exact`, `--keywords`) skip the embedding model and run in pure Go in milliseconds — EmbeddingGemma 2 runs for semantic discovery and local indexing.

<details>
<summary><strong>Optional: Using Obsidian with your project vault (no plugin needed)</strong></summary>

1. Install [Obsidian](https://obsidian.md/) (optional — any Markdown editor works identically).
2. Run `harness init ../my-project-harness --name my-project` (add `--semantic` for Full Install).
3. In Obsidian, choose **Open folder as vault** and select `../my-project-harness/vault`.
4. Arturito ignores `.obsidian/`, `Attachments/`, and `Adjuntos/` automatically.

</details>

<details>
<summary><strong>Manual EmbeddingGemma 2 setup (without the script)</strong></summary>

1. Install Python 3.11+ (tested on Python 3.12 with built-in `sqlite3`).
2. Install dependencies into `<ARTURITO_MODEL_DIR>/packages`:
   ```sh
   python -m pip install --target ~/arturito-models/packages numpy==2.3.5 onnxruntime==1.23.2 tokenizers==0.22.1
   ```
3. Download the 3 pinned files from the [EmbeddingGemma 2 ONNX export](https://huggingface.co/onnx-community/embeddinggemma-2-ONNX/tree/daa72c51243991dfcaf9f9137d2c573d8f7790c0) into `<ARTURITO_MODEL_DIR>/gemma2/`: `tokenizer.json`, `model_quantized.onnx`, and `model_quantized.onnx_data`.
4. Set `ARTURITO_PYTHON` (absolute path to Python) and `ARTURITO_MODEL_DIR` (absolute path to the model root).

</details>

### 3. Install Full or Core into Antigravity, Codex App, or Claude Code

Every installer supports **Core mode** (pure Go) or **Full mode** (`-Full` / `--full` — automatically runs `setup-semantic`, downloads & SHA-256-verifies EmbeddingGemma 2, installs Python packages, and wires `ARTURITO_PYTHON` + `ARTURITO_MODEL_DIR` into the MCP config).

#### Antigravity (Plugin with Live On/Off Toggle + Interactive Mascot Dashboard)
Bundles all 5 bilingual skills + read-only MCP + inline mascot cards + side-pane/sidebar project switcher (`+ New Project`, `+ Add Repo`, `Link Profile`):
```powershell
# Windows (PowerShell) — Full install (Go + EmbeddingGemma 2 + SQLite cache + Plugin UI)
.\scripts\install-antigravity-plugin.ps1 -Full
# Core install (pure Go only):
.\scripts\install-antigravity-plugin.ps1
```
```sh
# macOS / Linux — Full install
chmod +x ./scripts/setup-semantic.sh ./scripts/install-antigravity-plugin.sh
./scripts/install-antigravity-plugin.sh --full
```

#### Codex App (Binary + 5 Bilingual Skills + `config.toml` MCP Block)
Installs `harness` and all 5 skills into `~/.codex/skills/` and prints the ready-to-paste `~/.codex/config.toml` block (including `[mcp_servers.arturito.env]` in Full mode):
```powershell
# Windows (PowerShell) — Full install
.\scripts\install-codex.ps1 -Full -Profile "C:\path\to\my-project.profile.json"
```
```sh
# macOS / Linux — Full install
chmod +x ./scripts/setup-semantic.sh ./scripts/install-codex.sh
./scripts/install-codex.sh --full --profile /abs/path/to/my-project.profile.json
```

#### Claude Code (Binary + 5 Bilingual Skills + `claude mcp add`)
Installs `harness` and all 5 skills into `~/.claude/skills/` and registers (with `-RegisterMcp` / `--register-mcp`) or prints the `claude mcp add --scope user arturito ...` command (inspect/toggle anytime with `/mcp`):
```powershell
# Windows (PowerShell) — Full install & register MCP
.\scripts\install-claude-code.ps1 -Full -Profile "C:\path\to\my-project.profile.json" -RegisterMcp
```
```sh
# macOS / Linux — Full install & register MCP
chmod +x ./scripts/setup-semantic.sh ./scripts/install-claude-code.sh
./scripts/install-claude-code.sh --full --profile /abs/path/to/my-project.profile.json --register-mcp
```

> [!TIP]
> You can share the **exact same local `.profile.json`** (and its `topology.json`, `vault/`, and `approved/` rules) across Antigravity, Codex App, and Claude Code simultaneously.

---

## 🚀 5-Minute Quickstart

### 1. Scaffold an isolated project workspace (outside Git)
```sh
./bin/harness init ../my-project-harness --name my-project
```
This creates `my-project.profile.json` (`"model": "none"`), `topology.json`, `vault/`, and `memory/<scope>/approved/`.

### 2. Register your microservice repos & schema watches
Add `repos`, `watches`, and custom domain `aliases` to `my-project.profile.json`, then capture the baseline:
```sh
./bin/harness sync --profile ../my-project-harness/my-project.profile.json --accept
```

### 3. Capture legacy rules & trace Kafka blast radius
```sh
# Record a legacy rule before a test exists (status = "observed", flags needs_test=true)
./bin/harness rule add --profile ../my-project-harness/my-project.profile.json \
  --key orders.v1.outbox \
  --fact "Publish OrderPlaced.v1 only through the transactional outbox table" \
  --source src/orders/outbox.go \
  --repo orders \
  --refs ADR-12,TICKET-101

# Trace upstream sync callers, Kafka consumers, DLQ/idempotency gaps, and linked rules in 1 call
./bin/harness impact --profile ../my-project-harness/my-project.profile.json OrderPlaced.v1

# Run a full pre-flight health check before starting an AI coding session
./bin/harness doctor --profile ../my-project-harness/my-project.profile.json
```

### 4. Plug into your AI coding agent (CLI-first or MCP)
- **CLI + Skills:** Copy `.agents/skills/` into your workspace and let the agent run `harness` commands in the terminal only when unresolved rules or cross-service dependencies matter — **0 permanent MCP tool-schema tokens** on routine turns.
- **MCP over stdio for on-demand tools.** Configure your MCP client with the following settings.
  - **Command:** absolute path to `bin/harness` (or `bin/harness.exe`)
  - **Args:** `mcp --profile /absolute/path/to/my-project.profile.json`

📖 **Full step-by-step guide:** [docs/distributed-workflow.md](docs/distributed-workflow.md) · [docs/usage.md](docs/usage.md)

---

### Reuse context safely

Start with a short description of the missing project constraint. Use only a registered profile.

```sh
echo 'Check order retries v1' | harness route --compact --profile /path/to/pilot.profile.json
```

A clean match returns a table of reviewed rows with field names, exceptions, citations and review times. An uncertain result keeps the full status for each selected key. Reuse current evidence already in the conversation. Look up missing facts again after context loss. A change to a linked source or test requires verification.

`route` and `route_context` report `topology_status` unless you explicitly skip Arturito. An `available` graph with no matching targets leaves impact unresolved. An `unconfigured` profile can still use reviewed rules. If a configured file is `unavailable` or `invalid`, routing returns `verify`. Check the profile and run `harness doctor --profile <file> --strict` before relying on the graph again.

For Kafka, service, topic and event lookups check both ends of the selected edges. Arturito matches a producer by topic and exact event version together. A producer for another version on a shared topic cannot satisfy that check.

### Optional prompt hook

By default the MCP server neither lists nor accepts calls to `arturito_prompt`. On-demand evidence checks, CLI commands and dashboard features work independently. To opt in, add `--prompt-hook` to the server arguments and restart it.

```sh
harness mcp --profile /path/to/pilot.profile.json --prompt-hook
# For the plugin server
harness mcp --plugin-data /path/to/plugin-data --prompt-hook
```

The flag exposes the tool. The host must also configure a trigger, such as `UserPromptSubmit`, and the operator must trust it if required. When upgrading a host that already calls the hook, add the flag or remove the trigger. To return to on-demand use, remove both and restart the server.

The handler receives `prompt`, `cwd` and optionally `session_id`. Its default output is empty on clean turns. A persistent server can check up to 16 previously matched rule fingerprints per session and profile, including on follow-ups without a topic. It stores no conversation or rule text in this tracker. Explicit opt-outs skip validation. A server restart, profile switch or missing session ID limits continuity. A silent hook cannot establish that the model remembers a fact.

Only hosts that explicitly request `preload: true` receive rule text from the hook. Reuse notices in that mode require both a session ID and an explicit nonnegative `compaction_seq` updated by the host on context loss. Never invent a sequence number. Keep separate conversations and servers for different contracts.

## ⚡ CLI-First vs. MCP (Saving Tokens)

Both interfaces execute the exact same Go code in `internal/review`. Pick the mode that fits your token budget:

| Mode | Token Profile | Best For |
| --- | --- | --- |
| **CLI + Skills only** | No persistent MCP schemas. Tool calls and returned evidence still consume context. | Routine work in a trusted checkout |
| **MCP (`--profile`)** | The optional prompt hook stays silent on clean turns. Explicit lookup tools return evidence. | Structured searches, impact analysis and hosts without shell access |

---

## 🧰 CLI & MCP Reference

### Project Mode (Read-Only for AI Agents)

| Purpose | CLI Command (`--profile <file>`) | MCP Tool |
| --- | --- | --- |
| **Select evidence on demand** | `echo "task" \| harness route --compact --profile <file>` | `route_context` |
| **Distributed sync + Kafka blast radius** | `harness impact <service\|topic\|event>` | `trace_impact` *(when `topology` set)* |
| **Verify approved rules by key / prefix** | `harness recall 'orders.*' [--after KEY]` | `recall_reviewed` |
| **Exact heading or fast keyword lookup** | `harness ask "OrderPlaced.v1" --exact \| --keywords` | `ask_project` |
| **Expand truncated note section** | `harness read REF --offset 0` | `read_section` |

### Operator-Only Local CLI (Never Exposed Over MCP)

| Command | What It Does |
| --- | --- |
| `harness init <dir> --name <id> [--semantic]` | Scaffolds a fresh isolated project profile, vault, topology, and memory scope |
| `harness repo add <path> --profile <file>` | Registers a local repo (microservice, Liquibase/SQL/Prisma, MongoDB, or legacy REST), auto-detects stack & watches, and adds a starter entry to `topology.json` |
| `harness rule add --profile <file> ... [--replace]` | Computes SHA-256 hashes and saves `observed` or `reviewed` rules (refuses silent overwrite/downgrade) |
| `harness rule refresh KEY --unchanged \| --fact ...` | Refreshes SHA-256 digests for one rule after confirming its wording still holds or updating it |
| `harness sync --profile <file> [--fetch] [--accept]` | Checks multi-repo git freshness, `checks`, and glob `watches` (`added`/`modified`/`removed`) |
| `harness doctor --profile <file> [--strict]` | Audits stale/observed rules, drifted watches, duplicate vault headings, topology risks, and stale repos |

---

## 📚 Reusable Migration Playbooks

Drop `.agents/skills/` into Antigravity, Codex, or compatible agents so you never rewrite your engineering guardrails across projects and teams:

| Skill | Use When... |
| --- | --- |
| **[`arturito`](.agents/skills/arturito/SKILL.md)** | Retrieving project rules, tracing `trace_impact`, enforcing drift checks, and proposing rule approvals |
| **[`code-review`](.agents/skills/code-review/SKILL.md)** | Review the diff by risk, trace critical changes line by line, and retest unresolved findings on follow-up reviews |
| **[`sync-to-kafka`](.agents/skills/sync-to-kafka/SKILL.md)** | Migrating sync HTTP/gRPC/DB calls to Kafka (Outbox, schema evolution, partition keys, idempotency, DLQ, phased cutover) |
| **[`legacy-characterize`](.agents/skills/legacy-characterize/SKILL.md)** | Onboarding onto fragile legacy code, pinning hidden invariants with characterization tests before refactoring |
| **[`lang-migration`](.agents/skills/lang-migration/SKILL.md)** | Porting services across languages with numeric/wire/error parity, golden fixtures, and strangler-fig rollout |

To use **code review alone**, copy the [`code-review` folder](.agents/skills/code-review/) into your agent's skills directory. It works without a model download, project index or MCP server. Refresh the copy after pulling updates. If you already use the bundled skill, update that installation instead of adding a second copy.

---

## 🧪 Try the Offline One-Cent Demo

<details>
<summary><strong>Click to expand the built-in synthetic checkout demo & offline evaluation suite</strong></summary>

Arturito includes a self-contained fictional checkout catalog (`internal/review/data/`) to demonstrate deterministic policy enforcement, dependency tracing, and CLI/MCP parity with zero setup:

```sh
go run ./cmd/harness search "idempotency"
go run ./cmd/harness trace refunds
go run ./cmd/harness review 50000   # -> standard_review
go run ./cmd/harness review 50001   # -> second_reviewer_required (cites R-01)
go run ./cmd/eval                   # 13 synthetic scenarios, 14 scripted calls
```

- **Contract/doc drift protection:** `policy.md` is generated from `policy.json` (`go generate ./internal/review`). If prose and executable rule disagree, the binary refuses to start.
- **Standalone Markdown vault mode:** Run `harness find "Retries" --vault <folder>` and `harness read <ref> --vault <folder>` (or `harness mcp --vault <folder>`).
- **MCP demo mode:** Launch `harness mcp` with no `--profile` to expose `search_knowledge`, `trace_dependencies`, and `review_refund`.

</details>

<details>
<summary><strong>Architecture Note: Local Today, Enterprise-Ready Tomorrow</strong></summary>

Arturito stays 100% local and lightweight today while defining clean Go seams in [internal/review/ports.go](internal/review/ports.go) (`KnowledgeStore`, `RuleStore`, `TopologyStore`, `DriftChecker`) plus `external_refs` metadata on rules and services. When an enterprise rollout needs Jira, Confluence, Backstage, Kafka Schema Registry, or caller-level ACLs, adapters plug into those interfaces without rewriting the CLI or MCP layer. See [docs/usage.md](docs/usage.md#before-sharing-a-service) for multi-user governance requirements.

</details>

---

## 🤝 Verification & Contributing

```sh
go mod verify
go vet ./...
go test -v ./...
go run ./cmd/eval
```

Use synthetic fixtures only — keep real proprietary data, tokens, and machine-specific paths out of commits.

Licensed under the [MIT License](LICENSE).
