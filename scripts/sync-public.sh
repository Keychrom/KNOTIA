#!/usr/bin/env bash
# Sync the publishable tree from this work directory (D:\KNOTIA) to the public
# mirror (D:\KNOTIA-Public) used for GitHub / NEXORA publishing.
#
# Usage: scripts/sync-public.sh [destination]
set -euo pipefail

SRC="$(cd "$(dirname "$0")/.." && pwd)"
DST="${1:-${KNOTIA_PUBLIC_DIR:-$SRC/../KNOTIA-Public}}"

mkdir -p "$DST"

ITEMS=(
  README.md
  README.ja.md
  LICENSE
  CONTRIBUTING.md
  .gitignore
  .gitattributes
  go.mod
  docs
  specifications
  server
  adapters
  web
  sdk
  scripts
)

# Only existing items are copied (go.sum is optional while the module has no
# external dependencies).
EXISTING=()
for item in "${ITEMS[@]}"; do
  if [ -e "$SRC/$item" ]; then
    EXISTING+=("$item")
  fi
done

tar -C "$SRC" \
  --exclude='node_modules' \
  --exclude='.svelte-kit' \
  --exclude='build' \
  --exclude='dist' \
  --exclude='var' \
  --exclude='data' \
  --exclude='.env' \
  --exclude='.env.*' \
  --exclude='*.exe' \
  --exclude='*.test' \
  --exclude='*.out' \
  --exclude='coverage' \
  --exclude='*.tsbuildinfo' \
  -cf - "${EXISTING[@]}" | tar -C "$DST" -xf -

echo "Synced KNOTIA -> $DST"
