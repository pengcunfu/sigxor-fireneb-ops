#!/usr/bin/env node
/**
 * Headless-Chrome UI smoke test. Launches against an already-running databak
 * and a Chrome instance started with --remote-debugging-port=9222.
 *
 *   chrome --headless=new --remote-debugging-port=9222 --user-data-dir=/tmp/dbk \
 *          http://127.0.0.1:18090/
 *   node scripts/ui_smoke.mjs
 *
 * Screenshots land in .smoke/shots (override with SHOT_DIR).
 */

import fs from 'node:fs';
import path from 'node:path';

const BASE = (process.env.DATABAK_BASE_URL || 'http://127.0.0.1:18090').replace(/\/$/, '');
const CDP = (process.env.CDP_URL || 'http://127.0.0.1:9222').replace(/\/$/, '');
const USER = process.env.DATABAK_USER || 'admin';
const PASSWORD = process.env.DATABAK_PASSWORD || 'smoke-pass-123';
const OUT = process.env.SHOT_DIR || '.smoke/shots';

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitFor(fn, timeout = 20000) {
  const start = Date.now();
  let last;
  while (Date.now() - start < timeout) {
    try {
      const v = await fn();
      if (v) return v;
    } catch (e) { last = e; }
    await sleep(300);
  }
  throw last || new Error('timeout');
}

const targets = await waitFor(async () => {
  const res = await fetch(CDP + '/json/list');
  const list = await res.json();
  return list.find((t) => t.type === 'page' && t.url.includes(BASE)) || null;
});

console.log('target:', targets.url);
const ws = new WebSocket(targets.webSocketDebuggerUrl);
await new Promise((resolve, reject) => {
  ws.addEventListener('open', resolve, { once: true });
  ws.addEventListener('error', reject, { once: true });
});

let seq = 0;
const pending = new Map();
const errors = [];
ws.addEventListener('message', (ev) => {
  const msg = JSON.parse(ev.data);
  if (msg.id && pending.has(msg.id)) {
    const { resolve, reject } = pending.get(msg.id);
    pending.delete(msg.id);
    if (msg.error) reject(new Error(msg.error.message));
    else resolve(msg.result);
    return;
  }
  if (msg.method === 'Runtime.exceptionThrown') {
    const d = msg.params.exceptionDetails;
    errors.push('exception: ' + (d.exception?.description || d.text));
  }
  if (msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error') {
    errors.push('console: ' + msg.params.args.map((a) => a.value ?? a.description ?? '').join(' '));
  }
});

function send(method, params = {}) {
  return new Promise((resolve, reject) => {
    const id = ++seq;
    pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params }));
  });
}

async function evalJS(expression) {
  const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text);
  return r.result.value;
}

await send('Page.enable');
await send('Runtime.enable');
await send('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });

const ok = await evalJS(`(async () => {
  const res = await fetch('/api/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username: ${JSON.stringify(USER)}, password: ${JSON.stringify(PASSWORD)} }),
  });
  const data = await res.json();
  if (!res.ok) return false;
  localStorage.setItem('databak_token', data.token);
  localStorage.setItem('databak_user', JSON.stringify(data.user));
  return true;
})()`);
if (!ok) throw new Error('login failed in browser');

await send('Page.reload', { ignoreCache: true });
await sleep(1800);

const layout = await evalJS('!!document.querySelector(".layout")');
if (!layout) throw new Error('authenticated shell did not render');
console.log('PASS authenticated shell renders');

fs.mkdirSync(OUT, { recursive: true });
const routes = [
  ['overview', '#/overview'],
  ['apps', '#/apps'],
  ['app-detail', '#/apps/1'],
  ['backups', '#/backups'],
  ['probes', '#/probes'],
  ['probe-detail', '#/probes/1'],
  ['events', '#/events'],
  ['settings', '#/settings'],
];

for (const [name, hash] of routes) {
  await evalJS(`location.hash = ${JSON.stringify(hash)}`);
  await sleep(1100);
  const info = await evalJS(`(() => {
    const content = document.querySelector('.content');
    return {
      layout: !!document.querySelector('.layout'),
      text: (content ? content.innerText : document.body.innerText).slice(0, 400),
      title: document.title,
    };
  })()`);
  if (!info.layout) throw new Error(`${name}: layout missing`);
  if (/页面加载失败|出错了|无法连接服务/.test(info.text)) throw new Error(`${name}: ${info.text}`);
  if (!info.text.trim()) throw new Error(`${name}: empty content`);
  const shot = await send('Page.captureScreenshot', { format: 'png' });
  fs.writeFileSync(path.join(OUT, name + '.png'), Buffer.from(shot.data, 'base64'));
  console.log('PASS', name, '|', info.title, '|', info.text.replace(/\s+/g, ' ').slice(0, 90));
}

// Storage settings form: backend switch toggles fields, and saving the current
// local config round-trips through SQLite.
await evalJS(`location.hash = '#/settings'`);
await sleep(1000);
const toggle = await evalJS(`(() => {
  const sel = document.getElementById('storage-backend');
  if (!sel) return null;
  sel.value = 'cos';
  sel.dispatchEvent(new Event('change'));
  const cosVisible = !document.getElementById('storage-cos-fields').hidden;
  const localHidden = document.getElementById('storage-local-fields').hidden;
  sel.value = 'local';
  sel.dispatchEvent(new Event('change'));
  return {
    cosVisible,
    localHidden,
    localVisible: !document.getElementById('storage-local-fields').hidden,
  };
})()`);
if (!toggle || !toggle.cosVisible || !toggle.localHidden || !toggle.localVisible) {
  throw new Error('storage form toggle failed: ' + JSON.stringify(toggle));
}
console.log('PASS storage backend toggle');

const saved = await evalJS(`(async () => {
  const form = document.getElementById('storage-form');
  if (!form) return 'no-form';
  form.querySelector('button[type=submit]').click();
  await new Promise((r) => setTimeout(r, 1600));
  return (document.querySelector('.toast') || {}).textContent || 'no-toast';
})()`);
if (!saved.includes('存储配置已保存')) throw new Error('storage save failed: ' + saved);
console.log('PASS storage config saved from the UI');

await evalJS(`document.getElementById('storage-form').scrollIntoView({ block: 'start' })`);
await sleep(400);
const storageShot = await send('Page.captureScreenshot', { format: 'png' });
fs.writeFileSync(path.join(OUT, 'settings-storage.png'), Buffer.from(storageShot.data, 'base64'));

await evalJS(`(() => {
  const sel = document.getElementById('storage-backend');
  sel.value = 'cos';
  sel.dispatchEvent(new Event('change'));
  document.getElementById('storage-form').scrollIntoView({ block: 'start' });
})()`);
await sleep(400);
const cosShot = await send('Page.captureScreenshot', { format: 'png' });
fs.writeFileSync(path.join(OUT, 'settings-storage-cos.png'), Buffer.from(cosShot.data, 'base64'));

ws.close();
if (errors.length) {
  console.error('\nBrowser errors:');
  for (const e of errors) console.error(' -', e);
  process.exit(1);
}
console.log('\nUI smoke passed; screenshots in', OUT);
