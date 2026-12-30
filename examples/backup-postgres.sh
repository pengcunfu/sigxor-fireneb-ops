#!/usr/bin/env bash
# 上传 PostgreSQL 自定义格式备份（pg_dump -Fc）。
#
# 依赖：pg_dump、curl
# 必填：SIGXOROPERATIONS_URL、SIGXOROPERATIONS_API_KEY、PGDATABASE
# 可选：PGHOST / PGPORT / PGUSER / PGPASSWORD（pg_dump 原生环境变量）
set -euo pipefail

source "$(dirname "$0")/_common.sh"

: "${PGDATABASE:?请设置 PGDATABASE}"

workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
out="$workdir/${PGDATABASE}-$(date +%F-%H%M%S).dump"

pg_dump -Fc -d "$PGDATABASE" -f "$out"
echo "dump: $(du -h "$out" | cut -f1)"

upload_backup postgres_dump "$out" \
  "note=${PGDATABASE} daily dump" \
  "metadata={\"db\":\"$(json_escape "$PGDATABASE")\",\"host\":\"$(json_escape "${PGHOST:-local}")\"}"
