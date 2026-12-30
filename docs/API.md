# SigxorOperations 燧岚运维 API 文档

版本：v1.0 · 对应 OpenAPI 文件：[`openapi.yaml`](openapi.yaml)（运行时也可访问 `/api/openapi.yaml`）

Web 文档中心：`/docs`（公开访问，无需登录）。原始 Markdown 由 `/api/docs/{name}` 提供。

## 1. 约定

- Base URL：桌面版本地 HTTP 服务地址，例如 `http://127.0.0.1:<listen_port>`（端口保存在数据目录的 `listen_port` 文件）。
- 请求/响应均为 UTF-8。JSON 字段使用 camelCase。
- 时间：服务端统一以 UTC 存储，响应为 RFC3339（如 `2026-10-30T02:00:20Z`）；查询参数 `from`/`to` 支持 RFC3339 或 `YYYY-MM-DD`。
- 分页：`page`（默认 1）、`per`（默认 20，最大 100）。
- 列表响应固定为：

```json
{ "items": [], "total": 0, "page": 1, "per": 20 }
```

- 错误响应：

```json
{ "error": "可读的错误信息" }
```

| 状态码 | 含义 |
|---|---|
| 200 / 201 | 成功 / 已创建 |
| 302 | 下载跳转到 COS 预签名地址 |
| 400 | 参数或 JSON 非法 |
| 401 | 未认证、API Key 无效/吊销、应用已停用 |
| 404 | 资源不存在，或不属于当前应用 |
| 409 | Slug 重复、探针状态被并发更新、COS 后端收到 multipart 上传、存储位置切换被拒绝 |
| 413 | 上传超过 `max_upload_bytes` |
| 500 | 服务端错误 |
| 501 | 当前存储后端不支持该操作（本地后端请求直传） |
| 502 | 对象存储返回错误（签名、HEAD 或网络失败） |

## 2. 认证

### 2.1 应用接入（`/api/v1/*`）

在请求头携带：

```
X-API-Key: sxo_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
```

API Key 在后台「应用详情 → 新建密钥」创建，**明文只显示一次**。服务端只保存 SHA-256，按应用隔离：
A 应用的 Key 无法读取 B 应用的备份或心跳。

无法设置请求头的工具可改用查询参数 `?api_key=...`，但不推荐：URL 可能进入代理/访问日志。

### 2.4 Agent 接入（`/api/v1/agent/*`）

监控 agent 使用独立的密钥体系，WebSocket 握手时在请求头携带：

```
X-Agent-Key: agk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
```

Agent Key 在后台「服务器详情 → Agent 密钥」创建，**明文只显示一次**。`agk_` 与应用的
`sxo_` 前缀隔离：agent key 只能连接 agent WebSocket 与更新接口，无法访问备份 API；反之亦然。

### 2.2 管理 API（`/api/*`）

```http
Authorization: Bearer <JWT>
```

JWT 由桌面版自动登录接口 `POST /api/auth/desktop` 签发（前端启动时用 splash 页面携带的启动密钥调用），
也可由 `POST /api/auth/login` 获取；默认 24 小时有效（桌面版 30 天）。

### 2.3 浏览器下载

登录或桌面自动登录响应会同时设置 `sxo_token` HttpOnly + SameSite=Lax Cookie，**仅下载端点**接受该 Cookie，
因此后台的 `<a href>` 下载链接可以直接使用。其余写操作只接受 Bearer，避免 CSRF。

## 3. 开放 API（应用侧）

### 3.1 平台健康检查

```http
GET /api/health
```

```json
{ "status": "ok", "version": "dev", "time": "2026-10-30T02:00:20Z", "uptimeMs": 22825 }
```

免鉴权，可用于负载均衡探活。

### 3.2 当前应用状态汇总

```http
GET /api/v1/status
X-API-Key: sxo_...
```

```json
{
  "app": {
    "id": 1, "slug": "order-service", "name": "订单服务", "enabled": true,
    "server": "srv-1", "tags": ["生产"],
    "heartbeatTimeoutSec": 180, "retentionMaxCount": 20,
    "retentionMaxAgeDays": 30, "expectedBackupHours": 24
  },
  "version": "dev",
  "time": "2026-10-30T02:00:20Z",
  "backups": { "count": 12, "latest": { "id": 42, "filename": "order-2026-10-30.sql.gz", "size": 1048576, "sha256": "...", "createdAt": "..." } },
  "probes": { "up": 2, "down": 0, "unknown": 0 },
  "heartbeats": { "ok": 1, "error": 0, "stale": 0 }
}
```

`latest` 在没有备份时为 `null`。

### 3.3 当前应用信息

```http
GET /api/v1/app
```

返回 `App` 对象（字段同 3.2 的 `app`，另含 `description/server/createdAt/updatedAt`）。

### 3.4 上传备份

COS 后端使用两阶段直传：平台签发预签名 PUT 地址，接入方把文件直接写入 COS，**备份流量不经过平台**。本地后端保留 multipart 上传用于开发调试。

#### 3.4.1 直传：申请上传地址

```http
POST /api/v1/backups/presign
Content-Type: application/json
X-API-Key: sxo_...
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `filename` | 否 | 原始文件名，最多 180 字符；缺省为 `backup.bin` |
| `kind` | 否 | `mysql_dump` / `postgres_dump` / `sqlite` / `archive` / `file`，默认 `file` |
| `size` | 是 | 文件字节数，必须大于 0，且不超过 `max_upload_bytes` |
| `sha256` | 否 | 64 位十六进制 SHA-256，由客户端上报 |
| `source` | 否 | 来源主机/实例，最多 255 字符 |
| `note` | 否 | 备注，最多 1024 字符 |
| `metadata` | 否 | JSON 对象，最多 16 KB，例如 `{"db":"order","env":"prod"}` |

响应 `200`：

```json
{
  "key": "sigxoroperations/1/2026/10/6f1c....bin",
  "method": "PUT",
  "url": "https://sigxoroperations-1250000000.cos.ap-guangzhou.myqcloud.com/...q-signature...",
  "headers": {
    "content-type": "application/octet-stream",
    "x-cos-server-side-encryption": "AES256"
  },
  "expiresAt": "2026-10-31T02:00:20Z",
  "uploadTtlSeconds": 86400
}
```

- 地址有效期 24 小时，适合低带宽链路上的大文件。
- 单次直传上限取 `max_upload_bytes` 与 5 GiB 中的较小值：COS 简单上传（预签名 PUT）最大 5 GiB，更大的文件需要分片上传，当前不支持。
- 把 `url` 与 `headers` **原样**用于 PUT；请求头参与签名，缺少或改动会被 COS 拒绝。
- 对象键由平台生成，接入方不能指定。

本地后端会返回 `501`，请改用 3.4.3 的 multipart 上传。

#### 3.4.2 直传：确认完成

```http
POST /api/v1/backups/complete
Content-Type: application/json
X-API-Key: sxo_...
```

```json
{ "key": "sigxoroperations/1/2026/10/6f1c....bin" }
```

平台对该对象发起 HEAD 请求，校验它存在、实际大小等于 `size`、且不超过上传上限，然后写入备份记录并返回 `201`（字段与 3.4.3 的响应相同）。整个过程不下载对象内容。

| 情况 | 结果 |
|---|---|
| 会话不存在 / 已过期 / 不属于当前应用 | `404` |
| 对象尚未上传 | `400` |
| 实际大小与声明不一致 | `400`，并尝试删除该对象 |
| 超过上传上限 | `413`，并尝试删除该对象 |
| 存储配置已切换到本地后端 | `409` |

> 直传模式下平台无法重新计算 SHA-256（那需要下载整个对象）；`sha256` 按客户端上报记录，平台只强校验对象存在与大小。预签名地址 24 小时有效；创建超过 26 小时仍未确认的会话和对象会被后台任务清理。

#### 3.4.3 multipart 上传（仅本地后端）

```http
POST /api/v1/backups
Content-Type: multipart/form-data
X-API-Key: sxo_...
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `file` | 是 | 备份文件本体；文件名会保存为 `filename` |
| `kind` | 否 | 同上，默认 `file` |
| `source` | 否 | 来源主机/实例，最多 255 字符 |
| `note` | 否 | 备注，最多 1024 字符 |
| `metadata` | 否 | JSON 对象字符串，最多 16 KB |

文件按流写入本地磁盘，同时计算 SHA-256，不会整体读入内存。大小上限由 `max_upload_bytes` 决定（默认 2 GiB），超限返回 `413`。字段顺序任意。

> COS 后端会拒绝该接口并返回 `409`：请使用直传，避免备份占用服务器带宽。

响应 `201`：

```json
{
  "id": 42,
  "appId": 1,
  "kind": "mysql_dump",
  "filename": "order-2026-10-30.sql.gz",
  "size": 1048576,
  "sha256": "fdf1376e...",
  "source": "srv-1",
  "note": "每日备份",
  "metadata": { "db": "order", "env": "prod" },
  "createdAt": "2026-10-30T02:00:20Z",
  "downloadUrl": "/api/backups/42/download",
  "apiDownloadUrl": "/api/v1/backups/42/download"
}
```

COS 直传的完整 shell 实现（解析 presign 响应、原样发送签名头、调用 complete）见 [`../examples/_common.sh`](../examples/_common.sh)，`upload_backup` 会自动选择直传或本地 multipart。

本地后端 multipart 示例：

```bash
# MySQL
mysqldump --single-transaction --quick order | gzip > /tmp/order.sql.gz
curl -fsS -X POST "$SIGXOROPERATIONS_URL/api/v1/backups" \
  -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
  -F 'kind=mysql_dump' -F "source=$(hostname)" \
  -F 'file=@/tmp/order.sql.gz'

# PostgreSQL
pg_dump -Fc -d order > /tmp/order.dump
curl -fsS -X POST "$SIGXOROPERATIONS_URL/api/v1/backups" \
  -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
  -F 'kind=postgres_dump' -F 'file=@/tmp/order.dump'

# 目录归档
tar -czf /tmp/upload.tar.gz -C /var/www app/storage
curl -fsS -X POST "$SIGXOROPERATIONS_URL/api/v1/backups" \
  -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
  -F 'kind=archive' -F 'file=@/tmp/upload.tar.gz'
```

更多可直接套用的脚本见 [`../examples/`](../examples/)。

### 3.5 备份列表

```http
GET /api/v1/backups?kind=mysql_dump&from=2026-10-01&to=2026-10-31&q=order&page=1&per=20
```

| 参数 | 说明 |
|---|---|
| `kind` | 按类型过滤 |
| `from` / `to` | 创建时间范围（RFC3339 或 `YYYY-MM-DD`） |
| `q` | 文件名 / 备注 / 来源模糊搜索 |
| `page` / `per` | 分页 |

只返回当前应用的备份，按创建时间倒序。

### 3.6 备份详情

```http
GET /api/v1/backups/{id}
```

不属于当前应用的 ID 返回 `404`。

### 3.7 下载备份

```http
GET /api/v1/backups/{id}/download
X-API-Key: sxo_...
```

- **COS 后端**：返回 `302`，`Location` 为预签名 URL（默认 5 分钟有效）；请让 HTTP 客户端跟随重定向。
- **本地后端**：直接返回文件流，支持 `Range`（`206`）、`If-Modified-Since`。

```bash
curl -fL -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
  -o backup.sql.gz \
  "$SIGXOROPERATIONS_URL/api/v1/backups/42/download"
```

> `-L` 不能省略。预签名 URL 本身即授权，注意不要转发到公开渠道。

### 3.8 删除备份

```http
DELETE /api/v1/backups/{id}
```

同时删除元数据与存储对象；返回 `{"ok":true}`。不属于当前应用返回 `404`。

### 3.9 上报心跳

```http
POST /api/v1/heartbeat
Content-Type: application/json
X-API-Key: sxo_...
```

```json
{
  "instance": "web-1",
  "name": "订单 Web",
  "hostname": "srv-1",
  "version": "1.2.3",
  "status": "ok",
  "message": "",
  "metadata": { "pid": 1234 },
  "staleAfterSeconds": 120
}
```

| 字段 | 说明 |
|---|---|
| `instance` | 实例标识，默认 `default`；同一应用内唯一 |
| `status` | `ok` 或 `error`；`error` 会产生「实例异常」事件 |
| `staleAfterSeconds` | 可选，0 或 ≥30；0 表示跟随应用设置。小于 30 且非 0 返回 400 |
| `metadata` | 任意 JSON 对象，最多 16 KB |

响应：

```json
{
  "ok": true,
  "instance": "web-1",
  "status": "ok",
  "lastSeen": "2026-10-30T02:00:20Z",
  "staleAfterSeconds": 120,
  "transition": ""
}
```

`transition` 可能为 `heartbeat_recovered` / `instance_error` / 空。服务端使用收到请求的时间作为 `lastSeen`，
客户端时钟不参与判断。

定时上报示例：

```bash
while true; do
  curl -fsS -X POST "$SIGXOROPERATIONS_URL/api/v1/heartbeat" \
    -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
    -H 'Content-Type: application/json' \
    -d "{\"instance\":\"$(hostname)\",\"status\":\"ok\"}" >/dev/null
  sleep 60
done
```

### 3.10 实例列表

```http
GET /api/v1/heartbeat
```

```json
{
  "items": [
    {
      "id": 1, "appId": 1, "instance": "web-1", "name": "订单 Web",
      "hostname": "srv-1", "version": "1.2.3", "status": "ok",
      "message": "", "metadata": {}, "lastSeen": "2026-10-30T02:00:20Z",
      "firstSeenAt": "2026-10-01T00:00:00Z"
    }
  ]
}
```

`status` 取值为 `ok` / `error` / `stale`；`stale` 由平台扫描写入，客户端不能直接上报。

### 3.11 Agent 上报（WebSocket）

```http
GET /api/v1/agent/ws
X-Agent-Key: agk_...
Upgrade: websocket
```

agent 与平台保持一条 WebSocket 长连接，握手阶段使用 `X-Agent-Key` 鉴权。连接建立后服务端先下发
`hello_ack`，agent 发送 `hello` 与周期性的 `report`，服务端逐条回复 `ack`。

所有消息都是 JSON，用 `type` 区分：

```json
{"type":"report","id":"a1b2c3","report":{ ... }}
{"type":"ack","id":"a1b2c3","ack":{"ok":true,"hostId":1,"status":"online","transition":""}}
```

| type | 方向 | 说明 |
|---|---|---|
| `hello` | agent → 平台 | 机器指纹、OS、架构、agent 版本 |
| `hello_ack` | 平台 → agent | 连接就绪，返回 `hostId` 与当前状态 |
| `report` | agent → 平台 | 一次完整上报，`report` 字段与下方 JSON 相同 |
| `ack` | 平台 → agent | 确认入库，`transition` 表示状态迁移 |
| `error` | 平台 → agent | 拒绝上报，`error` 为原因 |
| `config` | 平台 → agent | 预留，下发采集间隔等覆盖值 |

服务端每 30 秒发送 WebSocket ping，90 秒未收到 pong 会关闭连接；agent 在下一次上报周期自动重连。
连续 `offlineAfterSec` 秒（默认 120，主机上可调）未上报，服务端标记掉线并产生 `host_offline`
事件（走 webhook）。

`report` 字段示例：

```json
{
  "machineId": "a1b2c3d4-e5f6-...",        // 首次启动生成的机器指纹，必填
  "hostname": "web-1",
  "os": "windows", "osVersion": "11", "arch": "amd64",
  "agentVersion": "0.1.0",
  "publicIp": "",                           // 留空时服务端取请求来源 IP
  "snapshot": {
    "ts": 1769760000000,
    "cpuUsage": 12.5, "cpuCores": 8,
    "load1": 0.4, "load5": 0.3, "load15": 0.2,   // 仅 Linux
    "memTotal": 17179869184, "memUsed": 8589934592, "memAvail": 8589934592, "memUsagePct": 50,
    "swapTotal": 0, "swapUsed": 0,
    "disks":   [{"mount":"C:\\","total":100,"used":50,"usedPct":50}],
    "diskIO":  [{"device":"C:","readBps":1024,"writeBps":2048}],
    "nics":    [{"name":"eth0","rxBps":1024,"txBps":2048}],
    "netRxBps": 1024, "netTxBps": 2048,
    "uptimeSec": 3600
  },
  "processes": [{"pid":100,"name":"nginx","user":"SYSTEM","cpuPercent":3,"memPercent":1.2,"memRss":10240,"state":"R","cmdline":"..."}],
  "services":  [{"name":"nginx","description":"","activeState":"active","isActive":true,"enabled":true,"mainPid":100,"exitCode":0}]
}
```

`ack.transition` 仅在主机从掉线恢复时为 `host_online`。服务端以服务端时间落库，
`snapshot.ts` 仅作参考。

### 3.12 授权验证（公开端点）

供桌面/客户端软件接入，无需认证，但按 IP 限流（每分钟 60 次）。

```http
POST /api/v1/licenses/verify
Content-Type: application/json

{"machine_code":"客户端机器码"}
```

| 场景 | 状态码 | 响应 |
|---|---|---|
| 授权有效 | 200 | `{"status":"success","message":"授权有效","valid_until":"2027-10-30","days_remaining":365}` |
| 未知机器码 | 404 | `{"error":"未找到授权信息"}` |
| 已禁用 | 403 | `{"error":"授权已被禁用"}` |
| 已过期 | 403 | `{"status":"error","message":"授权已过期","valid_until":"2026-01-01"}` |
| 绑定应用但缺 app_key | 403 | `{"error":"此授权绑定了应用，需要提供 app_key"}` |

激活（机器码 + 授权码配对校验）：

```http
POST /api/v1/licenses/activate

{"machine_code":"...","license_key":"..."}
```

授权绑定了应用时，请求体需额外携带 `"app_key":"sxo_..."`（该应用的 API Key）。

## 4. 管理 API（后台使用，JWT）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/auth/login` | `{username,password}` → `{token,user}`，并设置下载 Cookie |
| POST | `/api/auth/desktop` | 桌面版自动登录：`{secret}` → `{token,user}`，并设置下载 Cookie |
| POST | `/api/auth/logout` | 清除 Cookie |
| GET | `/api/me` | 当前管理员 |
| PATCH | `/api/me` | 修改显示名 / 密码（`currentPassword` + `newPassword`） |
| GET | `/api/runtime` | 当前运行形态：`{desktop,agentServerUrl?}`（桌面版为 `desktop:true`） |
| GET | `/api/overview` | 概览统计、应用摘要、最近事件 |
| GET/POST | `/api/apps` | 应用列表 / 新建 |
| GET/PATCH/DELETE | `/api/apps/{id}` | 详情 / 更新 / 停用（软删除） |
| GET/POST | `/api/apps/{id}/keys` | 密钥列表 / 新建（明文只返回一次） |
| DELETE | `/api/apps/{id}/keys/{keyId}` | 吊销密钥 |
| GET | `/api/apps/{id}/heartbeats` | 实例列表 |
| GET | `/api/apps/{id}/probes` | 该应用的探针 |
| GET | `/api/apps/{id}/backups` | 该应用的备份 |
| GET | `/api/backups` | 跨应用筛选（`appId/kind/q/from/to`） |
| POST | `/api/backups?appId=N` | 后台上传（multipart，仅本地后端） |
| POST | `/api/backups/presign?appId=N` | 后台直传：申请上传地址（字段同 3.4.1） |
| POST | `/api/backups/complete?appId=N` | 后台直传：确认完成 |
| GET/DELETE | `/api/backups/{id}` | 详情 / 删除 |
| GET | `/api/backups/{id}/download` | 下载（Bearer 或 Cookie） |
| GET/POST | `/api/probes` | 探针列表 / 新建 |
| GET/PATCH/DELETE | `/api/probes/{id}` | 详情 / 更新 / 删除（连同结果） |
| POST | `/api/probes/{id}/check` | 立即检查并记录 |
| GET | `/api/probes/{id}/results` | 检查历史（`since/page/per`） |
| GET | `/api/events` | 事件（`severity/acknowledged/kind/appId`） |
| POST | `/api/events/{id}/ack` | 确认单条 |
| POST | `/api/events/ack-all` | 全部确认 |
| GET/PUT | `/api/settings` | 运行时设置（含上传上限） |
| POST | `/api/settings/test-webhook` | 发送测试通知 |
| GET | `/api/storage` | 当前生效的存储后端信息（只读） |
| GET/PUT | `/api/storage/config` | 读取 / 保存对象存储配置（存 SQLite，立即生效） |
| POST | `/api/storage/test` | 写入并删除一个测试对象，验证 COS 凭据/桶权限/网络 |
| GET | `/api/openapi.yaml` | OpenAPI 文档（免鉴权） |
| GET | `/api/docs/{name}` | 内嵌 Markdown 文档：`README.md` / `API.md`（免鉴权） |

### 4.1 登录

桌面版不需要登录界面：桌面进程启动时生成一次性密钥并写入 splash 页面 URL hash，前端据此调用
`POST /api/auth/desktop` 自动建立管理员会话。该接口仅在桌面模式下可用，非桌面模式返回 `404`，
密钥错误返回 `401`；密钥不出现在本地 HTTP 服务的页面或日志中，其他本机进程与 agent 隧道无法获取。

脚本或调试仍可使用密码登录（首次启动的默认管理员为 `admin@fireneb.com` / `password`）：

```bash
curl -sS -X POST "$SIGXOROPERATIONS_URL/api/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin@fireneb.com","password":"..."}'
```

```json
{
  "token": "eyJhbGciOiJIUzI1NiIs...",
  "user": { "id": 1, "username": "admin", "displayName": "管理员", "lastLoginAt": "..." }
}
```

### 4.2 应用字段

```json
{
  "slug": "order-service",
  "name": "订单服务",
  "server": "srv-1",
  "description": "订单与支付",
  "tags": ["生产", "核心"],
  "enabled": true,
  "heartbeatTimeoutSec": 180,
  "retentionMaxCount": 20,
  "retentionMaxAgeDays": 30,
  "expectedBackupHours": 24
}
```

- `slug`：`^[a-z0-9][a-z0-9-]{1,62}$`，创建后仍可改，需全局唯一。
- `server`：创建应用时必填，表示应用所在服务器；后台表单从「服务器」页已登记的记录中选择，写入该服务器的展示名。
- `retentionMaxCount` / `retentionMaxAgeDays`：0 表示不限制；两者同时生效，满足任一即清理。
- `heartbeatTimeoutSec`：0 表示不检测该应用心跳。
- `expectedBackupHours`：0 表示不检测备份逾期；大于 0 时超过该间隔会产生 `backup_overdue` 事件（12 小时去重）。
- `DELETE /api/apps/{id}` 为停用（`enabled=false`），同时停用其探针；历史备份保留。

### 4.3 探针字段

```json
{
  "appId": 1,
  "name": "首页健康检查",
  "kind": "http",
  "target": "https://example.com/health",
  "method": "GET",
  "expectedStatus": 200,
  "timeoutMs": 5000,
  "intervalSec": 60,
  "failureThreshold": 3,
  "enabled": true
}
```

| 字段 | 约束 |
|---|---|
| `kind` | `http` 或 `tcp` |
| HTTP `target` | 必须是 http/https URL；TCP 必须是 `host:port` |
| `method` | `GET` 或 `HEAD` |
| `expectedStatus` | 0 表示接受 2xx/3xx；否则精确匹配 100..599 |
| `timeoutMs` | 500..60000 |
| `intervalSec` | 5..86400 |
| `failureThreshold` | 1..20，连续失败达到后才判定 down |
| 安全 | 拒绝 `file://` 等协议；拒绝云元数据链路本地地址 |

手动检查响应包含 `outcome`（`ok/statusCode/latencyMs/error`）、更新后的 `probe` 和可能的 `transition`
（`probe_down` / `probe_up`）。

### 4.4 事件

```json
{
  "id": 10,
  "appId": 1,
  "probeId": 3,
  "kind": "probe_down",
  "severity": "critical",
  "title": "探针异常: 首页健康检查",
  "message": "目标 https://example.com/health 连续失败 3 次: timeout",
  "acknowledged": false,
  "createdAt": "2026-10-30T02:00:20Z"
}
```

事件类型：`probe_down`、`probe_up`、`heartbeat_stale`、`heartbeat_recovered`、`instance_error`、`backup_overdue`。
级别：`info`、`warning`、`critical`。

### 4.5 运行时设置

`GET /api/settings` 返回全部可编辑键；`PUT` 接受字符串键值对（可只传要改的键）。

| Key | 默认值 | 说明 |
|---|---|---|
| `site_name` | `燧岚运维` | 后台标题 |
| `webhook_url` | 空 | 通知地址，空表示关闭 |
| `notify_enabled` | `true` | `true` / `false` |
| `notify_min_severity` | `warning` | `info` / `warning` / `critical` |
| `probe_result_retention_days` | `7` | 检查结果保留天数，0 永久 |
| `event_retention_days` | `90` | 已确认事件保留天数，0 永久 |
| `default_retention_count` | `20` | 新建应用默认保留份数 |
| `default_retention_days` | `30` | 新建应用默认保留天数 |
| `default_heartbeat_timeout_sec` | `180` | 新建应用默认心跳超时 |
| `max_upload_bytes` | `2147483648` | 单文件上传上限，修改后立即生效 |

### 4.6 Webhook 负载

事件产生后，通知器每 30 秒轮询一次，向 `webhook_url` POST：

```json
{
  "source": "sigxoroperations",
  "event": {
    "id": 10,
    "kind": "probe_down",
    "severity": "critical",
    "title": "探针异常: 首页健康检查",
    "message": "目标 ... 连续失败 3 次: timeout",
    "createdAt": "2026-10-30T02:00:20Z"
  },
  "app": { "id": 1, "slug": "order-service", "name": "订单服务" }
}
```

接收方可用 `event.id` 做幂等。2xx 视为成功；4xx 直接丢弃；5xx / 网络错误最多重试 5 次。

### 4.7 对象存储配置

所有对象存储配置保存在 SQLite，通过后台「设置 → 备份存储」维护，不需要 config.yaml 或环境变量。

```http
GET /api/storage/config
Authorization: Bearer <JWT>
```

```json
{
  "backend": "cos",
  "localDir": "/opt/sigxoroperations/data/blobs",
  "cos": {
    "secretId": "AKID...",
    "secretKey": "",
    "secretKeySet": true,
    "bucket": "sigxoroperations-1250000000",
    "region": "ap-guangzhou",
    "endpoint": "",
    "prefix": "sigxoroperations/",
    "sse": "AES256",
    "storageClass": "STANDARD_IA",
    "presignTtlSeconds": 300
  },
  "info": {
    "kind": "cos",
    "location": "https://sigxoroperations-1250000000.cos.ap-guangzhou.myqcloud.com",
    "prefix": "sigxoroperations/",
    "presigned": true,
    "presignTtlSeconds": 300,
    "directUpload": true
  },
  "error": ""
}
```

`secretKey` 永远返回空字符串，`secretKeySet` 表示是否已保存。保存时：

```http
PUT /api/storage/config
Content-Type: application/json

{
  "backend": "cos",
  "localDir": "",
  "cos": {
    "secretId": "AKID...",
    "secretKey": "***",          // 留空表示沿用已保存的密钥
    "bucket": "sigxoroperations-1250000000",
    "region": "ap-guangzhou",
    "endpoint": "",
    "prefix": "sigxoroperations/",
    "sse": "AES256",
    "storageClass": "STANDARD_IA",
    "presignTtlSeconds": 300
  }
}
```

- 保存会校验配置并立即切换后端（`blob storage` 无需重启）。
- `backend` 为 `local` 时需要 `localDir`（留空使用 `<data_dir>/blobs`）。
- COS 需要 `bucket` / `region` / `secretId` / `secretKey`；`presignTtlSeconds` 只控制下载地址，范围 30..3600。上传直传地址固定 24 小时。
- 已有备份或进行中的直传时，修改后端 / 桶 / 地域 / endpoint / 前缀会返回 `409`，避免旧备份无法下载、直传对象落错桶；仅改密钥、SSE、存储类型、预签名有效期允许。
- `info.directUpload` 为 `true` 表示当前后端支持直传（COS）。此时开放 API 与后台都应走 `presign` + `complete`；multipart 上传返回 `409`。
- 浏览器直传需要给桶配置 CORS：允许站点来源、方法 `PUT`、请求头 `Content-Type`（启用加密或存储类型时再加 `x-cos-server-side-encryption`、`x-cos-storage-class`）。脚本直传不受 CORS 限制。
- `POST /api/storage/test` 会写入并删除一个临时对象，返回 `{ok,backend,key,size,sha256}`；这是少量控制流量，不用于备份。

### 4.8 服务器监控

管理端点（JWT）：

| 方法 | 路径 | 说明 |
|---|---|---|
| GET/POST | `/api/hosts` | 列表（`status`、`q`、分页）/ 新建（可携带 SSH 字段，返回后需再生成 agent key） |
| GET/PATCH/DELETE | `/api/hosts/{id}` | 详情（含 `latestSnapshot`）/ 改名打标签调阈值 / 停用（历史保留） |
| GET/POST | `/api/hosts/{id}/keys` | agent 密钥列表 / 生成（明文只返回一次，字段 `key`） |
| DELETE | `/api/hosts/{id}/keys/{keyId}` | 吊销密钥 |
| POST | `/api/hosts/{id}/install-agent` | 通过已登记的 SSH 凭据安装 `sigxor-ops-agent`（仅 Linux + systemd） |
| WS | `/api/hosts/{id}/terminal` | 浏览器 SSH 终端，升级为 WebSocket；使用登录 Cookie 鉴权 |
| GET | `/api/hosts/{id}/metrics/history` | 历史曲线，`metric` ∈ `cpu_usage` `mem_usage` `load1` `load5` `load15` `net_rx_bps` `net_tx_bps` `disk_used_percent`；`from`/`to`（RFC3339）、`target`（磁盘挂载点）；降采样 ≤1000 点 |
| GET | `/api/hosts/{id}/processes` | 进程采样（`ts` 省略取最新） |
| GET | `/api/hosts/{id}/services` | 服务状态（`state=active|inactive` 过滤） |
| GET | `/api/hosts/{id}/processes/names`、`/services/names` | 去重名称列表 |

主机字段：`machineId`、`hostname`、`name`、`os`、`osVersion`、`arch`、`agentVersion`、
`publicIp`、`cpuCores`、`memTotal`、`tags`、`enabled`、`status`（`online|offline|unknown`）、
`offlineAfterSec`（≥30 或 0 跟随默认 120）、`lastReportAt`、`sshHost`、`sshPort`、`sshUser`、
`hasSshPassword`、`hasSshPrivateKey`。

桌面版（`/api/runtime` 返回 `desktop:true`）还会返回 `tunnelState`（`idle|connecting|ready|error`）、
`tunnelError`（失败原因）与 `agentServerUrl`（agent 应回连的本地隧道地址）。桌面版通过
`ssh -R 127.0.0.1:18095` 把远端 loopback 端口转发回本机，因此远程 agent 只需访问
`http://127.0.0.1:18095`，无需桌面端具备公网 IP。

新建时可传 `sshHost`、`sshPort`（默认 22）、`sshUser`、`sshPassword`、`sshPrivateKey`。
填写 `sshHost` 时 `sshUser` 必填，`sshPassword` 与 `sshPrivateKey` 至少填一项；密码与私钥
以 AES-GCM 加密保存，接口只返回 `hasSshPassword` / `hasSshPrivateKey`，不回传明文。

`POST /api/hosts/{id}/install-agent` 远程安装 agent：请求体可选 `serverUrl`（远程 agent 回连地址，
默认取当前请求来源）与 `filename`（指定 `/api/updates` 中已上传的安装包，默认选择目标平台最新版本）。
返回 `{ok, steps, error?, service, filename, version, serverUrl}`，`steps` 逐项记录连接 SSH、检查系统、
检查权限、上传二进制、写入配置、写入 systemd 单元、启动与状态校验结果。目标机要求 Linux + systemd，
SSH 用户为 root 或具备免密 sudo；当前不校验远端主机指纹。

桌面版会忽略请求中的 `serverUrl`，固定写入该主机的 SSH 回连隧道地址；隧道尚未就绪时返回 `503`
并说明原因。桌面版内置 linux/amd64 与 linux/arm64 安装包，首次启动即释放到 `<data_dir>/updates`，
因此不要求手工上传。

`GET /api/hosts/{id}/terminal` 通过 WebSocket 提供交互式 SSH 终端：二进制帧承载终端输出，
文本帧作为键盘输入；发送 `{"type":"resize","cols":120,"rows":40}` 可调整 PTY 大小。
握手使用桌面会话 Cookie（`sxo_token`）鉴权，桌面版自动登录后即可使用。

### 4.9 指标告警规则

| 方法 | 路径 | 说明 |
|---|---|---|
| GET/POST | `/api/metric-rules` | 列表（含 `hostName`）/ 新建 |
| PUT/DELETE | `/api/metric-rules/{id}` | 全量更新 / 删除 |

规则字段：`name`、`hostId`（null=全部主机）、`metric`（同上表）、`target`、`operator`
（`gt|ge|lt|le`）、`threshold`、`durationTicks`（1-120）、`severity`、`cooldownSec`、
`notifyOnResolve`、`enabled`。连续 `durationTicks` 个周期越限产生 `metric_firing` 事件，
恢复产生 `metric_resolved` 事件，均走 webhook。

### 4.10 Agent 更新分发

| 方法 | 路径 | 说明 |
|---|---|---|
| GET/POST | `/api/updates` | 已分发版本列表 / 上传（multipart `file`，文件名必须为 `sigxor-ops-agent-<版本>-<os>-<arch>[.exe]`，旧 `smon-agent-` 前缀仍兼容） |
| DELETE | `/api/updates/{name}` | 删除一个版本 |

agent 侧（X-Agent-Key）：

```http
GET /api/v1/agent/update/check?version=&os=&arch=   # 不传 os/arch 时取请求方运行时
→ {"available":true,"version":"1.1.0","filename":"sigxor-ops-agent-1.1.0-windows-amd64.exe","size":10527232,"url":"/api/v1/agent/update/download/..."}

GET /api/v1/agent/update/download/{name}            # 返回二进制流
```

版本比较按点分数字逐段进行；文件保存在服务端 `<data_dir>/updates`。

### 4.11 授权管理

| 方法 | 路径 | 说明 |
|---|---|---|
| GET/POST | `/api/licenses` | 列表（`status=active|expiring|expired|inactive`、`q`、分页）/ 发放 |
| POST | `/api/licenses/{id}/revoke`、`/restore` | 禁用 / 恢复 |
| POST | `/api/licenses/{id}/extend` | 延期：`{"days":30}`（累计）或 `{"valid_until":"2027-12-31"}` |
| DELETE | `/api/licenses/{id}` | 删除 |
| GET | `/api/licenses/stats` | `{total,active,expiring,expired,inactive}`（expiring=30 天内） |
| GET | `/api/license-audits` | 操作日志（`limit`，默认 200，上限 500） |

发放请求：`{"machine_code":"...","name":"备注","days":365,"appId":null}`；`appId` 非空时
verify 必须携带该应用的 `app_key`。所有写操作自动记录审计日志。

## 5. 数据与限制

- 备份类型：`mysql_dump`、`postgres_dump`、`sqlite`、`archive`、`file`。
- 单文件上限：`max_upload_bytes`（默认 2 GiB）。
- `metadata`：JSON 对象，≤16 KB。
- 保留策略：按应用配置，定时清理元数据与对象；`0` 表示不限制。
- 探针结果默认保留 7 天，已确认事件默认保留 90 天（可在线调整）。
- 服务器监控：快照默认保留 7 天、进程样本 2 天、服务状态 3 天（`host_*_retention_days`，可在线调整）；上报间隔建议 ≥30 秒，进程/服务采样 ≥60 秒。
- 授权验证端点按 IP 限流：每分钟 60 次；登录端点每分钟 300 次，且连续失败 5 次锁定 15 分钟。
- 平台自身 SQLite 只存元数据；备份对象在 COS（生产）或本地目录（开发）。
