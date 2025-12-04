#!/usr/bin/env bash
# Concatenate all files under tests/ into one .txt with clear file boundaries.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TESTS_DIR="$SCRIPT_DIR/tests"
OUT="$SCRIPT_DIR/all_tests_concatenated.txt"

if [[ ! -d "$TESTS_DIR" ]]; then
  echo "error: tests directory not found: $TESTS_DIR" >&2
  exit 1
fi

{
  shopt -s nullglob
  for f in "$TESTS_DIR"/*; do
    [[ -f "$f" ]] || continue
    echo "================================================================================"
    echo "FILE: $(basename "$f")"
    echo "PATH: $f"
    echo "================================================================================"
    cat "$f"
    echo
    echo
  done
} > "$OUT"

echo "Wrote $OUT"
