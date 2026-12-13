#!/usr/bin/env bash
set -euo pipefail

# Build Arturito and install its 4 bilingual skills for Codex App, then print the config.toml MCP block.
# Usage:
#   ./scripts/install-codex.sh [/abs/path/to/my-project.profile.json]

PROFILE_PATH="${1:-/abs/path/to/my-project.profile.json}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INSTALL_ROOT="${INSTALL_ROOT:-$HOME/.codex/arturito}"
CODEX_SKILLS="${CODEX_SKILLS:-$HOME/.codex/skills}"

mkdir -p "$INSTALL_ROOT/bin" "$CODEX_SKILLS"

echo "[Arturito] Building harness into $INSTALL_ROOT/bin/harness ..."
(cd "$REPO_ROOT" && go build -o "$INSTALL_ROOT/bin/harness" ./cmd/harness)

for skill in arturito sync-to-kafka legacy-characterize lang-migration; do
  rm -rf "$CODEX_SKILLS/$skill"
  cp -R "$REPO_ROOT/.agents/skills/$skill" "$CODEX_SKILLS/$skill"
done

cat <<EOF

Bzz-click! Installed Arturito binary + 4 skills into $CODEX_SKILLS
Add this block to ~/.codex/config.toml when you want MCP enabled (or omit it for CLI-only mode):

[mcp_servers.arturito]
command = "$INSTALL_ROOT/bin/harness"
args = ["mcp", "--profile", "$PROFILE_PATH"]
EOF
