#!/usr/bin/env bash
set -euo pipefail

# Build Arturito and install its 5 bilingual skills for Claude Code, plus register (or print) the MCP server.
# Usage:
#   ./scripts/install-claude-code.sh --full --profile /abs/path/to/my-project.profile.json
#   ./scripts/install-claude-code.sh --full --profile /abs/path/to/my-project.profile.json --register-mcp

FULL=0
REGISTER_MCP=0
PROFILE_PATH=""
MODEL_DIR="${ARTURITO_MODEL_DIR:-$HOME/.arturito-models}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --full) FULL=1; shift ;;
    --register-mcp) REGISTER_MCP=1; shift ;;
    --profile) PROFILE_PATH="$2"; shift 2 ;;
    --model-dir) MODEL_DIR="$2"; shift 2 ;;
    *) PROFILE_PATH="$1"; shift ;;
  esac
done

PROFILE_PATH="${PROFILE_PATH:-/abs/path/to/my-project.profile.json}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INSTALL_ROOT="${INSTALL_ROOT:-$HOME/.claude/arturito}"
CLAUDE_SKILLS="${CLAUDE_SKILLS:-$HOME/.claude/skills}"

if [[ "$FULL" -eq 1 ]]; then
  echo "[Arturito] Running Full semantic setup (EmbeddingGemma 2 + Python deps)..."
  "$REPO_ROOT/scripts/setup-semantic.sh" "$MODEL_DIR"
  PY_BIN="${PYTHON:-$(command -v python3 || command -v python)}"
  export ARTURITO_PYTHON="$(cd "$(dirname "$PY_BIN")" && pwd)/$(basename "$PY_BIN")"
  export ARTURITO_MODEL_DIR="$(cd "$MODEL_DIR" && pwd)"
fi

mkdir -p "$INSTALL_ROOT/bin" "$CLAUDE_SKILLS"

echo "[Arturito] Building harness into $INSTALL_ROOT/bin/harness ..."
(cd "$REPO_ROOT" && go build -o "$INSTALL_ROOT/bin/harness" ./cmd/harness)

for skill in arturito code-review sync-to-kafka legacy-characterize lang-migration; do
  rm -rf "$CLAUDE_SKILLS/$skill"
  cp -R "$REPO_ROOT/.agents/skills/$skill" "$CLAUDE_SKILLS/$skill"
done

MCP_ARGS=(mcp add --scope user arturito)
if [[ -n "${ARTURITO_PYTHON:-}" && -n "${ARTURITO_MODEL_DIR:-}" ]]; then
  MCP_ARGS+=(-e "ARTURITO_PYTHON=$ARTURITO_PYTHON" -e "ARTURITO_MODEL_DIR=$ARTURITO_MODEL_DIR")
fi
MCP_ARGS+=(-- "$INSTALL_ROOT/bin/harness" mcp --profile "$PROFILE_PATH")

if [[ "$REGISTER_MCP" -eq 1 ]]; then
  if ! command -v claude >/dev/null 2>&1; then
    echo "Error: Claude Code CLI ('claude') not found in PATH." >&2
    exit 1
  fi
  echo "[Arturito] Registering MCP server in Claude Code..."
  claude "${MCP_ARGS[@]}"
fi

echo ""
echo "Bzz-click! Installed Arturito binary + 5 bilingual skills into $CLAUDE_SKILLS"
if [[ "$REGISTER_MCP" -eq 0 ]]; then
  echo "Register the MCP server in Claude Code (toggle or inspect anytime with /mcp):"
  printf '  claude'
  printf ' %q' "${MCP_ARGS[@]}"
  printf '\n'
fi
