#!/usr/bin/env bash
set -euo pipefail

# Build and install the Arturito Antigravity Plugin (Skills + Read-Only MCP + Mascot MCP App UI).
# Usage:
#   ./scripts/install-antigravity-plugin.sh
#   ./scripts/install-antigravity-plugin.sh --full
#   ./scripts/install-antigravity-plugin.sh --full --profile /abs/path/to/my-project.profile.json

FULL=0
PROFILE_PATH=""
SHARED_LIBRARY=""
MODEL_DIR="${ARTURITO_MODEL_DIR:-$HOME/.arturito-models}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --full) FULL=1; shift ;;
    --profile) PROFILE_PATH="$2"; shift 2 ;;
    --shared-library) SHARED_LIBRARY="$2"; shift 2 ;;
    --model-dir) MODEL_DIR="$2"; shift 2 ;;
    *) PROFILE_PATH="$1"; shift ;;
  esac
done

if [[ -n "$PROFILE_PATH" && -n "$SHARED_LIBRARY" ]]; then
  echo "Error: cannot combine --profile and --shared-library; omit --profile to use the shared project switcher." >&2
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PLUGIN_ROOT="${PLUGIN_ROOT:-$HOME/.gemini/config/plugins/arturito}"

if [[ "$FULL" -eq 1 ]]; then
  echo "[Arturito] Running Full semantic setup (EmbeddingGemma 2 + Python deps)..."
  "$REPO_ROOT/scripts/setup-semantic.sh" "$MODEL_DIR"
  PY_BIN="${PYTHON:-$(command -v python3 || command -v python)}"
  export ARTURITO_PYTHON="$(cd "$(dirname "$PY_BIN")" && pwd)/$(basename "$PY_BIN")"
  export ARTURITO_MODEL_DIR="$(cd "$MODEL_DIR" && pwd)"
fi

mkdir -p "$PLUGIN_ROOT/bin" "$PLUGIN_ROOT/assets" "$PLUGIN_ROOT/skills"

echo "[Arturito] Building harness into $PLUGIN_ROOT/bin ..."
STAGED_BIN="$PLUGIN_ROOT/bin/.harness.new.$$"
MCP_TMP="$PLUGIN_ROOT/.mcp_config.json.tmp.$$"
trap 'rm -f "$STAGED_BIN" "$MCP_TMP"' EXIT
(cd "$REPO_ROOT" && go build -o "$STAGED_BIN" ./cmd/harness)
chmod +x "$STAGED_BIN"
mv -f "$STAGED_BIN" "$PLUGIN_ROOT/bin/harness"

cp "$REPO_ROOT/plugins/antigravity/arturito/plugin.json" "$PLUGIN_ROOT/plugin.json"
cp "$REPO_ROOT/plugins/antigravity/arturito/README.md" "$PLUGIN_ROOT/README.md"
cp "$REPO_ROOT/docs/assets/arturito-mascot.jpg" "$PLUGIN_ROOT/assets/logo.jpg"

(cd "$REPO_ROOT" && go run ./cmd/installskills "$REPO_ROOT/.agents/skills" "$PLUGIN_ROOT/skills")

ABS_PLUGIN_ROOT="$(cd "$PLUGIN_ROOT" && pwd)"
PLUGIN_DATA_ARG="\${PLUGIN_DATA}"
if [[ -n "$SHARED_LIBRARY" ]]; then
  mkdir -p "$SHARED_LIBRARY"
  PLUGIN_DATA_ARG="$(cd "$SHARED_LIBRARY" && pwd)"
fi
ENV_ENTRIES=()
if [[ -n "$SHARED_LIBRARY" ]]; then
  ENV_ENTRIES+=("\"ARTURITO_HOST\": \"antigravity\"")
fi
if [[ -n "$PROFILE_PATH" ]]; then
  ENV_ENTRIES+=("\"ARTURITO_PROFILE\": \"$PROFILE_PATH\"")
fi
if [[ -n "${ARTURITO_PYTHON:-}" && -n "${ARTURITO_MODEL_DIR:-}" ]]; then
  ENV_ENTRIES+=("\"ARTURITO_PYTHON\": \"$ARTURITO_PYTHON\"")
  ENV_ENTRIES+=("\"ARTURITO_MODEL_DIR\": \"$ARTURITO_MODEL_DIR\"")
fi

if [[ "${#ENV_ENTRIES[@]}" -gt 0 ]]; then
  ENV_JSON="$(IFS=','; echo "${ENV_ENTRIES[*]}")"
  cat > "$MCP_TMP" <<EOF
{
  "mcpServers": {
    "arturito": {
      "command": "$ABS_PLUGIN_ROOT/bin/harness",
      "args": ["mcp", "--plugin-data", "$PLUGIN_DATA_ARG"],
      "env": { $ENV_JSON }
    }
  }
}
EOF
else
  cat > "$MCP_TMP" <<EOF
{
  "mcpServers": {
    "arturito": {
      "command": "$ABS_PLUGIN_ROOT/bin/harness",
      "args": ["mcp", "--plugin-data", "$PLUGIN_DATA_ARG"]
    }
  }
}
EOF
fi
mv -f "$MCP_TMP" "$PLUGIN_ROOT/mcp_config.json"

echo ""
echo "Bzz-click! Installed Arturito Antigravity Plugin at: $PLUGIN_ROOT"
echo "Open Customizations in Antigravity to toggle Arturito On/Off live (no restart needed)."
