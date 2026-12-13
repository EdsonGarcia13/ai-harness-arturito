#!/usr/bin/env bash
set -euo pipefail

# Build and install the Arturito Antigravity Plugin (Skills + Read-Only MCP + Mascot MCP App UI).
# Usage:
#   ./scripts/install-antigravity-plugin.sh
#   ./scripts/install-antigravity-plugin.sh /abs/path/to/my-project.profile.json

PROFILE_PATH="${1:-}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PLUGIN_ROOT="${PLUGIN_ROOT:-$HOME/.gemini/config/plugins/arturito}"

mkdir -p "$PLUGIN_ROOT/bin" "$PLUGIN_ROOT/assets" "$PLUGIN_ROOT/skills"

echo "[Arturito] Building harness into $PLUGIN_ROOT/bin ..."
(cd "$REPO_ROOT" && go build -o "$PLUGIN_ROOT/bin/harness" ./cmd/harness)

cp "$REPO_ROOT/plugins/antigravity/arturito/plugin.json" "$PLUGIN_ROOT/plugin.json"
cp "$REPO_ROOT/plugins/antigravity/arturito/README.md" "$PLUGIN_ROOT/README.md"
cp "$REPO_ROOT/docs/assets/arturito-mascot.jpg" "$PLUGIN_ROOT/assets/logo.jpg"

for skill in arturito sync-to-kafka legacy-characterize lang-migration; do
  rm -rf "$PLUGIN_ROOT/skills/$skill"
  cp -R "$REPO_ROOT/.agents/skills/$skill" "$PLUGIN_ROOT/skills/$skill"
done

ABS_PLUGIN_ROOT="$(cd "$PLUGIN_ROOT" && pwd)"
if [[ -n "$PROFILE_PATH" ]]; then
  cat > "$PLUGIN_ROOT/mcp_config.json" <<EOF
{
  "mcpServers": {
    "arturito": {
      "command": "$ABS_PLUGIN_ROOT/bin/harness",
      "args": ["mcp", "--plugin-data", "\${PLUGIN_DATA}"],
      "env": {
        "ARTURITO_PROFILE": "$PROFILE_PATH"
      }
    }
  }
}
EOF
else
  cat > "$PLUGIN_ROOT/mcp_config.json" <<EOF
{
  "mcpServers": {
    "arturito": {
      "command": "$ABS_PLUGIN_ROOT/bin/harness",
      "args": ["mcp", "--plugin-data", "\${PLUGIN_DATA}"]
    }
  }
}
EOF
fi

echo ""
echo "Bzz-click! Installed Arturito Antigravity Plugin at: $PLUGIN_ROOT"
echo "Open Customizations in Antigravity to toggle Arturito On/Off live (no restart needed)."
