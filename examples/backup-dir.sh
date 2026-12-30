#!/usr/bin/env bash
# 把目录打成 tar.gz 后上传。
#
# 依赖：tar、gzip、curl
# 必填：SIGXOROPERATIONS_URL、SIGXOROPERATIONS_API_KEY、BACKUP_PATH
# 可选：TAR_EXCLUDES（空格分隔的排除模式，例如 "*.log cache tmp"）
set -euo pipefail

source "$(dirname "$0")/_common.sh"

: "${BACKUP_PATH:?请设置 BACKUP_PATH，例如 /var/www/app/storage}"
[[ -e "$BACKUP_PATH" ]] || { echo "BACKUP_PATH 不存在: $BACKUP_PATH" >&2; exit 1; }

base="$(basename "$BACKUP_PATH")"
parent="$(dirname "$BACKUP_PATH")"
workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
out="$workdir/${base}-$(date +%F-%H%M%S).tar.gz"

tar_args=()
for pattern in ${TAR_EXCLUDES:-}; do
  tar_args+=("--exclude=$pattern")
done

tar "${tar_args[@]}" -czf "$out" -C "$parent" "$base"
echo "archive: $(du -h "$out" | cut -f1)"

upload_backup archive "$out" \
  "note=${BACKUP_PATH}" \
  "metadata={\"path\":\"$(json_escape "$BACKUP_PATH")\"}"
