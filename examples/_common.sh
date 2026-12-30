#!/usr/bin/env bash
# Shared helpers for the example backup scripts.
# shellcheck shell=bash

set -euo pipefail

: "${SIGXOROPERATIONS_URL:?请设置 SIGXOROPERATIONS_URL，例如 https://bak.example.com}"
: "${SIGXOROPERATIONS_API_KEY:?请设置 SIGXOROPERATIONS_API_KEY（sxo_...）}"
SIGXOROPERATIONS_URL="${SIGXOROPERATIONS_URL%/}"

# json_escape "a\"b" -> a\"b
json_escape() {
  printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'
}

# json_str KEY reads a flat JSON object from stdin and prints a string value.
# The API's presign response is flat, so this deliberately avoids jq/python.
json_str() {
  sed -n 's/.*"'"$1"'":"\([^"]*\)".*/\1/p' | head -n 1
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    printf ''
  fi
}

# upload_direct KIND FILE SOURCE NOTE METADATA
# Returns 2 when the platform uses the local backend (no direct upload), so the
# caller can fall back to multipart. Any other non-zero value is a real error.
upload_direct() {
  local kind="$1" file="$2" source="$3" note="$4" metadata="$5"
  local size sha payload out code resp key url method
  size=$(wc -c < "$file" | tr -d ' ')
  sha=$(sha256_file "$file")
  [[ -z "$metadata" ]] && metadata='{}'

  payload=$(printf '{"filename":"%s","kind":"%s","size":%s,"sha256":"%s","source":"%s","note":"%s","metadata":%s}' \
    "$(json_escape "$(basename "$file")")" \
    "$(json_escape "$kind")" \
    "$size" \
    "$sha" \
    "$(json_escape "$source")" \
    "$(json_escape "$note")" \
    "$metadata")

  out=$(curl -sS -w $'\n%{http_code}' -X POST "$SIGXOROPERATIONS_URL/api/v1/backups/presign" \
    -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
    -H 'Content-Type: application/json' \
    -d "$payload") || {
    echo "请求直传地址失败" >&2
    return 1
  }
  code="${out##*$'\n'}"
  resp="${out%$'\n'*}"
  if [[ "$code" == "501" ]]; then
    return 2
  fi
  if [[ "$code" != "200" ]]; then
    echo "presign 失败 (HTTP $code): $resp" >&2
    return 1
  fi

  key=$(printf '%s' "$resp" | json_str 'key')
  url=$(printf '%s' "$resp" | json_str 'url')
  method=$(printf '%s' "$resp" | json_str 'method')
  if [[ -z "$key" || -z "$url" ]]; then
    echo "presign 响应缺少 key/url: $resp" >&2
    return 1
  fi

  local -a hargs=(-H 'Content-Type: application/octet-stream')
  local h v
  for h in x-cos-server-side-encryption x-cos-storage-class; do
    v=$(printf '%s' "$resp" | json_str "$h")
    [[ -n "$v" ]] && hargs+=(-H "$h: $v")
  done

  # Expect: is not part of the signature; disable it so COS never sees an
  # unsigned header on large uploads.
  if ! curl -fsS --retry 3 --retry-delay 5 -X "${method:-PUT}" "${hargs[@]}" \
      -H 'Expect:' --data-binary @"$file" "$url" >/dev/null; then
    echo "直传对象存储失败，请检查网络与桶权限" >&2
    return 1
  fi
  if ! curl -fsS --retry 3 --retry-delay 5 -X POST "$SIGXOROPERATIONS_URL/api/v1/backups/complete" \
      -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
      -H 'Content-Type: application/json' \
      -d "{\"key\":\"$(json_escape "$key")\"}"; then
    echo "确认直传失败" >&2
    return 1
  fi
  echo
}

# upload_backup KIND FILE [source=...] [note=...] [metadata=...]
# COS 后端走直传，文件不经过平台；本地后端自动回退到 multipart。
upload_backup() {
  local kind="$1" file="$2"
  shift 2
  local source note metadata
  source=$(hostname)
  note=""
  metadata=""
  local kv
  for kv in "$@"; do
    case "$kv" in
      source=*) source="${kv#source=}" ;;
      note=*) note="${kv#note=}" ;;
      metadata=*) metadata="${kv#metadata=}" ;;
      *) echo "未知字段: $kv（支持 source/note/metadata）" >&2; return 2 ;;
    esac
  done

  local rc=0
  upload_direct "$kind" "$file" "$source" "$note" "$metadata" || rc=$?
  if [[ $rc -eq 0 ]]; then
    return 0
  fi
  if [[ $rc -ne 2 ]]; then
    return $rc
  fi

  local -a fields=(-F "kind=$kind" -F "source=$source")
  [[ -n "$note" ]] && fields+=(-F "note=$note")
  [[ -n "$metadata" ]] && fields+=(-F "metadata=$metadata")
  curl -fsS --retry 3 --retry-delay 5 \
    -X POST "$SIGXOROPERATIONS_URL/api/v1/backups" \
    -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
    "${fields[@]}" \
    -F "file=@$file"
  echo
}
