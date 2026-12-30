#!/usr/bin/env bash
# 定时上报心跳；可选检查本地健康 URL，失败时上报 status=error。
#
# 必填：SIGXOROPERATIONS_URL、SIGXOROPERATIONS_API_KEY
# 可选：INSTANCE（默认 hostname）、INTERVAL（默认 60 秒）、HEALTH_URL
set -euo pipefail

source "$(dirname "$0")/_common.sh"

INSTANCE="${INSTANCE:-$(hostname)}"
INTERVAL="${INTERVAL:-60}"
HEALTH_URL="${HEALTH_URL:-}"
VERSION="${VERSION:-}"

echo "heartbeat: instance=$INSTANCE interval=${INTERVAL}s health=${HEALTH_URL:-none}"

while true; do
  status="ok"
  message=""
  if [[ -n "$HEALTH_URL" ]]; then
    if ! curl -fsS --max-time 5 "$HEALTH_URL" >/dev/null 2>&1; then
      status="error"
      message="health check failed: $HEALTH_URL"
    fi
  fi

  payload="$(printf '{"instance":"%s","hostname":"%s","version":"%s","status":"%s","message":"%s"}' \
    "$(json_escape "$INSTANCE")" \
    "$(json_escape "$(hostname)")" \
    "$(json_escape "$VERSION")" \
    "$status" \
    "$(json_escape "$message")")"

  if ! curl -fsS --retry 2 --retry-delay 3 \
    -X POST "$SIGXOROPERATIONS_URL/api/v1/heartbeat" \
    -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
    -H 'Content-Type: application/json' \
    -d "$payload" >/dev/null; then
    echo "heartbeat failed at $(date -Is)" >&2
  fi

  sleep "$INTERVAL"
done
