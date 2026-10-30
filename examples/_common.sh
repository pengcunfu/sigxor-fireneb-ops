#!/usr/bin/env bash
# Shared helpers for the example backup scripts.
# shellcheck shell=bash

set -euo pipefail

: "${DATABAK_URL:?请设置 DATABAK_URL，例如 https://bak.example.com}"
: "${DATABAK_API_KEY:?请设置 DATABAK_API_KEY（dbk_...）}"
DATABAK_URL="${DATABAK_URL%/}"

# upload_backup KIND FILE [extra curl -F args...]
upload_backup() {
  local kind="$1"
  local file="$2"
  shift 2
  curl -fsS --retry 3 --retry-delay 5 \
    -X POST "$DATABAK_URL/api/v1/backups" \
    -H "X-API-Key: $DATABAK_API_KEY" \
    -F "kind=$kind" \
    -F "source=$(hostname)" \
    "$@" \
    -F "file=@$file"
  echo
}

# json_escape "a\"b" -> a\"b
json_escape() {
  printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'
}
