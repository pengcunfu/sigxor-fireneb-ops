#!/usr/bin/env bash
# 上传 MySQL 逻辑备份到 sigxoroperations。
#
# 依赖：mysqldump、gzip、curl
# 必填：SIGXOROPERATIONS_URL、SIGXOROPERATIONS_API_KEY、MYSQL_DATABASE
# 可选：MYSQL_HOST(127.0.0.1)、MYSQL_PORT(3306)、MYSQL_USER(root)、
#       MYSQL_PASSWORD、MYSQL_DEFAULTS_FILE（推荐用 ~/.my.cnf 避免密码进 ps）
set -euo pipefail

source "$(dirname "$0")/_common.sh"

: "${MYSQL_DATABASE:?请设置 MYSQL_DATABASE}"
MYSQL_HOST="${MYSQL_HOST:-127.0.0.1}"
MYSQL_PORT="${MYSQL_PORT:-3306}"
MYSQL_USER="${MYSQL_USER:-root}"

workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
out="$workdir/${MYSQL_DATABASE}-$(date +%F-%H%M%S).sql.gz"

dump_args=(
  --single-transaction --quick --routines --triggers
  --default-character-set=utf8mb4
  -h "$MYSQL_HOST" -P "$MYSQL_PORT" -u "$MYSQL_USER"
)
if [[ -n "${MYSQL_DEFAULTS_FILE:-}" ]]; then
  dump_args+=("--defaults-extra-file=$MYSQL_DEFAULTS_FILE")
fi
if [[ -n "${MYSQL_PASSWORD:-}" ]]; then
  export MYSQL_PWD="$MYSQL_PASSWORD"
fi

mysqldump "${dump_args[@]}" "$MYSQL_DATABASE" | gzip -c > "$out"
echo "dump: $(du -h "$out" | cut -f1)"

upload_backup mysql_dump "$out" \
  "note=${MYSQL_DATABASE} daily dump" \
  "metadata={\"db\":\"$(json_escape "$MYSQL_DATABASE")\",\"host\":\"$(json_escape "$MYSQL_HOST")\"}"
