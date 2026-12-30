#!/usr/bin/env bash
# 用 SQLite 在线备份 API 生成一致性快照，再 gzip 上传。
#
# 依赖：sqlite3、gzip、curl
# 必填：SIGXOROPERATIONS_URL、SIGXOROPERATIONS_API_KEY、SQLITE_DB
set -euo pipefail

source "$(dirname "$0")/_common.sh"

: "${SQLITE_DB:?请设置 SQLITE_DB，例如 /var/lib/app/app.db}"
[[ -f "$SQLITE_DB" ]] || { echo "SQLITE_DB 不存在: $SQLITE_DB" >&2; exit 1; }

base="$(basename "$SQLITE_DB")"
workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
snapshot="$workdir/snapshot.db"
out="$workdir/${base%.*}-$(date +%F-%H%M%S).db.gz"

sqlite3 "$SQLITE_DB" ".backup '$snapshot'"
gzip -c "$snapshot" > "$out"
echo "snapshot: $(du -h "$out" | cut -f1)"

upload_backup sqlite "$out" \
  "note=${SQLITE_DB}" \
  "metadata={\"path\":\"$(json_escape "$SQLITE_DB")\"}"
