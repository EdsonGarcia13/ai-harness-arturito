# Arturito Plugin for Antigravity

Bzz-click! This plugin bundles **Arturito** as a single toggleable unit in Antigravity:

- **Live On/Off toggle** in Customizations — turning it off disables all 4 skills and stops the local MCP server immediately (0 idle tokens, 0 background processes).
- **Interactive MCP App UI** — renders Arturito's original mascot card inline when querying `trace_impact`, `recall_reviewed`, `route_context`, or `ask_project`, plus an **Arturito** dashboard in the side pane (`+` menu) and left sidebar.
- **4 Bilingual (EN/ES) Skills** — `arturito`, `sync-to-kafka`, `legacy-characterize`, and `lang-migration`.
- **100% Read-Only MCP** — only local CLI commands (`harness init`, `rule add/refresh`, `sync --accept`) can write or approve digests.

## Switching active project profiles

By default the plugin auto-initializes a starter profile inside `${PLUGIN_DATA}/default.profile.json`. To point the plugin at any isolated project profile (outside Git), either:

1. Write the absolute path to your `.profile.json` into `${PLUGIN_DATA}/active-profile.txt` and refresh the MCP server, or
2. Re-run `scripts/install-antigravity-plugin.ps1 -Profile C:\path\to\my-project.profile.json` (or `.sh`).
