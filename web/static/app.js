'use strict';

/* ------------------------------------------------------------------ */
/*  state + tiny helpers                                               */
/* ------------------------------------------------------------------ */

const TOKEN_KEY = 'databak_token';
const USER_KEY = 'databak_user';
const $app = document.getElementById('app');
const $toasts = document.getElementById('toasts');

const state = {
  token: localStorage.getItem(TOKEN_KEY) || '',
  user: readJSON(USER_KEY),
  siteName: 'databak',
  apps: null,
  settings: null,
};

function readJSON(key) {
  try { return JSON.parse(localStorage.getItem(key) || 'null'); } catch { return null; }
}

function esc(v) {
  return String(v ?? '').replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
}

function num(v, def = 0) {
  const n = Number(v);
  return Number.isFinite(n) ? n : def;
}

function fmtSize(n) {
  if (n === null || n === undefined || n === '') return '—';
  let x = Number(n) || 0;
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (x >= 1024 && i < units.length - 1) { x /= 1024; i += 1; }
  const text = i === 0 ? String(Math.round(x)) : x.toFixed(x >= 10 ? 1 : 2).replace(/\.0+$/, '');
  return `${text} ${units[i]}`;
}

function fmtTime(v) {
  if (!v) return '—';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleString('zh-CN', { hour12: false });
}

function fmtDate(v) {
  if (!v) return '—';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toISOString().slice(0, 10);
}

function relTime(v) {
  if (!v) return '—';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return '—';
  const diff = (Date.now() - d.getTime()) / 1000;
  if (diff < 0) return fmtTime(v);
  if (diff < 45) return '刚刚';
  if (diff < 3600) return `${Math.round(diff / 60)} 分钟前`;
  if (diff < 86400) return `${Math.round(diff / 3600)} 小时前`;
  if (diff < 86400 * 30) return `${Math.round(diff / 86400)} 天前`;
  return fmtTime(v);
}

function toast(message, type = 'ok') {
  const el = document.createElement('div');
  el.className = 'toast' + (type === 'error' ? ' error' : '');
  el.textContent = message;
  $toasts.appendChild(el);
  setTimeout(() => {
    el.style.opacity = '0';
    el.style.transition = 'opacity 180ms ease';
    setTimeout(() => el.remove(), 200);
  }, type === 'error' ? 5200 : 2600);
}

function badge(text, tone = 'muted') {
  return `<span class="badge tone-${tone}"><span class="dot"></span>${esc(text)}</span>`;
}

function toneFor(status) {
  switch (status) {
    case 'ok': case 'up': return 'ok';
    case 'error': case 'down': return 'bad';
    case 'stale': case 'unknown': return 'warn';
    default: return 'muted';
  }
}

const STATUS_LABEL = {
  ok: '正常', up: '正常', down: '异常', error: '异常', stale: '超时', unknown: '未知', disabled: '停用',
};

function statusBadge(status) {
  return badge(STATUS_LABEL[status] || status || '未知', toneFor(status));
}

const KIND_LABEL = {
  mysql_dump: 'MySQL 导出',
  postgres_dump: 'PostgreSQL 导出',
  sqlite: 'SQLite',
  archive: '归档包',
  file: '文件',
};

function kindBadge(kind) {
  return `<span class="badge tone-info">${esc(KIND_LABEL[kind] || kind)}</span>`;
}

const SEVERITY = {
  info: ['信息', 'info'],
  warning: ['警告', 'warn'],
  critical: ['严重', 'bad'],
};

function sevBadge(sev) {
  const [label, tone] = SEVERITY[sev] || [sev, 'muted'];
  return `<span class="badge tone-${tone}">${esc(label)}</span>`;
}

const EVENT_KIND = {
  probe_down: '探针异常',
  probe_up: '探针恢复',
  heartbeat_stale: '心跳超时',
  heartbeat_recovered: '心跳恢复',
  instance_error: '实例异常',
  backup_overdue: '备份逾期',
  test: '测试',
};

function eventKindLabel(kind) {
  return EVENT_KIND[kind] || kind;
}

function stat(label, value, sub, tone) {
  return `<div class="stat ${tone ? 'tone-' + tone : ''}">
    <div class="stat-label">${esc(label)}</div>
    <div class="stat-value">${esc(value)}</div>
    <div class="stat-sub">${esc(sub || '')}</div>
  </div>`;
}

function pager(total, page, per) {
  const pages = Math.max(1, Math.ceil(total / (per || 20)));
  return `<div class="pager">
    <span>共 ${total} 条 · 第 ${page} / ${pages} 页</span>
    <div class="btns">
      <button class="btn ghost sm" data-act="page" data-page="${page - 1}" ${page <= 1 ? 'disabled' : ''}>上一页</button>
      <button class="btn ghost sm" data-act="page" data-page="${page + 1}" ${page >= pages ? 'disabled' : ''}>下一页</button>
    </div>
  </div>`;
}

function parseHash() {
  const raw = location.hash.replace(/^#\/?/, '');
  const idx = raw.indexOf('?');
  const path = idx >= 0 ? raw.slice(0, idx) : raw;
  const query = idx >= 0 ? raw.slice(idx + 1) : '';
  return { seg: path.split('/').filter(Boolean), params: new URLSearchParams(query) };
}

function navigate(hash) {
  if (location.hash === hash) route();
  else location.hash = hash;
}

function setQuery(patch) {
  const { seg, params } = parseHash();
  Object.entries(patch).forEach(([k, v]) => {
    if (v === undefined || v === null || v === '') params.delete(k);
    else params.set(k, String(v));
  });
  const q = params.toString();
  navigate('#/' + seg.join('/') + (q ? '?' + q : ''));
}

function pageParams(params, defaultPer = 20) {
  const page = Math.max(1, num(params.get('page'), 1));
  const per = Math.min(100, Math.max(1, num(params.get('per'), defaultPer)));
  return { page, per };
}

function bindForm(id, handler) {
  const form = document.getElementById(id);
  if (!form) return;
  form.onsubmit = (e) => {
    e.preventDefault();
    Promise.resolve(handler(new FormData(form))).catch((err) => {
      if (err.message !== 'unauthorized') toast(err.message, 'error');
    });
  };
}

/* ------------------------------------------------------------------ */
/*  API                                                                */
/* ------------------------------------------------------------------ */

async function api(method, path, body) {
  const headers = {};
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  if (state.token) headers.Authorization = 'Bearer ' + state.token;
  let res;
  try {
    res = await fetch(path, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new Error('网络请求失败，请检查服务是否在线');
  }
  if (res.status === 401) {
    clearSession();
    renderLogin('登录已过期，请重新登录');
    throw new Error('unauthorized');
  }
  const text = await res.text();
  let data = null;
  if (text) {
    try { data = JSON.parse(text); } catch { data = null; }
  }
  if (!res.ok) throw new Error((data && data.error) || `请求失败 (${res.status})`);
  return data;
}

async function apiUpload(path, formData) {
  const headers = {};
  if (state.token) headers.Authorization = 'Bearer ' + state.token;
  let res;
  try {
    res = await fetch(path, { method: 'POST', headers, body: formData });
  } catch {
    throw new Error('网络请求失败');
  }
  if (res.status === 401) {
    clearSession();
    renderLogin('登录已过期，请重新登录');
    throw new Error('unauthorized');
  }
  const text = await res.text();
  let data = null;
  if (text) {
    try { data = JSON.parse(text); } catch { data = null; }
  }
  if (!res.ok) throw new Error((data && data.error) || `上传失败 (${res.status})`);
  return data;
}

function clearSession() {
  state.token = '';
  state.user = null;
  localStorage.removeItem(TOKEN_KEY);
  localStorage.removeItem(USER_KEY);
}

async function doLogout() {
  try { await fetch('/api/auth/logout', { method: 'POST' }); } catch { /* ignore */ }
  clearSession();
  state.apps = null;
  renderLogin();
}

async function appsCache(force = false) {
  if (!state.apps || force) {
    const d = await api('GET', '/api/apps?per=100');
    state.apps = d.items;
  }
  return state.apps;
}

function appName(id) {
  const a = (state.apps || []).find((x) => String(x.id) === String(id));
  return a ? a.name : '#' + id;
}

/* ------------------------------------------------------------------ */
/*  login / boot                                                       */
/* ------------------------------------------------------------------ */

function renderLogin(message) {
  document.title = `登录 · ${state.siteName || 'databak'}`;
  $app.innerHTML = `<div class="login-page">
    <div class="login-card">
      <div class="login-brand">
        <div class="logo">db</div>
        <div><h1>${esc(state.siteName || 'databak')}</h1><p>备份与探活管理平台</p></div>
      </div>
      <form id="login-form">
        <label>用户名<input name="username" autocomplete="username" required autofocus></label>
        <label>密码<input name="password" type="password" autocomplete="current-password" required></label>
        <div class="error-text" id="login-error">${esc(message || '')}</div>
        <button class="btn" type="submit" style="width:100%">登录</button>
      </form>
      <div class="login-foot">databak · 自托管备份与探活</div>
    </div>
  </div>`;
  const form = document.getElementById('login-form');
  const err = document.getElementById('login-error');
  form.onsubmit = async (e) => {
    e.preventDefault();
    const fd = new FormData(form);
    const btn = form.querySelector('button[type=submit]');
    btn.disabled = true;
    err.textContent = '';
    try {
      const res = await fetch('/api/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          username: String(fd.get('username') || '').trim(),
          password: String(fd.get('password') || ''),
        }),
      });
      const data = await res.json().catch(() => null);
      if (!res.ok) {
        err.textContent = (data && data.error) || '登录失败';
        btn.disabled = false;
        return;
      }
      state.token = data.token;
      state.user = data.user;
      localStorage.setItem(TOKEN_KEY, data.token);
      localStorage.setItem(USER_KEY, JSON.stringify(data.user));
      await boot();
    } catch {
      err.textContent = '无法连接服务';
      btn.disabled = false;
    }
  };
}

async function boot() {
  if (!state.token) return renderLogin();
  try {
    state.user = await api('GET', '/api/me');
    localStorage.setItem(USER_KEY, JSON.stringify(state.user));
    try {
      const settings = await api('GET', '/api/settings');
      state.settings = settings;
      if (settings.site_name) state.siteName = settings.site_name;
    } catch { /* settings are optional on boot */ }
  } catch (e) {
    if (e.message === 'unauthorized') return;
    $app.innerHTML = `<div class="login-page"><div class="login-card">
      <h2>无法连接服务</h2><p class="muted">${esc(e.message)}</p>
      <button class="btn" id="retry-btn" style="width:100%">重试</button>
    </div></div>`;
    const retry = document.getElementById('retry-btn');
    if (retry) retry.onclick = () => boot();
    return;
  }
  await route();
}

/* ------------------------------------------------------------------ */
/*  shell                                                              */
/* ------------------------------------------------------------------ */

const ICONS = {
  overview: '<svg viewBox="0 0 24 24"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>',
  apps: '<svg viewBox="0 0 24 24"><path d="M12 2.5 21 7v10l-9 4.5L3 17V7z"/><path d="M3 7l9 4.5L21 7M12 11.5v10"/></svg>',
  backups: '<svg viewBox="0 0 24 24"><rect x="3" y="7" width="18" height="13" rx="2"/><path d="M2 3.5h20V7H2zM9.5 12h5"/></svg>',
  probes: '<svg viewBox="0 0 24 24"><path d="M2.5 12h4l2.2-6 4.2 12 2.1-6h6.5"/></svg>',
  events: '<svg viewBox="0 0 24 24"><path d="M6 9a6 6 0 0 1 12 0c0 4.5 2 6 2 6H4s2-1.5 2-6"/><path d="M10 20a2.2 2.2 0 0 0 4 0"/></svg>',
  settings: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="3"/><path d="M12 2.5v3M12 18.5v3M2.5 12h3M18.5 12h3M5 5l2.1 2.1M16.9 16.9 19 19M19 5l-2.1 2.1M7.1 16.9 5 19"/></svg>',
};

const NAV = [
  { key: 'overview', href: '#/overview', label: '概览', icon: 'overview' },
  { key: 'apps', href: '#/apps', label: '应用', icon: 'apps' },
  { key: 'backups', href: '#/backups', label: '备份库', icon: 'backups' },
  { key: 'probes', href: '#/probes', label: '探针', icon: 'probes' },
  { key: 'events', href: '#/events', label: '事件', icon: 'events' },
  { key: 'settings', href: '#/settings', label: '设置', icon: 'settings' },
];

function activeKey(seg) {
  if (!seg.length || seg[0] === 'overview') return 'overview';
  if (seg[0] === 'apps') return 'apps';
  if (seg[0] === 'backups') return 'backups';
  if (seg[0] === 'probes') return 'probes';
  if (seg[0] === 'events') return 'events';
  if (seg[0] === 'settings') return 'settings';
  return 'overview';
}

function icon(name) {
  return `<span class="ico">${ICONS[name] || ''}</span>`;
}

function shell(seg, title, content) {
  const active = activeKey(seg);
  document.title = `${title} · ${state.siteName}`;
  const nav = NAV.map((n) => `<a href="${n.href}" class="${n.key === active ? 'active' : ''}">${icon(n.icon)}<span>${esc(n.label)}</span></a>`).join('');
  const user = state.user ? (state.user.displayName || state.user.username) : '';
  $app.innerHTML = `<div class="layout">
    <aside class="sidebar">
      <div class="brand"><div class="logo">db</div><div><strong>databak</strong><small>${esc(state.siteName)}</small></div></div>
      <nav class="nav">${nav}</nav>
      <div class="side-foot">备份与探活 · 自托管</div>
    </aside>
    <div class="main">
      <header class="topbar">
        <div class="crumb">${esc(title)}</div>
        <div class="top-actions">
          <span class="user">${esc(user)}</span>
          <button class="btn ghost sm" data-act="refresh">刷新</button>
          <button class="btn ghost sm" data-act="logout">退出</button>
        </div>
      </header>
      <main class="content">${content}</main>
    </div>
  </div>`;
}

/* ------------------------------------------------------------------ */
/*  router                                                             */
/* ------------------------------------------------------------------ */

async function route() {
  if (!state.token) return renderLogin();
  const { seg, params } = parseHash();
  try {
    if (!seg.length || seg[0] === 'overview') return await renderOverview();
    switch (seg[0]) {
      case 'apps':
        return seg[1] ? await renderAppDetail(Number(seg[1])) : await renderApps(params);
      case 'backups':
        return await renderBackups(params);
      case 'probes':
        return seg[1] ? await renderProbeDetail(Number(seg[1])) : await renderProbes(params);
      case 'events':
        return await renderEvents(params);
      case 'settings':
        return await renderSettings();
      default:
        return await renderOverview();
    }
  } catch (e) {
    if (e.message === 'unauthorized') return;
    shell(seg, '出错了', `<div class="panel"><div class="empty">${esc(e.message)}</div></div>`);
  }
}

/* ------------------------------------------------------------------ */
/*  overview                                                           */
/* ------------------------------------------------------------------ */

async function renderOverview() {
  const d = await api('GET', '/api/overview');
  const hb = d.heartbeats || { ok: 0, error: 0, stale: 0 };
  const pr = d.probes || { up: 0, down: 0, unknown: 0 };
  const hbTotal = hb.ok + hb.error + hb.stale;
  const prTotal = pr.up + pr.down + pr.unknown;

  const cards = [
    stat('应用', d.apps.total, `${d.apps.enabled} 个启用`, 'info'),
    stat('在线实例', hb.ok, `共 ${hbTotal} 个实例`, hbTotal === 0 ? 'muted' : hb.ok > 0 ? 'ok' : 'warn'),
    stat('探针异常', pr.down, `共 ${prTotal} 个探针`, pr.down > 0 ? 'bad' : 'ok'),
    stat('备份文件', d.backups.total, fmtSize(d.backups.size), 'info'),
    stat('近 24h 备份', d.backups.last24h, fmtSize(d.backups.sizeLast24h), 'ok'),
    stat('未确认事件', d.events.unacked, '需要处理', d.events.unacked > 0 ? 'warn' : 'muted'),
  ].join('');

  const summaries = d.appSummaries.map((s) => {
    const a = s.app;
    const p = s.probes || {};
    const h = s.heartbeats || {};
    const latest = s.latestBackup;
    const issues = [];
    if ((p.down || 0) > 0) issues.push(`<span class="badge tone-bad">${p.down} 探针异常</span>`);
    if ((h.stale || 0) > 0) issues.push(`<span class="badge tone-warn">${h.stale} 心跳超时</span>`);
    if ((h.error || 0) > 0) issues.push(`<span class="badge tone-bad">${h.error} 实例异常</span>`);
    if (s.backupOverdue) issues.push('<span class="badge tone-warn">备份逾期</span>');
    if (!a.enabled) issues.push('<span class="badge tone-muted">已停用</span>');
    if (!issues.length) issues.push('<span class="badge tone-ok">正常</span>');
    return `<tr>
      <td><a class="link" href="#/apps/${a.id}">${esc(a.name)}</a><div class="small muted mono">${esc(a.slug)}</div></td>
      <td>${esc(a.server || '—')}</td>
      <td class="nowrap">${p.up || 0} 正常 / <span class="${(p.down || 0) > 0 ? '' : 'muted'}">${p.down || 0} 异常</span></td>
      <td class="nowrap">${h.ok || 0} / ${h.stale || 0} / ${h.error || 0}</td>
      <td class="nowrap">${latest ? `${fmtTime(latest.createdAt)}<div class="small muted">${fmtSize(latest.size)}</div>` : '<span class="muted">暂无</span>'}</td>
      <td>${issues.join(' ')}</td>
    </tr>`;
  }).join('');

  const names = new Map(d.appSummaries.map((s) => [s.app.id, s.app.name]));
  const events = d.recentEvents.map((e) => `<tr>
    <td class="nowrap muted small">${fmtTime(e.createdAt)}</td>
    <td>${sevBadge(e.severity)}</td>
    <td>${esc(e.title)}<div class="small muted">${esc(e.message || '')}</div></td>
    <td>${esc(names.get(e.appId) || '—')}</td>
    <td>${e.acknowledged ? '<span class="muted small">已确认</span>' : '<span class="badge tone-warn">待确认</span>'}</td>
  </tr>`).join('');

  const html = `
    <div class="stats">${cards}</div>
    <div class="panel">
      <div class="panel-head"><div class="panel-title">应用健康总览</div><a class="link small" href="#/apps">管理应用</a></div>
      <div class="table-wrap"><table class="table">
        <thead><tr><th>应用</th><th>服务器</th><th>探针</th><th>实例 (正常/超时/异常)</th><th>最近备份</th><th>状态</th></tr></thead>
        <tbody>${summaries || '<tr><td colspan="6" class="empty">还没有应用，先去“应用”页创建一个。</td></tr>'}</tbody>
      </table></div>
    </div>
    <div class="panel">
      <div class="panel-head"><div class="panel-title">最近事件</div><a class="link small" href="#/events">全部事件</a></div>
      <div class="table-wrap"><table class="table">
        <thead><tr><th>时间</th><th>级别</th><th>内容</th><th>应用</th><th>状态</th></tr></thead>
        <tbody>${events || '<tr><td colspan="5" class="empty">暂无事件。</td></tr>'}</tbody>
      </table></div>
    </div>`;
  shell([], '概览', html);
}

/* ------------------------------------------------------------------ */
/*  apps                                                               */
/* ------------------------------------------------------------------ */

async function renderApps(params) {
  const { page, per } = pageParams(params);
  const q = params.get('q') || '';
  const enabled = params.get('enabled') || '';
  const qs = new URLSearchParams();
  qs.set('page', String(page));
  qs.set('per', String(per));
  if (q) qs.set('q', q);
  if (enabled) qs.set('enabled', enabled);
  const d = await api('GET', '/api/apps?' + qs.toString());

  const rows = d.items.map((a) => `<tr>
    <td><a class="link" href="#/apps/${a.id}">${esc(a.name)}</a><div class="small muted mono">${esc(a.slug)}</div></td>
    <td>${esc(a.server || '—')}</td>
    <td>${a.enabled ? badge('启用', 'ok') : badge('停用', 'muted')}</td>
    <td class="nowrap">${a.heartbeatTimeoutSec ? a.heartbeatTimeoutSec + ' 秒' : '不检测'}</td>
    <td class="nowrap">${a.retentionMaxCount || 0} 份 / ${a.retentionMaxAgeDays || 0} 天</td>
    <td class="nowrap">${a.expectedBackupHours ? a.expectedBackupHours + ' 小时' : '不检测'}</td>
    <td class="nowrap muted small">${fmtTime(a.createdAt)}</td>
    <td><div class="row-actions">
      <a class="btn ghost sm" href="#/apps/${a.id}">查看</a>
      ${a.enabled
        ? `<button class="btn danger sm" data-act="app-archive" data-id="${a.id}">停用</button>`
        : `<button class="btn ghost sm" data-act="app-enable" data-id="${a.id}">启用</button>`}
    </div></td>
  </tr>`).join('');

  const html = `
    <div class="toolbar">
      <form class="filter-form" id="apps-filter">
        <label>搜索<input name="q" value="${esc(q)}" placeholder="名称 / slug / 服务器"></label>
        <label>状态<select name="enabled">
          <option value="">全部</option>
          <option value="true" ${enabled === 'true' ? 'selected' : ''}>启用</option>
          <option value="false" ${enabled === 'false' ? 'selected' : ''}>停用</option>
        </select></label>
        <button class="btn" type="submit">筛选</button>
        <button class="btn ghost" type="button" data-act="reset-filters">重置</button>
      </form>
      <button class="btn" data-act="app-create">新建应用</button>
    </div>
    <div class="panel"><div class="panel-body flush">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>应用</th><th>服务器</th><th>状态</th><th>心跳超时</th><th>保留策略</th><th>备份预期</th><th>创建时间</th><th>操作</th></tr></thead>
        <tbody>${rows || '<tr><td colspan="8" class="empty">还没有应用。</td></tr>'}</tbody>
      </table></div>
      ${pager(d.total, page, per)}
    </div></div>`;
  shell(['apps'], '应用', html);
  bindForm('apps-filter', (fd) => setQuery({
    q: String(fd.get('q') || '').trim(),
    enabled: String(fd.get('enabled') || ''),
    page: 1,
  }));
}

async function renderAppDetail(id) {
  if (!id) return navigate('#/apps');
  const [app, keys, hbs, probes, backups, storage] = await Promise.all([
    api('GET', `/api/apps/${id}`),
    api('GET', `/api/apps/${id}/keys`),
    api('GET', `/api/apps/${id}/heartbeats`),
    api('GET', `/api/apps/${id}/probes`),
    api('GET', `/api/backups?appId=${id}&per=10`),
    api('GET', '/api/storage'),
  ]);
  await appsCache();

  const tags = (app.tags || []).map((t) => `<span class="chip">${esc(t)}</span>`).join('') || '<span class="muted">—</span>';
  const keyRows = keys.items.map((k) => `<tr>
    <td class="mono">${esc(k.prefix)}…</td>
    <td>${esc(k.name)}</td>
    <td class="nowrap muted small">${k.lastUsedAt ? fmtTime(k.lastUsedAt) : '从未使用'}</td>
    <td>${k.revokedAt ? badge('已吊销', 'muted') : badge('有效', 'ok')}</td>
    <td class="nowrap muted small">${fmtTime(k.createdAt)}</td>
    <td>${k.revokedAt ? '' : `<button class="btn danger sm" data-act="key-revoke" data-app="${id}" data-id="${k.id}">吊销</button>`}</td>
  </tr>`).join('');

  const hbRows = hbs.items.map((h) => `<tr>
    <td class="mono">${esc(h.instance)}</td>
    <td>${esc(h.name || '—')}</td>
    <td>${esc(h.hostname || '—')}</td>
    <td>${esc(h.version || '—')}</td>
    <td>${statusBadge(h.status)}</td>
    <td class="nowrap" title="${esc(fmtTime(h.lastSeen))}">${relTime(h.lastSeen)}</td>
    <td class="small muted">${esc(h.message || '—')}</td>
  </tr>`).join('');

  const probeRows = probes.items.map((p) => `<tr>
    <td>${esc(p.name)}<div class="small muted mono">${esc(p.kind)} · ${esc(p.target)}</div></td>
    <td>${statusBadge(p.enabled ? p.status : 'disabled')}</td>
    <td class="nowrap">${p.intervalSec} 秒</td>
    <td class="nowrap">${p.consecutiveFailures} / ${p.failureThreshold}</td>
    <td class="nowrap" title="${esc(fmtTime(p.lastCheckedAt))}">${p.lastCheckedAt ? relTime(p.lastCheckedAt) : '未检查'}</td>
    <td class="nowrap">${p.lastCheckedAt ? p.lastLatencyMs + ' ms' : '—'}</td>
    <td><div class="row-actions">
      <button class="btn ghost sm" data-act="probe-check" data-id="${p.id}">检查</button>
      <a class="btn ghost sm" href="#/probes/${p.id}">结果</a>
      <button class="btn ghost sm" data-act="probe-edit" data-id="${p.id}">编辑</button>
    </div></td>
  </tr>`).join('');

  const backupRows = backups.items.map((b) => `<tr>
    <td>${esc(b.filename)}<div class="small muted">${esc(b.note || '')}</div></td>
    <td>${kindBadge(b.kind)}</td>
    <td class="nowrap">${fmtSize(b.size)}</td>
    <td class="nowrap muted small">${fmtTime(b.createdAt)}</td>
    <td><div class="row-actions">
      <a class="btn ghost sm" href="${esc(b.downloadUrl)}">下载</a>
      <button class="btn danger sm" data-act="backup-delete" data-id="${b.id}">删除</button>
    </div></td>
  </tr>`).join('');

  const base = location.origin;
  const keyHint = '<你的 API Key>';
  const snippets = [
    ['上传备份', uploadSnippet(base, keyHint, !!(storage && storage.directUpload))],
    ['上报心跳', `curl -X POST '${base}/api/v1/heartbeat' \\
  -H 'X-API-Key: ${keyHint}' \\
  -H 'Content-Type: application/json' \\
  -d '{"instance":"web-1","status":"ok"}'`],
    ['查询状态', `curl '${base}/api/v1/status' -H 'X-API-Key: ${keyHint}'`],
  ].map(([title, code]) => `<div class="code-head"><span>${esc(title)}</span><button class="btn ghost sm" data-act="copy" data-copy="${esc(code)}">复制</button></div><pre class="code">${esc(code)}</pre>`).join('');

  const html = `
    <div class="panel"><div class="panel-body">
      <div class="toolbar" style="margin-bottom:0">
        <div>
          <h2 style="margin:0 0 4px">${esc(app.name)} ${app.enabled ? badge('启用', 'ok') : badge('停用', 'muted')}</h2>
          <div class="muted small"><span class="mono">${esc(app.slug)}</span> · ${esc(app.server || '未填写服务器')}</div>
        </div>
        <div class="row-actions">
          <a class="btn ghost" href="#/apps">返回</a>
          <button class="btn ghost" data-act="app-edit" data-id="${id}">编辑</button>
          ${app.enabled
            ? `<button class="btn danger" data-act="app-archive" data-id="${id}">停用</button>`
            : `<button class="btn" data-act="app-enable" data-id="${id}">启用</button>`}
        </div>
      </div>
    </div></div>

    <div class="panel"><div class="panel-head"><div class="panel-title">基本信息</div></div><div class="panel-body">
      <div class="grid2">
        <dl class="kv">
          <dt>描述</dt><dd>${esc(app.description || '—')}</dd>
          <dt>标签</dt><dd>${tags}</dd>
          <dt>心跳超时</dt><dd>${app.heartbeatTimeoutSec ? app.heartbeatTimeoutSec + ' 秒' : '不检测'}</dd>
          <dt>创建时间</dt><dd>${fmtTime(app.createdAt)}</dd>
        </dl>
        <dl class="kv">
          <dt>保留份数</dt><dd>${app.retentionMaxCount || '不限制'}</dd>
          <dt>保留天数</dt><dd>${app.retentionMaxAgeDays || '不限制'}</dd>
          <dt>备份预期</dt><dd>${app.expectedBackupHours ? '每 ' + app.expectedBackupHours + ' 小时' : '不检测'}</dd>
          <dt>最近更新</dt><dd>${fmtTime(app.updatedAt)}</dd>
        </dl>
      </div>
    </div></div>

    <div class="panel"><div class="panel-head"><div class="panel-title">API 密钥</div><button class="btn sm" data-act="key-create" data-app="${id}">新建密钥</button></div>
      <div class="table-wrap"><table class="table">
        <thead><tr><th>前缀</th><th>名称</th><th>最近使用</th><th>状态</th><th>创建时间</th><th></th></tr></thead>
        <tbody>${keyRows || '<tr><td colspan="6" class="empty">还没有密钥，新建后即可让应用接入。</td></tr>'}</tbody>
      </table></div>
    </div>

    <div class="panel"><div class="panel-head"><div class="panel-title">接入示例</div><a class="link small" href="/api/openapi.yaml" target="_blank" rel="noreferrer">OpenAPI 文档</a></div>
      <div class="panel-body">${snippets}</div>
    </div>

    <div class="panel"><div class="panel-head"><div class="panel-title">心跳实例</div><button class="btn ghost sm" data-act="refresh">刷新</button></div>
      <div class="table-wrap"><table class="table">
        <thead><tr><th>实例</th><th>名称</th><th>主机</th><th>版本</th><th>状态</th><th>最后上报</th><th>消息</th></tr></thead>
        <tbody>${hbRows || '<tr><td colspan="7" class="empty">暂无心跳。应用上报后会显示在这里。</td></tr>'}</tbody>
      </table></div>
    </div>

    <div class="panel"><div class="panel-head"><div class="panel-title">探针</div><button class="btn sm" data-act="probe-create" data-app="${id}">新建探针</button></div>
      <div class="table-wrap"><table class="table">
        <thead><tr><th>名称 / 目标</th><th>状态</th><th>间隔</th><th>失败</th><th>最后检查</th><th>延迟</th><th>操作</th></tr></thead>
        <tbody>${probeRows || '<tr><td colspan="7" class="empty">还没有探针。</td></tr>'}</tbody>
      </table></div>
    </div>

    <div class="panel"><div class="panel-head"><div class="panel-title">备份</div><div class="row-actions"><button class="btn ghost sm" data-act="upload-open" data-app="${id}">上传备份</button><a class="link small" href="#/backups?appId=${id}">查看全部</a></div></div>
      <div class="table-wrap"><table class="table">
        <thead><tr><th>文件</th><th>类型</th><th>大小</th><th>时间</th><th>操作</th></tr></thead>
        <tbody>${backupRows || '<tr><td colspan="5" class="empty">暂无备份。</td></tr>'}</tbody>
      </table></div>
    </div>`;
  shell(['apps', String(id)], '应用详情', html);
}

/* ------------------------------------------------------------------ */
/*  backups                                                            */
/* ------------------------------------------------------------------ */

async function renderBackups(params) {
  await appsCache();
  const { page, per } = pageParams(params);
  const qs = new URLSearchParams();
  qs.set('page', String(page));
  qs.set('per', String(per));
  ['appId', 'kind', 'q', 'from', 'to'].forEach((k) => {
    const v = params.get(k);
    if (v) qs.set(k, v);
  });
  const d = await api('GET', '/api/backups?' + qs.toString());

  const rows = d.items.map((b) => `<tr>
    <td><span class="mono small">#${b.id}</span><div>${esc(b.filename)}</div><div class="small muted">${esc(b.note || '')}</div></td>
    <td><a class="link" href="#/apps/${b.appId}">${esc(appName(b.appId))}</a></td>
    <td>${kindBadge(b.kind)}</td>
    <td class="nowrap">${fmtSize(b.size)}</td>
    <td class="nowrap mono small" title="${esc(b.sha256)}">${esc((b.sha256 || '').slice(0, 12))}…</td>
    <td>${esc(b.source || '—')}</td>
    <td class="nowrap muted small">${fmtTime(b.createdAt)}</td>
    <td><div class="row-actions">
      <a class="btn ghost sm" href="${esc(b.downloadUrl)}">下载</a>
      <button class="btn danger sm" data-act="backup-delete" data-id="${b.id}">删除</button>
    </div></td>
  </tr>`).join('');

  const appOptions = `<option value="">全部应用</option>` + (state.apps || []).map((a) => `<option value="${a.id}" ${params.get('appId') === String(a.id) ? 'selected' : ''}>${esc(a.name)}</option>`).join('');
  const kindOptions = ['', 'mysql_dump', 'postgres_dump', 'sqlite', 'archive', 'file'].map((k) => `<option value="${k}" ${params.get('kind') === k ? 'selected' : ''}>${k ? esc(KIND_LABEL[k]) : '全部类型'}</option>`).join('');

  const html = `
    <div class="toolbar">
      <form class="filter-form" id="backups-filter">
        <label>应用<select name="appId">${appOptions}</select></label>
        <label>类型<select name="kind">${kindOptions}</select></label>
        <label class="wide">搜索<input name="q" value="${esc(params.get('q') || '')}" placeholder="文件名 / 备注 / 来源"></label>
        <label>开始日期<input type="date" name="from" value="${esc(params.get('from') || '')}"></label>
        <label>结束日期<input type="date" name="to" value="${esc(params.get('to') || '')}"></label>
        <button class="btn" type="submit">筛选</button>
        <button class="btn ghost" type="button" data-act="reset-filters">重置</button>
      </form>
    </div>
    <div class="panel">
      <div class="panel-head"><div class="panel-title">备份列表</div><button class="btn sm" data-act="upload-open">上传备份</button></div>
      <div class="panel-body flush">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>文件</th><th>应用</th><th>类型</th><th>大小</th><th>SHA-256</th><th>来源</th><th>时间</th><th>操作</th></tr></thead>
        <tbody>${rows || '<tr><td colspan="8" class="empty">没有匹配的备份。</td></tr>'}</tbody>
      </table></div>
      ${pager(d.total, page, per)}
      </div>
    </div>`;
  shell(['backups'], '备份库', html);
  bindForm('backups-filter', (fd) => setQuery({
    appId: String(fd.get('appId') || ''),
    kind: String(fd.get('kind') || ''),
    q: String(fd.get('q') || '').trim(),
    from: String(fd.get('from') || ''),
    to: String(fd.get('to') || ''),
    page: 1,
  }));
}

/* ------------------------------------------------------------------ */
/*  probes                                                             */
/* ------------------------------------------------------------------ */

async function renderProbes(params) {
  await appsCache();
  const { page, per } = pageParams(params);
  const appId = params.get('appId') || '';
  const qs = new URLSearchParams();
  qs.set('page', String(page));
  qs.set('per', String(per));
  if (appId) qs.set('appId', appId);
  const d = await api('GET', '/api/probes?' + qs.toString());

  const rows = d.items.map((p) => `<tr>
    <td>${esc(p.name)}<div class="small muted mono">${esc(p.target)}</div></td>
    <td>${p.appId ? `<a class="link" href="#/apps/${p.appId}">${esc(appName(p.appId))}</a>` : '<span class="muted">—</span>'}</td>
    <td>${esc(p.kind)}</td>
    <td>${statusBadge(p.enabled ? p.status : 'disabled')}</td>
    <td class="nowrap">${p.intervalSec} 秒</td>
    <td class="nowrap">${p.consecutiveFailures} / ${p.failureThreshold}</td>
    <td class="nowrap" title="${esc(fmtTime(p.lastCheckedAt))}">${p.lastCheckedAt ? relTime(p.lastCheckedAt) : '未检查'}</td>
    <td class="nowrap">${p.lastCheckedAt ? p.lastLatencyMs + ' ms' : '—'}</td>
    <td><div class="row-actions">
      <button class="btn ghost sm" data-act="probe-check" data-id="${p.id}">检查</button>
      <a class="btn ghost sm" href="#/probes/${p.id}">结果</a>
      <button class="btn ghost sm" data-act="probe-edit" data-id="${p.id}">编辑</button>
      <button class="btn danger sm" data-act="probe-delete" data-id="${p.id}">删除</button>
    </div></td>
  </tr>`).join('');

  const appOptions = `<option value="">全部应用</option>` + (state.apps || []).map((a) => `<option value="${a.id}" ${appId === String(a.id) ? 'selected' : ''}>${esc(a.name)}</option>`).join('');

  const html = `
    <div class="toolbar">
      <form class="filter-form" id="probes-filter">
        <label>应用<select name="appId">${appOptions}</select></label>
        <button class="btn" type="submit">筛选</button>
        <button class="btn ghost" type="button" data-act="reset-filters">重置</button>
      </form>
      <button class="btn" data-act="probe-create">新建探针</button>
    </div>
    <div class="panel"><div class="panel-body flush">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>名称 / 目标</th><th>应用</th><th>类型</th><th>状态</th><th>间隔</th><th>失败</th><th>最后检查</th><th>延迟</th><th>操作</th></tr></thead>
        <tbody>${rows || '<tr><td colspan="9" class="empty">还没有探针。</td></tr>'}</tbody>
      </table></div>
      ${pager(d.total, page, per)}
    </div></div>`;
  shell(['probes'], '探针', html);
  bindForm('probes-filter', (fd) => setQuery({ appId: String(fd.get('appId') || ''), page: 1 }));
}

async function renderProbeDetail(id) {
  if (!id) return navigate('#/probes');
  const { params } = parseHash();
  const { page, per } = pageParams(params);
  const [p, results] = await Promise.all([
    api('GET', `/api/probes/${id}`),
    api('GET', `/api/probes/${id}/results?page=${page}&per=${per}`),
  ]);
  await appsCache();

  const rows = results.items.map((r) => `<tr>
    <td class="nowrap muted small">${fmtTime(r.checkedAt)}</td>
    <td>${r.ok ? badge('成功', 'ok') : badge('失败', 'bad')}</td>
    <td class="nowrap">${r.statusCode || '—'}</td>
    <td class="nowrap">${r.latencyMs} ms</td>
    <td class="small muted">${esc(r.error || '—')}</td>
  </tr>`).join('');

  const html = `
    <div class="toolbar">
      <a class="btn ghost" href="#/probes">返回</a>
      <div class="row-actions">
        <button class="btn" data-act="probe-check" data-id="${p.id}">立即检查</button>
        <button class="btn ghost" data-act="probe-edit" data-id="${p.id}">编辑</button>
        <button class="btn danger" data-act="probe-delete" data-id="${p.id}">删除</button>
      </div>
    </div>
    <div class="panel"><div class="panel-head"><div class="panel-title">${esc(p.name)} ${statusBadge(p.enabled ? p.status : 'disabled')}</div></div><div class="panel-body">
      <div class="grid2">
        <dl class="kv">
          <dt>应用</dt><dd>${p.appId ? `<a class="link" href="#/apps/${p.appId}">${esc(appName(p.appId))}</a>` : '—'}</dd>
          <dt>类型</dt><dd>${esc(p.kind)} ${esc(p.method || '')}</dd>
          <dt>目标</dt><dd class="mono small">${esc(p.target)}</dd>
          <dt>期望状态码</dt><dd>${p.expectedStatus || '2xx / 3xx'}</dd>
        </dl>
        <dl class="kv">
          <dt>检查间隔</dt><dd>${p.intervalSec} 秒</dd>
          <dt>超时</dt><dd>${p.timeoutMs} ms</dd>
          <dt>失败阈值</dt><dd>${p.failureThreshold} 次</dd>
          <dt>最近延迟</dt><dd>${p.lastCheckedAt ? p.lastLatencyMs + ' ms' : '—'}</dd>
          <dt>最近成功</dt><dd>${p.lastOkAt ? fmtTime(p.lastOkAt) : '—'}</dd>
        </dl>
      </div>
      ${p.lastError ? `<p class="small error-text" style="min-height:0">最近错误：${esc(p.lastError)}</p>` : ''}
    </div></div>
    <div class="panel"><div class="panel-head"><div class="panel-title">检查记录</div></div>
      <div class="table-wrap"><table class="table">
        <thead><tr><th>时间</th><th>结果</th><th>状态码</th><th>延迟</th><th>错误</th></tr></thead>
        <tbody>${rows || '<tr><td colspan="5" class="empty">还没有检查记录。</td></tr>'}</tbody>
      </table></div>
      ${pager(results.total, page, per)}
    </div>`;
  shell(['probes', String(id)], '探针详情', html);
}

/* ------------------------------------------------------------------ */
/*  events                                                             */
/* ------------------------------------------------------------------ */

async function renderEvents(params) {
  await appsCache();
  const { page, per } = pageParams(params);
  const qs = new URLSearchParams();
  qs.set('page', String(page));
  qs.set('per', String(per));
  ['severity', 'acknowledged', 'kind', 'appId'].forEach((k) => {
    const v = params.get(k);
    if (v) qs.set(k, v);
  });
  const d = await api('GET', '/api/events?' + qs.toString());

  const rows = d.items.map((e) => `<tr>
    <td class="nowrap muted small">${fmtTime(e.createdAt)}</td>
    <td>${sevBadge(e.severity)}</td>
    <td>${esc(e.title)}<div class="small muted">${esc(e.message || '')}</div></td>
    <td><span class="chip">${esc(eventKindLabel(e.kind))}</span></td>
    <td>${e.appId ? `<a class="link" href="#/apps/${e.appId}">${esc(appName(e.appId))}</a>` : '—'}</td>
    <td>${e.acknowledged ? '<span class="muted small">已确认</span>' : '<span class="badge tone-warn">待确认</span>'}</td>
    <td>${e.acknowledged ? '' : `<button class="btn ghost sm" data-act="event-ack" data-id="${e.id}">确认</button>`}</td>
  </tr>`).join('');

  const sevOptions = ['', 'info', 'warning', 'critical'].map((s) => `<option value="${s}" ${params.get('severity') === s ? 'selected' : ''}>${s ? esc(SEVERITY[s][0]) : '全部级别'}</option>`).join('');
  const ackOptions = ['', 'false', 'true'].map((s) => `<option value="${s}" ${params.get('acknowledged') === s ? 'selected' : ''}>${s === '' ? '全部状态' : s === 'false' ? '待确认' : '已确认'}</option>`).join('');
  const kindOptions = ['', ...Object.keys(EVENT_KIND)].map((k) => `<option value="${k}" ${params.get('kind') === k ? 'selected' : ''}>${k ? esc(EVENT_KIND[k]) : '全部类型'}</option>`).join('');

  const html = `
    <div class="toolbar">
      <form class="filter-form" id="events-filter">
        <label>级别<select name="severity">${sevOptions}</select></label>
        <label>状态<select name="acknowledged">${ackOptions}</select></label>
        <label>类型<select name="kind">${kindOptions}</select></label>
        <button class="btn" type="submit">筛选</button>
        <button class="btn ghost" type="button" data-act="reset-filters">重置</button>
      </form>
      <button class="btn ghost" data-act="events-ack-all">全部确认</button>
    </div>
    <div class="panel"><div class="panel-body flush">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>时间</th><th>级别</th><th>内容</th><th>类型</th><th>应用</th><th>状态</th><th></th></tr></thead>
        <tbody>${rows || '<tr><td colspan="7" class="empty">没有匹配的事件。</td></tr>'}</tbody>
      </table></div>
      ${pager(d.total, page, per)}
    </div></div>`;
  shell(['events'], '事件', html);
  bindForm('events-filter', (fd) => setQuery({
    severity: String(fd.get('severity') || ''),
    acknowledged: String(fd.get('acknowledged') || ''),
    kind: String(fd.get('kind') || ''),
    page: 1,
  }));
}

/* ------------------------------------------------------------------ */
/*  settings                                                           */
/* ------------------------------------------------------------------ */

async function renderSettings() {
  const [s, storage] = await Promise.all([
    api('GET', '/api/settings'),
    api('GET', '/api/storage/config'),
  ]);
  state.settings = s;
  const cos = storage.cos || {};
  const info = storage.info || {};
  const storageForm = `<form id="storage-form">
    <div class="panel">
      <div class="panel-head"><div class="panel-title">备份存储</div><span class="badge tone-info">${info.kind === 'cos' ? '腾讯云 COS' : '本地文件系统'}</span></div>
      <div class="panel-body">
        ${storage.error ? `<p class="error-text" style="min-height:0">当前存储未就绪：${esc(storage.error)}</p>` : ''}
        <div class="grid2">
          <label>存储后端<select name="backend" id="storage-backend">
            <option value="local" ${storage.backend === 'local' ? 'selected' : ''}>本地文件系统（开发 / 单机）</option>
            <option value="cos" ${storage.backend === 'cos' ? 'selected' : ''}>腾讯云 COS（推荐）</option>
          </select></label>
          <label>下载预签名有效期（秒）<input type="number" min="30" max="3600" name="presignTtlSeconds" value="${esc(cos.presignTtlSeconds || 300)}"></label>
        </div>

        <div id="storage-local-fields">
          <label>本地目录<input name="localDir" value="${esc(storage.localDir || '')}" placeholder="./data/blobs"></label>
          <div class="hint">本地模式下列表与下载都经过 Go 进程，适合开发或单机试用。</div>
        </div>

        <div id="storage-cos-fields">
          <div class="grid2">
            <label>SecretId<input name="secretId" value="${esc(cos.secretId || '')}" autocomplete="off"></label>
            <label>SecretKey<input type="password" name="secretKey" value="" autocomplete="new-password" placeholder="${cos.secretKeySet ? '已保存，留空则不修改' : '请输入 SecretKey'}"></label>
            <label>存储桶<input name="bucket" value="${esc(cos.bucket || '')}" placeholder="databak-1250000000"></label>
            <label>地域<input name="region" value="${esc(cos.region || 'ap-guangzhou')}" placeholder="ap-guangzhou"></label>
            <label>Endpoint（可选）<input name="endpoint" value="${esc(cos.endpoint || '')}" placeholder="cos.accelerate.myqcloud.com"></label>
            <label>对象前缀<input name="prefix" value="${esc(cos.prefix || '')}" placeholder="databak/"></label>
            <label>服务端加密（可选）<select name="sse">
              <option value="" ${!cos.sse ? 'selected' : ''}>不加密</option>
              <option value="AES256" ${cos.sse === 'AES256' ? 'selected' : ''}>AES256（COS 托管密钥）</option>
            </select></label>
            <label>存储类型（可选）<select name="storageClass">
              ${['', 'STANDARD', 'STANDARD_IA', 'ARCHIVE', 'DEEP_ARCHIVE'].map((v) => `<option value="${v}" ${cos.storageClass === v ? 'selected' : ''}>${v || '标准（默认）'}</option>`).join('')}
            </select></label>
          </div>
          <div class="hint">SecretKey 只保存在 SQLite，读取接口会隐藏；保存后立即生效，新上传的备份写入该桶。</div>
          <div class="hint">COS 后端使用直传：应用脚本和后台页面把文件直接写入存储桶，平台只保存元数据，不占用服务器带宽。浏览器直传需要在桶上配置 CORS：允许本站点来源、方法 PUT、请求头 Content-Type（启用加密或存储类型时还需 x-cos-server-side-encryption、x-cos-storage-class）。</div>
        </div>

        <div class="hint">当前生效：${esc(info.kind === 'cos' ? '腾讯云 COS' : '本地文件系统')} · ${esc(info.location || '未就绪')}${info.prefix ? ` · 前缀 ${esc(info.prefix)}` : ''}${info.presigned ? ` · 下载走预签名（${info.presignTtlSeconds} 秒）` : ''}${info.directUpload ? ' · 上传直传，不经过平台' : ''}</div>
        <div class="row-actions">
          <button class="btn" type="submit">保存存储配置</button>
          <button class="btn ghost" type="button" data-act="storage-test">测试存储读写</button>
        </div>
        <div class="hint" style="margin-top:12px">已有备份时，切换后端 / 桶 / 地域 / 前缀会被拒绝，避免旧备份下载失效；仅更换密钥、加密方式、存储类型不受影响。</div>
      </div>
    </div>
  </form>`;
  const html = `
    <form id="settings-form">
      <div class="panel"><div class="panel-head"><div class="panel-title">站点</div></div><div class="panel-body">
        <label>站点名称<input name="site_name" value="${esc(s.site_name || 'databak')}"></label>
      </div></div>

      <div class="panel"><div class="panel-head"><div class="panel-title">通知</div></div><div class="panel-body">
        <div class="grid2">
          <label>启用通知<select name="notify_enabled">
            <option value="true" ${s.notify_enabled !== 'false' ? 'selected' : ''}>启用</option>
            <option value="false" ${s.notify_enabled === 'false' ? 'selected' : ''}>关闭</option>
          </select></label>
          <label>最低级别<select name="notify_min_severity">
            ${['info', 'warning', 'critical'].map((v) => `<option value="${v}" ${s.notify_min_severity === v ? 'selected' : ''}>${esc(SEVERITY[v][0])}</option>`).join('')}
          </select></label>
        </div>
        <label>Webhook URL<input name="webhook_url" value="${esc(s.webhook_url || '')}" placeholder="https://example.com/hooks/databak"></label>
        <div class="hint">事件产生后异步 POST JSON 到该地址；4xx 视为拒收，5xx 与网络错误会自动重试。</div>
        <button type="button" class="btn ghost" data-act="settings-test">发送测试通知</button>
      </div></div>

      <div class="panel"><div class="panel-head"><div class="panel-title">数据保留</div></div><div class="panel-body">
        <div class="grid2">
          <label>探针结果保留天数<input type="number" min="0" name="probe_result_retention_days" value="${esc(s.probe_result_retention_days || '0')}"></label>
          <label>事件保留天数（仅清理已确认）<input type="number" min="0" name="event_retention_days" value="${esc(s.event_retention_days || '0')}"></label>
        </div>
        <div class="hint">0 表示永久保留。备份文件的保留策略按应用单独配置。</div>
      </div></div>

      <div class="panel"><div class="panel-head"><div class="panel-title">上传限制</div></div><div class="panel-body">
        <label>单文件上限（字节）<input type="number" min="1" name="max_upload_bytes" value="${esc(s.max_upload_bytes || '2147483648')}"></label>
        <div class="hint">默认 2 GiB。修改后立即生效；本地后端的反向代理请求体限制也要同步放大。COS 直传单文件上限为 5 GiB。</div>
      </div></div>

      <div class="panel"><div class="panel-head"><div class="panel-title">新建应用默认值</div></div><div class="panel-body">
        <div class="grid3">
          <label>保留份数<input type="number" min="0" name="default_retention_count" value="${esc(s.default_retention_count || '0')}"></label>
          <label>保留天数<input type="number" min="0" name="default_retention_days" value="${esc(s.default_retention_days || '0')}"></label>
          <label>心跳超时（秒）<input type="number" min="0" name="default_heartbeat_timeout_sec" value="${esc(s.default_heartbeat_timeout_sec || '0')}"></label>
        </div>
        <div class="hint">这些只影响之后新建的应用，已有应用请在应用详情中修改。</div>
      </div></div>

      <div style="display:flex;justify-content:flex-end;margin-bottom:20px">
        <button class="btn" type="submit">保存设置</button>
      </div>
    </form>

    ${storageForm}

    <div class="panel"><div class="panel-head"><div class="panel-title">修改密码</div></div><div class="panel-body">
      <form id="password-form">
        <div class="grid3">
          <label>当前密码<input type="password" name="currentPassword" autocomplete="current-password" required></label>
          <label>新密码<input type="password" name="newPassword" autocomplete="new-password" required></label>
          <label>确认新密码<input type="password" name="confirmPassword" autocomplete="new-password" required></label>
        </div>
        <button class="btn ghost" type="submit">修改密码</button>
      </form>
    </div></div>

    <div class="panel"><div class="panel-head"><div class="panel-title">接口与文档</div></div><div class="panel-body">
      <p class="muted small">开放 API 使用 <span class="mono">X-API-Key</span> 认证；管理 API 使用登录后的 JWT。完整定义见 <a class="link" href="/api/openapi.yaml" target="_blank" rel="noreferrer">OpenAPI 文档</a>。</p>
      <pre class="code">GET  /api/v1/status            连接与状态
POST /api/v1/backups/presign   获取直传地址（COS）
POST /api/v1/backups/complete  确认直传完成
POST /api/v1/backups           multipart 上传（仅本地后端）
GET  /api/v1/backups           备份列表
POST /api/v1/heartbeat         上报心跳</pre>
    </div></div>`;
  shell(['settings'], '设置', html);

  bindForm('settings-form', async (fd) => {
    const payload = {
      site_name: String(fd.get('site_name') || '').trim() || 'databak',
      notify_enabled: String(fd.get('notify_enabled') || 'true'),
      notify_min_severity: String(fd.get('notify_min_severity') || 'warning'),
      webhook_url: String(fd.get('webhook_url') || '').trim(),
      probe_result_retention_days: String(fd.get('probe_result_retention_days') || '0'),
      event_retention_days: String(fd.get('event_retention_days') || '0'),
      default_retention_count: String(fd.get('default_retention_count') || '0'),
      default_retention_days: String(fd.get('default_retention_days') || '0'),
      default_heartbeat_timeout_sec: String(fd.get('default_heartbeat_timeout_sec') || '0'),
      max_upload_bytes: String(fd.get('max_upload_bytes') || '2147483648'),
    };
    await api('PUT', '/api/settings', payload);
    state.siteName = payload.site_name;
    toast('设置已保存');
    await route();
  });

  bindForm('storage-form', async (fd) => {
    const payload = {
      backend: String(fd.get('backend') || 'local'),
      localDir: String(fd.get('localDir') || '').trim(),
      cos: {
        secretId: String(fd.get('secretId') || '').trim(),
        secretKey: String(fd.get('secretKey') || ''),
        bucket: String(fd.get('bucket') || '').trim(),
        region: String(fd.get('region') || '').trim(),
        endpoint: String(fd.get('endpoint') || '').trim(),
        prefix: String(fd.get('prefix') || '').trim(),
        sse: String(fd.get('sse') || ''),
        storageClass: String(fd.get('storageClass') || ''),
        presignTtlSeconds: num(fd.get('presignTtlSeconds'), 300),
      },
    };
    await api('PUT', '/api/storage/config', payload);
    toast('存储配置已保存并立即生效');
    await route();
  });
  const backendSel = document.getElementById('storage-backend');
  if (backendSel) {
    const sync = () => {
      document.getElementById('storage-local-fields').hidden = backendSel.value !== 'local';
      document.getElementById('storage-cos-fields').hidden = backendSel.value !== 'cos';
    };
    backendSel.onchange = sync;
    sync();
  }

  bindForm('password-form', async (fd) => {
    const next = String(fd.get('newPassword') || '');
    if (next !== String(fd.get('confirmPassword') || '')) throw new Error('两次输入的新密码不一致');
    if (next.length < 8) throw new Error('新密码至少 8 位');
    await api('PATCH', '/api/me', {
      currentPassword: String(fd.get('currentPassword') || ''),
      newPassword: next,
    });
    toast('密码已修改');
    document.getElementById('password-form').reset();
  });
}

/* ------------------------------------------------------------------ */
/*  modal helpers                                                      */
/* ------------------------------------------------------------------ */

function openModal(title, bodyHTML, submitText, onSubmit, opts = {}) {
  const overlay = document.createElement('div');
  overlay.className = 'overlay';
  overlay.innerHTML = `<div class="modal ${opts.wide ? 'wide' : ''}">
    <h3>${esc(title)}</h3>
    <form id="modal-form">
      ${bodyHTML}
      <div class="modal-actions">
        <button type="button" class="btn ghost" data-close>取消</button>
        <button type="submit" class="btn">${esc(submitText)}</button>
      </div>
    </form>
  </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelector('[data-close]').onclick = close;
  overlay.addEventListener('mousedown', (e) => { if (e.target === overlay) close(); });
  overlay.querySelector('form').onsubmit = async (e) => {
    e.preventDefault();
    const btn = e.target.querySelector('button[type=submit]');
    if (btn) btn.disabled = true;
    try {
      await onSubmit(new FormData(e.target), overlay);
    } catch (err) {
      if (err.message !== 'unauthorized') toast(err.message, 'error');
      if (btn) btn.disabled = false;
    }
  };
  const first = overlay.querySelector('input:not([type=hidden]), select, textarea');
  if (first) setTimeout(() => first.focus(), 30);
  return overlay;
}

function confirmModal(title, message, action) {
  openModal(title, `<p class="confirm-text">${esc(message)}</p>`, '确定', async (_, overlay) => {
    await action();
    overlay.remove();
  });
}

async function openAppModal(app) {
  const isEdit = !!app;
  const defaults = state.settings || {};
  const defCount = state.settings ? num(defaults.default_retention_count, 20) : 20;
  const defDays = state.settings ? num(defaults.default_retention_days, 30) : 30;
  const defHb = state.settings ? num(defaults.default_heartbeat_timeout_sec, 180) : 180;
  const body = `
    <div class="grid2">
      <label>Slug<input name="slug" required pattern="[a-z0-9][a-z0-9-]{1,62}" value="${esc(app ? app.slug : '')}" placeholder="my-app"></label>
      <label>名称<input name="name" required value="${esc(app ? app.name : '')}" placeholder="订单服务"></label>
      <label>服务器<input name="server" value="${esc(app ? app.server : '')}" placeholder="srv-1"></label>
      <label>标签（逗号分隔）<input name="tags" value="${esc(app ? (app.tags || []).join(', ') : '')}" placeholder="生产, 核心"></label>
    </div>
    <label>描述<textarea name="description">${esc(app ? app.description : '')}</textarea></label>
    <div class="grid3">
      <label>心跳超时（秒）<input type="number" min="0" name="heartbeatTimeoutSec" value="${app ? app.heartbeatTimeoutSec : defHb}"></label>
      <label>保留份数<input type="number" min="0" name="retentionMaxCount" value="${app ? app.retentionMaxCount : defCount}"></label>
      <label>保留天数<input type="number" min="0" name="retentionMaxAgeDays" value="${app ? app.retentionMaxAgeDays : defDays}"></label>
    </div>
    <div class="grid2">
      <label>备份预期间隔（小时，0 不检测）<input type="number" min="0" name="expectedBackupHours" value="${app ? app.expectedBackupHours : 0}"></label>
      <label>状态<select name="enabled">
        <option value="true" ${!app || app.enabled ? 'selected' : ''}>启用</option>
        <option value="false" ${app && !app.enabled ? 'selected' : ''}>停用</option>
      </select></label>
    </div>
    <div class="hint">保留份数/天数为 0 表示不限制；心跳超时为 0 表示不检测心跳。</div>`;
  openModal(isEdit ? '编辑应用' : '新建应用', body, isEdit ? '保存' : '创建', async (fd, overlay) => {
    const payload = {
      slug: String(fd.get('slug') || '').trim(),
      name: String(fd.get('name') || '').trim(),
      server: String(fd.get('server') || '').trim(),
      description: String(fd.get('description') || ''),
      tags: String(fd.get('tags') || '').split(/[,，]/).map((x) => x.trim()).filter(Boolean),
      heartbeatTimeoutSec: num(fd.get('heartbeatTimeoutSec')),
      retentionMaxCount: num(fd.get('retentionMaxCount')),
      retentionMaxAgeDays: num(fd.get('retentionMaxAgeDays')),
      expectedBackupHours: num(fd.get('expectedBackupHours')),
      enabled: fd.get('enabled') === 'true',
    };
    if (isEdit) await api('PATCH', `/api/apps/${app.id}`, payload);
    else await api('POST', '/api/apps', payload);
    state.apps = null;
    overlay.remove();
    toast(isEdit ? '应用已更新' : '应用已创建');
    await route();
  });
}

function openKeyModal(appId) {
  openModal('新建 API 密钥', `
    <label>名称<input name="name" value="default" placeholder="用于哪台服务器"></label>
    <div class="hint">创建后明文只显示一次，请立即复制保存。</div>`, '创建', async (fd, overlay) => {
    const name = String(fd.get('name') || '').trim() || 'default';
    const created = await api('POST', `/api/apps/${appId}/keys`, { name });
    overlay.remove();
    await route();
    await showKeyReveal(created);
  });
}

// uploadSnippet builds a copy-pasteable curl sample for the active backend.
// COS uses presign + direct PUT + complete; local uses multipart.
function uploadSnippet(base, apiKey, direct) {
  if (!direct) {
    return `# 本地后端（multipart）
curl -X POST '${base}/api/v1/backups' \\
  -H 'X-API-Key: ${apiKey}' \\
  -F 'kind=mysql_dump' \\
  -F 'note=每日备份' \\
  -F 'file=@./backup.sql'`;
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
  -d "{\\"key\\":\\"$key\\"}"`;
}

async function showKeyReveal(created) {
  const base = location.origin;
  let direct = false;
  try { direct = !!(await api('GET', '/api/storage')).directUpload; } catch { /* default to multipart */ }
  const snippet = uploadSnippet(base, created.key, direct);
  const body = `
    <p>请立即复制并妥善保存，关闭后将无法再次查看完整密钥。</p>
    <div class="code-head"><span>API Key</span><button type="button" class="btn ghost sm" data-act="copy" data-copy="${esc(created.key)}">复制密钥</button></div>
    <pre class="code">${esc(created.key)}</pre>
    <div class="code-head"><span>上传备份示例</span><button type="button" class="btn ghost sm" data-act="copy" data-copy="${esc(snippet)}">复制</button></div>
    <pre class="code">${esc(snippet)}</pre>`;
  openModal('API 密钥已创建', body, '我已保存', async (_, overlay) => overlay.remove(), { wide: true });
}

async function openProbeModal(probe, presetAppId) {
  await appsCache();
  const p = probe || {};
  const appId = p.appId || presetAppId || ((state.apps || [])[0] ? state.apps[0].id : '');
  const appOptions = (state.apps || []).map((a) => `<option value="${a.id}" ${String(a.id) === String(appId) ? 'selected' : ''}>${esc(a.name)}</option>`).join('');
  const body = `
    <div class="grid2">
      <label>应用<select name="appId" required>${appOptions}</select></label>
      <label>名称<input name="name" required value="${esc(p.name || '')}" placeholder="首页健康检查"></label>
      <label>类型<select name="kind">
        <option value="http" ${!p.kind || p.kind === 'http' ? 'selected' : ''}>HTTP</option>
        <option value="tcp" ${p.kind === 'tcp' ? 'selected' : ''}>TCP</option>
      </select></label>
      <label>目标<input name="target" required value="${esc(p.target || '')}" placeholder="https://example.com/health 或 127.0.0.1:5432"></label>
    </div>
    <div class="grid3">
      <label>期望状态码（0 接受 2xx/3xx）<input type="number" min="0" max="599" name="expectedStatus" value="${p.expectedStatus || 0}"></label>
      <label>超时（毫秒）<input type="number" min="500" max="60000" name="timeoutMs" value="${p.timeoutMs || 5000}"></label>
      <label>间隔（秒）<input type="number" min="5" max="86400" name="intervalSec" value="${p.intervalSec || 60}"></label>
    </div>
    <div class="grid2">
      <label>失败阈值（连续失败几次判定异常）<input type="number" min="1" max="20" name="failureThreshold" value="${p.failureThreshold || 3}"></label>
      <label>状态<select name="enabled">
        <option value="true" ${!probe || probe.enabled ? 'selected' : ''}>启用</option>
        <option value="false" ${probe && !probe.enabled ? 'selected' : ''}>停用</option>
      </select></label>
    </div>`;
  openModal(probe ? '编辑探针' : '新建探针', body, probe ? '保存' : '创建', async (fd, overlay) => {
    const payload = {
      appId: num(fd.get('appId')),
      name: String(fd.get('name') || '').trim(),
      kind: String(fd.get('kind') || 'http'),
      target: String(fd.get('target') || '').trim(),
      expectedStatus: num(fd.get('expectedStatus')),
      timeoutMs: num(fd.get('timeoutMs'), 5000),
      intervalSec: num(fd.get('intervalSec'), 60),
      failureThreshold: num(fd.get('failureThreshold'), 3),
      enabled: fd.get('enabled') === 'true',
    };
    if (probe) await api('PATCH', `/api/probes/${probe.id}`, payload);
    else await api('POST', '/api/probes', payload);
    overlay.remove();
    toast(probe ? '探针已更新' : '探针已创建');
    await route();
  });
}

// Hash a file for the direct-upload API. SubtleCrypto needs the whole buffer,
// so cap it; larger files leave sha256 empty (the server records client input).
async function fileSha256(file) {
  const cap = 64 * 1024 * 1024;
  if (!file || file.size > cap || typeof crypto === 'undefined' || !crypto.subtle) return '';
  try {
    const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer());
    return Array.from(new Uint8Array(digest)).map((b) => b.toString(16).padStart(2, '0')).join('');
  } catch {
    return '';
  }
}

async function openUploadModal(presetAppId) {
  await appsCache();
  if (!state.apps || !state.apps.length) {
    toast('请先创建一个应用', 'error');
    return;
  }
  let storage = null;
  try { storage = await api('GET', '/api/storage'); } catch { /* fall back to proxy upload */ }
  const direct = !!(storage && storage.directUpload);
  const appId = presetAppId || state.apps[0].id;
  const appOptions = state.apps.map((a) => `<option value="${a.id}" ${String(a.id) === String(appId) ? 'selected' : ''}>${esc(a.name)}</option>`).join('');
  const kindOptions = Object.keys(KIND_LABEL).map((k) => `<option value="${k}" ${k === 'file' ? 'selected' : ''}>${esc(KIND_LABEL[k])}</option>`).join('');
  const hint = direct
    ? '对象存储直传：文件由浏览器直接写入存储桶，不经过本平台，上传期间请勿关闭页面。大文件不计算 SHA-256；若上传失败，请确认桶已配置 CORS（允许本站点 PUT 与 Content-Type）。'
    : '文件会流式写入服务器并计算 SHA-256；单文件上限见「设置 → 上传限制」。';
  const body = `
    <div class="grid2">
      <label>应用<select name="appId" required>${appOptions}</select></label>
      <label>类型<select name="kind">${kindOptions}</select></label>
    </div>
    <label>文件<input type="file" name="file" required></label>
    <div class="grid2">
      <label>来源<input name="source" placeholder="srv-1 / web-1"></label>
      <label>备注<input name="note" placeholder="可选说明"></label>
    </div>
    <label>元数据（JSON 对象，可选）<textarea name="metadata" placeholder='{"db":"demo","env":"prod"}'></textarea></label>
    <div class="hint">${esc(hint)}</div>`;
  openModal('上传备份', body, '上传', async (fd, overlay) => {
    const file = fd.get('file');
    if (!file || !file.name) throw new Error('请选择要上传的文件');
    const targetApp = String(fd.get('appId') || '');
    const kind = String(fd.get('kind') || 'file');
    const source = String(fd.get('source') || '').trim();
    const note = String(fd.get('note') || '').trim();
    const rawMeta = String(fd.get('metadata') || '').trim();
    let metadata = {};
    if (rawMeta) {
      try { metadata = JSON.parse(rawMeta); } catch { throw new Error('元数据必须是合法的 JSON 对象'); }
      if (!metadata || typeof metadata !== 'object' || Array.isArray(metadata)) {
        throw new Error('元数据必须是 JSON 对象');
      }
    }
    if (direct) {
      const sha256 = await fileSha256(file);
      const session = await api('POST', `/api/backups/presign?appId=${encodeURIComponent(targetApp)}`, {
        filename: file.name, kind, size: file.size, sha256, source, note, metadata,
      });
      let res;
      try {
        res = await fetch(session.url, { method: session.method || 'PUT', headers: session.headers || {}, body: file });
      } catch {
        throw new Error('直传对象存储失败，请检查存储桶 CORS 与网络');
      }
      if (!res.ok) throw new Error(`写入对象存储失败 (HTTP ${res.status})`);
      await api('POST', `/api/backups/complete?appId=${encodeURIComponent(targetApp)}`, { key: session.key });
    } else {
      const data = new FormData();
      data.append('kind', kind);
      data.append('source', source);
      data.append('note', note);
      data.append('metadata', rawMeta ? JSON.stringify(metadata) : '');
      data.append('file', file, file.name);
      await apiUpload(`/api/backups?appId=${encodeURIComponent(targetApp)}`, data);
    }
    overlay.remove();
    toast(`备份已上传（${fmtSize(file.size)}）`);
    await route();
  });
}

async function testWebhook() {
  const r = await api('POST', '/api/settings/test-webhook');
  toast(`webhook 返回 HTTP ${r.status}`);
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast('已复制');
  } catch {
    const ta = document.createElement('textarea');
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand('copy'); toast('已复制'); } catch { toast('复制失败', 'error'); }
    ta.remove();
  }
}

/* ------------------------------------------------------------------ */
/*  global actions                                                     */
/* ------------------------------------------------------------------ */

document.addEventListener('click', async (e) => {
  const el = e.target.closest('[data-act]');
  if (!el) return;
  if (el.tagName === 'A' && el.getAttribute('href')) return;
  const act = el.dataset.act;
  try {
    switch (act) {
      case 'logout':
        await doLogout();
        break;
      case 'refresh':
        await route();
        break;
      case 'page':
        setQuery({ page: el.dataset.page });
        break;
      case 'reset-filters': {
        const { seg } = parseHash();
        navigate('#/' + seg.join('/'));
        break;
      }
      case 'app-create':
        await openAppModal(null);
        break;
      case 'app-edit': {
        const app = await api('GET', `/api/apps/${el.dataset.id}`);
        await openAppModal(app);
        break;
      }
      case 'app-archive':
        confirmModal('停用应用', '停用后该应用的 API Key 会立即失效，探针也会停止；历史备份会保留。', async () => {
          await api('DELETE', `/api/apps/${el.dataset.id}`);
          state.apps = null;
          toast('应用已停用');
          await route();
        });
        break;
      case 'app-enable':
        await api('PATCH', `/api/apps/${el.dataset.id}`, { enabled: true });
        state.apps = null;
        toast('应用已启用');
        await route();
        break;
      case 'key-create':
        openKeyModal(el.dataset.app);
        break;
      case 'key-revoke':
        confirmModal('吊销密钥', '吊销后使用该密钥的接入方会立即认证失败。', async () => {
          await api('DELETE', `/api/apps/${el.dataset.app}/keys/${el.dataset.id}`);
          toast('密钥已吊销');
          await route();
        });
        break;
      case 'upload-open':
        await openUploadModal(el.dataset.app || '');
        break;
      case 'backup-delete':
        confirmModal('删除备份', '该操作会同时删除元数据与备份文件，且不可恢复。', async () => {
          await api('DELETE', `/api/backups/${el.dataset.id}`);
          toast('备份已删除');
          await route();
        });
        break;
      case 'probe-create':
        await openProbeModal(null, el.dataset.app || '');
        break;
      case 'probe-edit': {
        const probe = await api('GET', `/api/probes/${el.dataset.id}`);
        await openProbeModal(probe, '');
        break;
      }
      case 'probe-check': {
        const r = await api('POST', `/api/probes/${el.dataset.id}/check`);
        const o = r.outcome || {};
        toast(o.ok ? `检查成功 · ${o.latencyMs || 0} ms` : `检查失败：${o.error || '未知错误'}`, o.ok ? 'ok' : 'error');
        await route();
        break;
      }
      case 'probe-delete':
        confirmModal('删除探针', '探针及其历史检查结果会被删除。', async () => {
          await api('DELETE', `/api/probes/${el.dataset.id}`);
          toast('探针已删除');
          await route();
        });
        break;
      case 'event-ack':
        await api('POST', `/api/events/${el.dataset.id}/ack`);
        toast('已确认');
        await route();
        break;
      case 'events-ack-all': {
        const r = await api('POST', '/api/events/ack-all');
        toast(`已确认 ${r.updated || 0} 条事件`);
        await route();
        break;
      }
      case 'settings-test':
        await testWebhook();
        break;
      case 'storage-test': {
        const r = await api('POST', '/api/storage/test');
        toast(`存储读写正常 · ${r.backend} · ${r.size} B`);
        break;
      }
      case 'copy':
        await copyText(el.dataset.copy || '');
        break;
      default:
        break;
    }
  } catch (err) {
    if (err.message !== 'unauthorized') toast(err.message, 'error');
  }
});

window.addEventListener('hashchange', () => { route(); });

/* ------------------------------------------------------------------ */
/*  start                                                              */
/* ------------------------------------------------------------------ */

boot();
