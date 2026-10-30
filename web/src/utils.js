export const KIND_LABEL = {
  mysql_dump: 'MySQL 导出',
  postgres_dump: 'PostgreSQL 导出',
  sqlite: 'SQLite',
  archive: '归档包',
  file: '文件',
}

export const STATUS_LABEL = {
  ok: '正常',
  up: '正常',
  down: '异常',
  error: '异常',
  stale: '超时',
  unknown: '未知',
  disabled: '停用',
  online: '在线',
  offline: '掉线',
}

export const SEVERITY_LABEL = {
  info: '信息',
  warning: '警告',
  critical: '严重',
}

export const EVENT_KIND_LABEL = {
  probe_down: '探针异常',
  probe_up: '探针恢复',
  heartbeat_stale: '心跳超时',
  heartbeat_recovered: '心跳恢复',
  instance_error: '实例异常',
  backup_overdue: '备份逾期',
  host_offline: '服务器掉线',
  host_online: '服务器上线',
  metric_firing: '指标告警',
  metric_resolved: '指标恢复',
  test: '测试',
}

export function num(v, def = 0) {
  const n = Number(v)
  return Number.isFinite(n) ? n : def
}

export function fmtSize(n) {
  if (n === null || n === undefined || n === '') return '—'
  let x = Number(n) || 0
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (x >= 1024 && i < units.length - 1) {
    x /= 1024
    i += 1
  }
  const text = i === 0 ? String(Math.round(x)) : x.toFixed(x >= 10 ? 1 : 2).replace(/\.0+$/, '')
  return `${text} ${units[i]}`
}

export function fmtTime(v) {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleString('zh-CN', { hour12: false })
}

export function fmtDate(v) {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toISOString().slice(0, 10)
}

export function relTime(v) {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return '—'
  const diff = (Date.now() - d.getTime()) / 1000
  if (diff < 0) return fmtTime(v)
  if (diff < 45) return '刚刚'
  if (diff < 3600) return `${Math.round(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.round(diff / 3600)} 小时前`
  if (diff < 86400 * 30) return `${Math.round(diff / 86400)} 天前`
  return fmtTime(v)
}

export function statusLabel(status) {
  return STATUS_LABEL[status] || status || '未知'
}

export function statusTone(status) {
  switch (status) {
    case 'ok':
    case 'up':
    case 'online':
      return 'success'
    case 'error':
    case 'down':
    case 'offline':
      return 'danger'
    case 'stale':
    case 'unknown':
      return 'warning'
    default:
      return 'info'
  }
}

export function severityTone(sev) {
  switch (sev) {
    case 'critical':
      return 'danger'
    case 'warning':
      return 'warning'
    default:
      return 'info'
  }
}

export function eventKindLabel(kind) {
  return EVENT_KIND_LABEL[kind] || kind
}

// Hash a file for the direct-upload API. SubtleCrypto needs the whole buffer,
// so cap it; larger files leave sha256 empty (the server records client input).
export async function fileSha256(file) {
  const cap = 64 * 1024 * 1024
  if (!file || file.size > cap || typeof crypto === 'undefined' || !crypto.subtle) return ''
  try {
    const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())
    return Array.from(new Uint8Array(digest))
      .map((b) => b.toString(16).padStart(2, '0'))
      .join('')
  } catch {
    return ''
  }
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    let ok = false
    try {
      ok = document.execCommand('copy')
    } catch {
      ok = false
    }
    ta.remove()
    return ok
  }
}

// uploadSnippet builds a copy-pasteable curl sample for the active backend.
// COS uses presign + direct PUT + complete; local uses multipart.
export function uploadSnippet(base, apiKey, direct) {
  if (!direct) {
    return `# 本地后端（multipart）
curl -X POST '${base}/api/v1/backups' \\
  -H 'X-API-Key: ${apiKey}' \\
  -F 'kind=mysql_dump' \\
  -F 'note=每日备份' \\
  -F 'file=@./backup.sql'`
  }
  return `# COS 直传（文件不经过平台）
file=./backup.sql
resp=$(curl -sS -X POST '${base}/api/v1/backups/presign' \\
  -H 'X-API-Key: ${apiKey}' -H 'Content-Type: application/json' \\
  -d "{\\"filename\\":\\"backup.sql\\",\\"kind\\":\\"mysql_dump\\",\\"size\\":$(stat -c%s "$file")}")
url=$(printf '%s' "$resp" | sed -n 's/.*"url":"\\([^"]*\\)".*/\\1/p')
key=$(printf '%s' "$resp" | sed -n 's/.*"key":"\\([^"]*\\)".*/\\1/p')
sse=$(printf '%s' "$resp" | sed -n 's/.*"x-cos-server-side-encryption":"\\([^"]*\\)".*/\\1/p')
sc=$(printf '%s' "$resp" | sed -n 's/.*"x-cos-storage-class":"\\([^"]*\\)".*/\\1/p')
curl -fsS -X PUT "$url" -H 'Content-Type: application/octet-stream' \\
  \${sse:+-H "x-cos-server-side-encryption: $sse"} \\
  \${sc:+-H "x-cos-storage-class: $sc"} \\
  -H 'Expect:' --data-binary @"$file"
curl -fsS -X POST '${base}/api/v1/backups/complete' \\
  -H 'X-API-Key: ${apiKey}' -H 'Content-Type: application/json' \\
  -d "{\\"key\\":\\"$key\\"}"`
}
