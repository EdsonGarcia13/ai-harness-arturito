#!/usr/bin/env bash
set -euo pipefail

# One-command setup for Arturito's local semantic search (EmbeddingGemma 2 ONNX + Python deps).
# Usage:
#   ./scripts/setup-semantic.sh [MODEL_DIR]
#   PYTHON=/usr/bin/python3.12 ./scripts/setup-semantic.sh "$HOME/.arturito-models"

MODEL_DIR="${1:-$HOME/.arturito-models}"
PYTHON_BIN="${PYTHON:-$(command -v python3 || command -v python || true)}"

if [[ -z "$PYTHON_BIN" ]]; then
  echo "Error: Python 3.11+ not found. Install Python 3.12 or set PYTHON=/abs/path/to/python3." >&2
  exit 1
fi

PYTHON_ABS="$(cd "$(dirname "$PYTHON_BIN")" && pwd)/$(basename "$PYTHON_BIN")"
echo "[Arturito] Using Python: $PYTHON_ABS"

VER_OUT="$("$PYTHON_ABS" -c "import sys, sqlite3; assert sys.version_info >= (3, 11), sys.version; print(f'{sys.version_info.major}.{sys.version_info.minor}.{sys.version_info.micro} (sqlite3 {sqlite3.sqlite_version})')")"
echo "[Arturito] Python verified: $VER_OUT"

mkdir -p "$MODEL_DIR/gemma2" "$MODEL_DIR/packages"
ABS_MODEL_DIR="$(cd "$MODEL_DIR" && pwd)"
GEMMA_DIR="$ABS_MODEL_DIR/gemma2"
PKG_DIR="$ABS_MODEL_DIR/packages"

echo "[Arturito] Installing pinned Python packages into $PKG_DIR ..."
"$PYTHON_ABS" -m pip install --upgrade --target "$PKG_DIR" \
  numpy==2.3.5 onnxruntime==1.23.2 tokenizers==0.22.1

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print tolower($1)}'
  else
    shasum -a 256 "$1" | awk '{print tolower($1)}'
  fi
}

REV="daa72c51243991dfcaf9f9137d2c573d8f7790c0"
BASE_URL="https://huggingface.co/onnx-community/embeddinggemma-2-ONNX/resolve/$REV"

download_verified() {
  local name="$1"
  local rel_url="$2"
  local expected="$3"
  local dest="$GEMMA_DIR/$name"

  if [[ -f "$dest" ]]; then
    local existing
    existing="$(sha256_file "$dest")"
    if [[ "$existing" == "$expected" ]]; then
      echo "[Arturito] Verified existing $name"
      return 0
    fi
    echo "[Arturito] Hash mismatch on existing $name, re-downloading..."
  fi

  echo "[Arturito] Downloading $name ..."
  local tmp="$dest.tmp"
  curl -fL --progress-bar "$BASE_URL/$rel_url" -o "$tmp"
  local actual
  actual="$(sha256_file "$tmp")"
  if [[ "$actual" != "$expected" ]]; then
    rm -f "$tmp"
    echo "Error: SHA-256 mismatch for $name (expected $expected, got $actual)" >&2
    exit 1
  fi
  mv "$tmp" "$dest"
  echo "[Arturito] Verified $name (${expected:0:12}...)"
}

download_verified "tokenizer.json" "tokenizer.json" "4d777ef5bdc1aa36227abdfb77c3e49e7b9c892d16e1b6bda41c393504828be4"
download_verified "model_quantized.onnx" "onnx/model_quantized.onnx" "d06edd601f851c633a2519304cbeb8dc6170d7ceb61b436625c17fb9b6e74953"
download_verified "model_quantized.onnx_data" "onnx/model_quantized.onnx_data" "278a7ff1248c3618e4bd11a607fc54f7bdc7778854230f3956d3f86bd9db4f3b"

"$PYTHON_ABS" -I -B -c "import sys; sys.path.insert(0, sys.argv[1]); import numpy, onnxruntime, tokenizers, sqlite3; print('OK:', numpy.__version__, onnxruntime.__version__, tokenizers.__version__)" "$PKG_DIR"

cat <<EOF

Bzz-click! Full local semantic search is ready.
Add these exports to your shell profile (~/.bashrc or ~/.zshrc):

  export ARTURITO_PYTHON="$PYTHON_ABS"
  export ARTURITO_MODEL_DIR="$ABS_MODEL_DIR"

Next steps:
  ./bin/harness init ../my-project-harness --name my-project --semantic
  ./bin/harness index --profile ../my-project-harness/my-project.profile.json
EOF
