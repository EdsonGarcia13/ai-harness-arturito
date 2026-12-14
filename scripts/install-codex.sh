#!/usr/bin/env bash
set -euo pipefail

# Build Arturito and install its 5 bilingual skills for Codex App, then print the config.toml MCP block.
# Usage:
#   ./scripts/install-codex.sh
#   ./scripts/install-codex.sh --full --profile /abs/path/to/my-project.profile.json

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

PROFILE_PATH="${PROFILE_PATH:-/abs/path/to/my-project.profile.json}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INSTALL_ROOT="${INSTALL_ROOT:-$HOME/.codex/arturito}"
CODEX_SKILLS="${CODEX_SKILLS:-$HOME/.codex/skills}"

if [[ "$FULL" -eq 1 ]]; then
  echo "[Arturito] Running Full semantic setup (EmbeddingGemma 2 + Python deps)..."
  "$REPO_ROOT/scripts/setup-semantic.sh" "$MODEL_DIR"
  PY_BIN="${PYTHON:-$(command -v python3 || command -v python)}"
  export ARTURITO_PYTHON="$(cd "$(dirname "$PY_BIN")" && pwd)/$(basename "$PY_BIN")"
  export ARTURITO_MODEL_DIR="$(cd "$MODEL_DIR" && pwd)"
fi

mkdir -p "$INSTALL_ROOT/bin" "$CODEX_SKILLS"

echo "[Arturito] Building harness into $INSTALL_ROOT/bin/harness ..."
(cd "$REPO_ROOT" && go build -o "$INSTALL_ROOT/bin/harness" ./cmd/harness)

(cd "$REPO_ROOT" && go run ./cmd/installskills "$REPO_ROOT/.agents/skills" "$CODEX_SKILLS")

if [[ -n "$SHARED_LIBRARY" ]]; then
mkdir -p "$SHARED_LIBRARY"
ABS_LIB="$(cd "$SHARED_LIBRARY" && pwd)"
cat <<EOF

Bzz-click! Installed Arturito binary. Checked bundled skills in $CODEX_SKILLS
Add this block to ~/.codex/config.toml when you want MCP enabled (or comment it out to pause):

[mcp_servers.arturito]
command = "$INSTALL_ROOT/bin/harness"
args = ["mcp", "--plugin-data", "$ABS_LIB"]

[mcp_servers.arturito.env]
ARTURITO_HOST = "codex"
EOF
if [[ -n "${ARTURITO_PYTHON:-}" && -n "${ARTURITO_MODEL_DIR:-}" ]]; then
cat <<EOF
ARTURITO_PYTHON = "$ARTURITO_PYTHON"
ARTURITO_MODEL_DIR = "$ARTURITO_MODEL_DIR"
EOF
fi
else
cat <<EOF

Bzz-click! Installed Arturito binary. Checked bundled skills in $CODEX_SKILLS
Add this block to ~/.codex/config.toml when you want MCP enabled (or comment it out to pause):

[mcp_servers.arturito]
command = "$INSTALL_ROOT/bin/harness"
args = ["mcp", "--profile", "$PROFILE_PATH"]
EOF

if [[ -n "${ARTURITO_PYTHON:-}" && -n "${ARTURITO_MODEL_DIR:-}" ]]; then
cat <<EOF

[mcp_servers.arturito.env]
ARTURITO_PYTHON = "$ARTURITO_PYTHON"
ARTURITO_MODEL_DIR = "$ARTURITO_MODEL_DIR"
EOF
fi
fi
