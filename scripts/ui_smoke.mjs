#!/usr/bin/env node
/**
 * Headless-Chrome UI smoke test for the Vue + Element Plus admin UI.
 * Launches against an already-running SigxorOperations local HTTP service and a Chrome
 * instance started with --remote-debugging-port=9222.
 *
 *   chrome --headless=new --remote-debugging-port=9222 --user-data-dir=/tmp/dbk \
 *          http://127.0.0.1:18090/
 *   node scripts/ui_smoke.mjs
 *
 * Screenshots land in .smoke/shots (override with SHOT_DIR).
 */

import fs from 'node:fs'
import path from 'node:path'

const BASE = (process.env.SIGXOROPERATIONS_BASE_URL || 'http://127.0.0.1:18090').replace(/\/$/, '')
const CDP = (process.env.CDP_URL || 'http://127.0.0.1:9222').replace(/\/$/, '')
const USER = process.env.SIGXOROPERATIONS_USER || 'admin@fireneb.com'
const PASSWORD = process.env.SIGXOROPERATIONS_PASSWORD || 'smoke-pass-123'
const OUT = process.env.SHOT_DIR || '.smoke/shots'

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

async function waitFor(fn, timeout = 20000) {
  const start = Date.now()
  let last
  while (Date.now() - start < timeout) {
    try {
      const v = await fn()
      if (v) return v
    } catch (e) {
      last = e
    }
    await sleep(300)
  }
  throw last || new Error('timeout')
}

const target = await waitFor(async () => {
  const res = await fetch(CDP + '/json/list')
  const list = await res.json()
  return list.find((t) => t.type === 'page' && t.url.includes(BASE)) || null
})

console.log('target:', target.url)
const ws = new WebSocket(target.webSocketDebuggerUrl)
await new Promise((resolve, reject) => {
  ws.addEventListener('open', resolve, { once: true })
  ws.addEventListener('error', reject, { once: true })
})

let seq = 0
const pending = new Map()
const errors = []
ws.addEventListener('message', (ev) => {
  const msg = JSON.parse(ev.data)
  if (msg.id && pending.has(msg.id)) {
    const { resolve, reject } = pending.get(msg.id)
    pending.delete(msg.id)
    if (msg.error) reject(new Error(msg.error.message))
    else resolve(msg.result)
    return
  }
  if (msg.method === 'Runtime.exceptionThrown') {
    const d = msg.params.exceptionDetails
    errors.push('exception: ' + (d.exception?.description || d.text))
  }
  if (msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error') {
    errors.push('console: ' + msg.params.args.map((a) => a.value ?? a.description ?? '').join(' '))
  }
})

function send(method, params = {}) {
  return new Promise((resolve, reject) => {
    const id = ++seq
    pending.set(id, { resolve, reject })
    ws.send(JSON.stringify({ id, method, params }))
  })
}

async function evalJS(expression) {
  const r = await send('Runtime.evaluate', {
    expression,
    awaitPromise: true,
    returnByValue: true,
  })
  if (r.exceptionDetails) {
    throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text)
  }
  return r.result.value
}

async function navigate(url, selector = '.app-shell') {
  await send('Page.navigate', { url })
  await waitFor(async () => evalJS(`document.readyState === 'complete' && !!document.querySelector(${JSON.stringify(selector)})`))
  await sleep(500)
}

await send('Page.enable')
await send('Runtime.enable')
await send('Emulation.setDeviceMetricsOverride', {
  width: 1440,
  height: 1000,
  deviceScaleFactor: 1,
  mobile: false,
})

const session = await evalJS(`(async () => {
  const res = await fetch('/api/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username: ${JSON.stringify(USER)}, password: ${JSON.stringify(PASSWORD)} }),
  });
  const data = await res.json();
  if (!res.ok) return { error: data.error || 'login failed' };
  localStorage.setItem('sigxoroperations_token', data.token);
  localStorage.setItem('sigxoroperations_user', JSON.stringify(data.user));
  return { token: data.token };
})()`)
if (!session?.token) throw new Error('login failed in browser: ' + (session?.error || 'unknown'))

async function apiJSON(method, path, body) {
  const res = await fetch(BASE + path, {
    method,
    headers: {
      Authorization: 'Bearer ' + session.token,
      ...(body ? { 'Content-Type': 'application/json' } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new Error(`${method} ${path} -> ${res.status}: ${data?.error || ''}`)
  return data
}

const suffix = Date.now().toString().slice(-6)
const app = await apiJSON('POST', '/api/apps', {
  slug: 'ui-smoke-' + suffix,
  name: 'UI 冒烟应用 ' + suffix,
  server: 'smoke-host',
})
const probe = await apiJSON('POST', '/api/probes', {
  appId: app.id,
  name: 'UI 冒烟探针',
  kind: 'http',
  target: BASE + '/api/health',
  intervalSec: 300,
  timeoutMs: 3000,
  failureThreshold: 1,
})

fs.mkdirSync(OUT, { recursive: true })

const routes = [
  ['overview', '/overview', '.app-shell', '.page'],
  ['apps', '/apps', '.app-shell', '.page'],
  ['app-detail', `/apps/${app.id}`, '.app-shell', '.page'],
  ['backups', '/backups', '.app-shell', '.page'],
  ['probes', '/probes', '.app-shell', '.page'],
  ['probe-detail', `/probes/${probe.id}`, '.app-shell', '.page'],
  ['events', '/events', '.app-shell', '.page'],
  ['settings', '/settings', '.app-shell', '.page'],
  ['docs-api', '/docs/api', '.docs-shell', '.markdown-body'],
  ['docs-deploy', '/docs/deploy', '.docs-shell', '.markdown-body'],
  ['docs-openapi', '/docs/openapi', '.docs-shell', '.openapi-page'],
]

for (const [name, route, shell, content] of routes) {
  await navigate(BASE + route, shell)
  const info = await evalJS(`(() => {
    const el = document.querySelector(${JSON.stringify(content)});
    return {
      shell: !!document.querySelector(${JSON.stringify(shell)}),
      content: !!el,
      text: (el ? el.innerText : document.body.innerText).slice(0, 500),
      title: document.title,
    };
  })()`)
  if (!info.shell) throw new Error(`${name}: shell missing`)
  if (!info.content) throw new Error(`${name}: content missing`)
  if (/页面加载失败|出错了|无法连接服务|文档加载失败/.test(info.text)) {
    throw new Error(`${name}: ${info.text}`)
  }
  if (!info.text.trim()) throw new Error(`${name}: empty content`)
  const shot = await send('Page.captureScreenshot', { format: 'png' })
  fs.writeFileSync(path.join(OUT, name + '.png'), Buffer.from(shot.data, 'base64'))
  console.log('PASS', name, '|', info.title, '|', info.text.replace(/\s+/g, ' ').slice(0, 90))
}

// The storage card must be present and explain the direct-upload mode.
await navigate(BASE + '/settings', '.app-shell')
await evalJS(
  `[...document.querySelectorAll('.el-tabs__item')].find((el) => el.textContent.includes('备份存储'))?.click()`,
)
await sleep(300)
const storageText = await evalJS(`document.body.innerText`)
if (!storageText.includes('备份存储') || !storageText.includes('保存存储配置')) {
  throw new Error('settings storage card missing')
}
console.log('PASS settings storage card')

// The main dialogs must open and render their forms.
await navigate(BASE + '/apps', '.app-shell')
await evalJS(`[...document.querySelectorAll('button')].find((b) => b.textContent.includes('新建应用'))?.click()`)
await waitFor(() => evalJS(`!!document.querySelector('.el-dialog') && document.querySelector('.el-dialog').innerText.includes('Slug')`))
await evalJS(`[...document.querySelectorAll('.el-dialog button')].find((b) => b.textContent.trim() === '取消')?.click()`)
console.log('PASS app create dialog opens')

await navigate(BASE + '/backups', '.app-shell')
await evalJS(`[...document.querySelectorAll('button')].find((b) => b.textContent.includes('上传备份'))?.click()`)
await waitFor(() => evalJS(`!!document.querySelector('.el-dialog') && document.querySelector('.el-dialog').innerText.includes('元数据')`))
await evalJS(`[...document.querySelectorAll('.el-dialog button')].find((b) => b.textContent.trim() === '取消')?.click()`)
console.log('PASS upload dialog opens')

// Public docs must render without a session too.
await evalJS(`localStorage.clear()`)
await send('Page.navigate', { url: BASE + '/docs/api' })
await waitFor(async () => evalJS(`!!document.querySelector('.docs-shell .markdown-body')`))
const docsPublic = await evalJS(`document.querySelector('.markdown-body').innerText.slice(0, 200)`)
if (!docsPublic.includes('SigxorOperations 燧岚运维') || !docsPublic.includes('API 文档')) {
  throw new Error('public docs did not render')
}
console.log('PASS docs render without login')

// With no session, /overview must bounce back to the login form.
await send('Page.navigate', { url: BASE + '/overview' })
await waitFor(async () => evalJS(`!!document.querySelector('.login-card')`))
const loginText = await evalJS(`document.querySelector('.login-card').innerText`)
if (!loginText.includes('用户名') || !loginText.includes('密码')) {
  throw new Error('login form did not render: ' + loginText.slice(0, 120))
}
console.log('PASS login form renders for anonymous users')

ws.close()
if (errors.length) {
  console.error('\nBrowser errors:')
  for (const e of errors) console.error(' -', e)
  process.exit(1)
}
console.log('\nUI smoke passed; screenshots in', OUT)
