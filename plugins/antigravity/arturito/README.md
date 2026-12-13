# Arturito Plugin for Antigravity

Bzz-click! This plugin bundles **Arturito** as a single toggleable unit in Antigravity:

- **Live On/Off toggle** in Customizations — turning it off disables all 4 skills and stops the local MCP server immediately (0 idle tokens, 0 background processes).
- **Interactive MCP App UI** — renders Arturito's original mascot card inline when querying `trace_impact`, `recall_reviewed`, `route_context`, or `ask_project`, plus an **Arturito** dashboard in the side pane (`+` menu) and left sidebar.
- **4 Bilingual (EN/ES) Skills** — `arturito`, `sync-to-kafka`, `legacy-characterize`, and `lang-migration`.
- **100% Read-Only MCP** — only local CLI commands (`harness init`, `rule add/refresh`, `sync --accept`) can write or approve digests.

## Switching or creating projects visually

Open the **Arturito** dashboard from the side pane (`+` menu) or left sidebar:

1. See the active project pill right at the top (`PROJECT: <name>`).
2. Switch between isolated projects live from the **Active Project** dropdown (zero MCP restart required).
3. Click **`+ New Project`** to create a fresh isolated project workspace (Core pure-Go or Full Semantic with EmbeddingGemma 2) and automatically select it.
4. Click **`Link Profile`** to add any existing external `.profile.json` file to your switcher.

*(All project switching and creation controls are app-only UI tools hidden from the AI model — the model remains strictly read-only.)*
