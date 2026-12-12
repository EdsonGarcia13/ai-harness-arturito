# Using Arturito on a project

Arturito has one implementation. Use the CLI for a direct lookup or a script. Use MCP when a coding agent needs the same operations during a task. The agent still plans, writes code, consults relevant public documentation when allowed and runs tests. EmbeddingGemma ranks passages locally. It does not make engineering decisions.

## Choose the scope

| Situation | Recommended approach |
| --- | --- |
| Generic design question or an isolated new component | Work directly from the requirements. Skip retrieval. |
| One developer with an approved local copy of project knowledge | Use one profile per project or domain. An enterprise codebase can fit this workflow. |
| New service that consumes an existing event | Retrieve the exact version and existing delivery rules, then verify them against the schema and tests. |
| Shared sources with different user permissions, revocation or audit requirements | Use a governed integration only after the controls below have been implemented and tested. The current build is local. |

## Try a versioned lookup

Run this synthetic example from the repository root in PowerShell 7 with Go 1.26 or later. It creates a fresh temporary directory outside the checkout. Exact reads need neither Python nor weights.

```powershell
$lab = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
$notes = New-Item -ItemType Directory -Path (Join-Path $lab 'notes') -Force
$profileFile = Join-Path $lab 'orders.json'
"# OrderConfirmed.v1`nProposed. Deduplicate deliveries by eventId." |
    Set-Content (Join-Path $notes.FullName 'Contracts.md')
@{vault='notes';cache=$false} | ConvertTo-Json | Set-Content $profileFile
go run ./cmd/harness ask --profile $profileFile --exact --stats -- OrderConfirmed.v1
go run ./cmd/harness ask --profile $profileFile --exact --stats -- OrderConfirmed.v2
```

Expect one cited proposal for v1 and an empty matches array for v2. Both compute zero vectors. To repeat through MCP, have the client launch `harness mcp --profile <absolute-profile-path>` over stdio. Call `ask_project` with `{"query":"OrderConfirmed.v1","exact":true}`. A missing heading means the version is unverified. Check the authoritative schema before implementing it.

## Maintain useful project memory

1. Choose an approved Markdown folder or Obsidian vault per project. Keep the trusted profile, cache and vault outside Git. A hosted agent may receive excerpts. Confirm the client permits that transfer before connecting it.
2. Give each rule, schema or decision a unique heading. Record its status (proposed, accepted, deployed or retired), scope, exceptions, source path and revision, owner, review date and test. Link to manifests and lockfiles instead of copying entire dependency trees.
3. Configure [source checks](../README.md#keeping-notes-current) for high-impact schemas, build manifests and tests. After a change, review the diff, update the affected note and verify behavior before accepting a new digest. Check untracked dependencies directly.
4. Ask only for a fact that could change the next decision. Prefer an exact heading. For discovery, enable [local semantic search](../README.md#local-retrieval-with-embeddinggemma-2) and ask one narrow question. Expand a truncated passage only if the missing detail matters. Cite the path and heading. Flag contradictions and unsupported claims.
5. Enforce critical rules in code and CI. For a proposed event consumer, test duplicate delivery, replay, out-of-order events and schema compatibility as applicable. A note describing a proposal cannot establish what production does. After review, save only durable decisions and their evidence.

The [repository skill](../.agents/skills/arturito/SKILL.md) describes this workflow for agents. In a different checkout, explicitly configure the authorized profile and make the skill available to that agent. Never assume that it can discover a profile or that the demo catalog represents a real system.

## Measure quality and cost together

Use a held-out set with expected sources, required exceptions and cases where the correct answer is unknown. Include a missing event version, duplicate headings, a stale schema and two projects with conflicting rules. Require zero cross-project evidence and zero silent version substitutions. Test both CLI and MCP after changes.

Compare repeated runs of the same agent with direct file access, CLI and MCP using the same tasks, source material and time limits. Count correct answers, unsupported claims, missed exceptions, calls, latency and total tokens per correct completion, including failed attempts. Measure warm and cold caches separately. A smaller response alone cannot establish a token saving.

## Before sharing a service

The local profile selects a folder. It provides no per-user authorization. Keep the current process local and avoid exposing stdio as a shared endpoint. A shared pilot would need all of the following.

- Authenticate each caller. Enforce source permissions before ranking and again on every detail read. Deny access when permissions cannot be established.
- Partition indexes by tenant and access scope. Propagate changes, deletions and revocations to cached results and previously issued references. Test loss of access during a session.
- Approve model and data locations, encrypt sensitive storage and transport, define retention and offboarding, and audit access without recording note bodies or prompts.
- Start with synthetic data and read-only access. Assign owners, review quality and isolation tests in CI, and verify that disabling the integration restores the ordinary repository workflow.

Adding a database or a graph alone addresses none of these access requirements. Introduce either only for a measured storage, concurrency or dependency-traversal need.
