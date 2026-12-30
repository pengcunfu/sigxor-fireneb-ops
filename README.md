# SigxorOperations

SigxorOperations（显示名「燧岚运维」）— 数据备份 · 服务器监控 · 软件授权验证 一体化平台

一个用 Go 编写的 Wails 桌面版一体化运维平台，把分散在各台服务器上的**数据备份**、**服务器状态监控**（agent 采集）和**软件授权验证**集中到一处：
SQLite 只保存元数据，备份文件写入腾讯云 COS（也支持本地目录开发调试），内置中文管理后台和开放 API。

> 程序只提供 Wails 桌面版，不再提供独立部署的 Web 版本。

```
各服务器 / 应用
  │  备份脚本: mysqldump / pg_dump / tar / sqlite3 .backup
  │  POST /api/v1/backups/presign (X-API-Key)  获取直传地址
  │  PUT  预签名地址 ──────────────────────────▶ 腾讯云 COS（文件直传）
  │  POST /api/v1/backups/complete (X-API-Key) 确认完成
  │  POST /api/v1/heartbeat (X-API-Key)
  ▼
┌─────────────────────────────────────────────────────────────┐
│ SigxorOperations 桌面版（Wails + 内嵌 Go 服务）                     │
│                                                             │
│  内嵌管理后台        /api/v1 开放 API        /api 管理 API    │
│  探针调度器 ──HTTP/TCP──▶ 线上服务                           │
│  心跳扫描 · 保留清理 · 逾期检测 · Webhook 通知               │
│  SSH 反向隧道 ◀── 远程服务器 agent（WebSocket 上报）          │
│                                                             │
│  SQLite（应用/备份元数据/探针/事件/设置）                    │
│  data/blobs（仅 local 后端）或 腾讯云 COS（生产）             │
└─────────────────────────────────────────────────────────────┘
```

## 功能

- **推送式备份**：各服务器用自己的脚本导出数据后上传；备份链路不依赖 SSH，能穿透 NAT。新建服务器时登记的 SSH 连接信息用于运维，密码与私钥以 AES-GCM 加密保存。
- **对象存储直传**：COS 后端下平台只签发预签名 PUT 地址并保存元数据，备份文件由应用直接写入 COS，上传和下载都不经过 Go 进程，不占服务器带宽；本地后端保留 multipart 上传用于开发调试。
- **多应用隔离**：每个应用独立 API Key（仅存 SHA-256 哈希），只能访问自己的备份与状态。
- **备份管理**：按应用 / 类型 / 关键词 / 日期筛选，查看 SHA-256、下载、删除；按份数 + 天数自动清理。
- **主动探活**：HTTP（状态码）/ TCP 端口定时探测，连续失败阈值、状态迁移、手动立即检查、历史结果。
- **心跳上报**：应用定时上报实例状态，超时自动标记离线；恢复时产生事件。
- **服务器监控**：agent 通过 WebSocket 长连接上报 CPU / 内存 / 负载 / 磁盘 / IO / 网卡 / Top 进程 / 系统服务；支持在后台通过 SSH 一键安装 `sigxor-ops-agent`（Linux + systemd），服务器详情页与列表可直接打开 SSH 终端。
- **事件与通知**：探针异常 / 恢复、心跳超时 / 恢复、备份逾期统一记录，可确认；支持通用 JSON webhook。
- **内嵌后台**：Vue 3 + Vite + Element Plus，构建产物随桌面程序发布；概览、应用、备份库、探针、事件、设置一应俱全。
- **文档中心**：`/docs` 在线浏览 API 与 OpenAPI；Markdown 源文件在 `docs/`，构建后随桌面程序发布。

## 技术栈

Go 1.24+ · 标准库 `net/http` · GORM + SQLite（纯 Go，无 CGO）· 腾讯云 COS Go SDK
· JWT + bcrypt · Vue 3 + Vite + Element Plus + `go:embed` · 单进程后台 goroutine
· Wails v2 桌面壳 + `golang.org/x/crypto/ssh` 反向隧道

## 快速开始（桌面版）

前置：Go 1.24+、Node.js 20+、[Wails CLI](https://wails.io/docs/gettingstarted/installation)（`wails doctor` 通过）、
Windows 需 WebView2 Runtime（Win11 自带）。

```bash
make run       # 开发模式：wails dev，Go 热重载 + DevTools
make build     # 正式构建
# 产物：build/bin/SigxorOperations.exe
make publish   # 便携 zip（绿色版）-> publish/release/
make package   # NSIS 安装包（需先安装 NSIS 3.x）
# 产物：dist/installer/SigxorOperations-Setup-<版本>-win-x64.exe
```

安装包按当前用户安装到 `%LOCALAPPDATA%\Programs\SigxorOperations`，开始菜单目录为 `SigxorOperations`，
其中只创建「燧岚运维.lnk」一个启动快捷方式（不再创建英文搜索别名）；不创建卸载快捷方式，卸载走 Windows
「设置 > 应用」；桌面快捷方式为可选组件且默认不勾选。安装与卸载会清理旧别名（`Sigxor Ops` /
`SigXor Ops`）、旧显示名「燧岚运维台」与旧标识 `SigxorOps` / `SigXorOps` / `fireneb-ops` 留下的
开始菜单目录、快捷方式、桌面快捷方式、Run 值、卸载键与旧安装目录，并保留用户数据目录。

`make run` 使用 `localhost:34117` 作为 Wails 开发服务器端口，避免与本机其他 Wails 项目冲突。
修改前端后先执行 `make build-web`，再刷新桌面窗口。

项目采用标准 Wails v2 结构：根目录的 `main.go`、`wails.json`、`build/` 与 `frontend/` 分别对应
Wails 入口、项目配置、构建资源和前端工程；`frontend/dist` 由 Vite 生成并由 `frontend/embed.go`
嵌入二进制。`main.go` 带 `//go:build desktop || dev` 标签，普通 `go build ./...` 与
`go test ./...` 不会编译 Wails 依赖，`wails build` 会自动加上 `desktop` 标签。

窗口尺寸在 `main.go` 的 `options.App` 中：默认 1280×760，最小 1024×640，最大 1600×900（DIP），
不要恢复全屏启动。

桌面版的工作方式：

- 不需要把平台部署到服务器，直接在自己的电脑上运行桌面版即可：桌面版通过 SSH 登录服务器安装
  `sigxor-ops-agent`，并保持一条 SSH 反向隧道，把服务器上 agent 通过 WebSocket 发到
  `127.0.0.1:18095` 的数据转发回本机，因此桌面电脑即使位于 NAT 后面也能收到监控数据。
- 内嵌 HTTP 服务只监听 `127.0.0.1` 的随机端口，WebView 加载该地址；SPA 路由、下载和
  WebSocket SSH 终端与浏览器网页完全一致。
- 本地端口首次启动后固定写入 `<数据目录>/listen_port` 并在后续启动复用，保证 WebView 的
  localStorage 来源稳定；管理员会话有效期 30 天，桌面版启动时自动建立会话，无需登录。
- 数据目录：Windows `%APPDATA%\SigxorOperations\data`，macOS `~/Library/Application Support/SigxorOperations/data`，
  Linux `~/.config/SigxorOperations/data`；可用 `-data-dir` 或环境变量 `SIGXOROPERATIONS_DATA_DIR` 覆盖。
  首次启动会依次只读导入改名前的旧目录 `%APPDATA%\SigxorOps\data`、`%APPDATA%\SigXorOps\data`、
  `%APPDATA%\FirenebOps\data` 与 `%APPDATA%\fireneb-ops\data`（旧数据库 `sigxor-ops.db` / `databak.db`
  复制为 `sigxor-operations.db`，含 WAL/SHM/journal 伴随文件），幂等、只读、失败不阻塞启动，
  不修改、不删除旧目录。
- 日志：`<数据目录>/logs/sigxor-operations.log`。
- 登记服务器时填写 SSH 密码或私钥；桌面版会持续维护到该服务器的 SSH 反向隧道，并在
  “服务器详情”页显示隧道状态（连接中 / 已连接 / 连接失败）。
- 远程安装 agent 时会自动写入 `server_url: http://127.0.0.1:18095`，无需手工上传安装包
  （linux/amd64、linux/arm64 已编入桌面程序）；agent 会据此推导
  `ws://127.0.0.1:18095/api/v1/agent/ws` 并建立长连接。
- 目标服务器需允许 SSH TCP 转发（OpenSSH 默认开启），且 `127.0.0.1:18095` 未被占用。
  隧道由 `internal/tunnel` 维护，远端固定监听 `127.0.0.1:18095`，这是 agent 配置的一部分，
  不要随意修改。
- 桌面版关闭后隧道断开，agent 会继续重试；下次启动桌面版后自动恢复上报。
- 开放 API（备份上传 / 心跳）只监听本机回环地址，桌面版位于 NAT 后时外部应用无法直接调用；
  如确有需要，可自行通过 SSH 反向隧道或内网穿透把本地端口暴露给接入脚本。

首次启动：

- 桌面版启动后自动进入控制台，不需要登录界面；管理员账号在首次启动时自动创建。

### 前端开发

管理后台源码在 `frontend/src`。`frontend/dist` 是 git 忽略的构建产物，首次编译前先执行 `make build-web`（需要 Node），之后普通 `go build` 不需要 Node。
修改前端后重新构建：

```bash
make build-web  # npm ci + vite build，更新 frontend/dist
make run        # 重启桌面开发模式
```

需要 Node.js 20+。

### Agent 构建

agent 安装包会被桌面版内嵌并自动分发到远程服务器：

```bash
make agent        # 构建 bin/sigxor-ops-agent（本机平台）
make agent-dist   # 交叉编译 agent（windows/linux/darwin）
```

### 接入一个备份脚本

1. 后台「应用」页新建应用（例如 `order-service`）。
2. 应用详情页「新建密钥」，复制只显示一次的 `sxo_...`。
3. 在服务器上执行（完整示例见 `examples/`，`_common.sh` 会自动区分直传与本地 multipart）：

```bash
mysqldump --single-transaction --quick order_db | gzip > /tmp/order.sql.gz

# 1) 申请直传地址（BASE_URL 为桌面版本地 HTTP 服务地址）
curl -fsS -X POST "$BASE_URL/api/v1/backups/presign" \
  -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" -H 'Content-Type: application/json' \
  -d "{\"filename\":\"order.sql.gz\",\"kind\":\"mysql_dump\",\"size\":$(stat -c%s /tmp/order.sql.gz),\"source\":\"$(hostname)\"}"

# 2) 用返回的 url 与 headers 原样 PUT，文件直接写入 COS，不经过平台
curl -fsS -X PUT '<返回的 url>' \
  -H 'Content-Type: application/octet-stream' \
  -H 'Expect:' \
  --data-binary @/tmp/order.sql.gz

# 3) 确认完成
curl -fsS -X POST "$BASE_URL/api/v1/backups/complete" \
  -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" -H 'Content-Type: application/json' \
  -d '{"key":"<返回的 key>"}'
```

> 使用本地后端时 `/api/v1/backups/presign` 返回 `501`，此时改用 multipart 的 `POST /api/v1/backups` 上传；COS 后端则只接受直传，避免备份流量经过平台。

4. 心跳（可选，用于实例级存活）：

```bash
curl -fsS -X POST "$BASE_URL/api/v1/heartbeat" \
  -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"instance":"web-1","status":"ok","version":"1.2.3"}'
```

## 存储配置（腾讯云 COS）

对象存储全部在界面配置，**不需要改配置文件，也不需要环境变量**：

1. 登录后台，进入「设置 → 备份存储」。
2. 后端选择「腾讯云 COS」。
3. 填写 SecretId、SecretKey、存储桶（需带 APPID 后缀，如 `sigxoroperations-1250000000`）、地域、对象前缀。
4. 保存后立即生效；点 **测试存储读写**，平台会写入并删除一个临时对象，验证凭据、桶权限和网络。
5. 之后上传的备份直接写入 COS。

说明：

- 所有存储参数（含密钥）保存在 SQLite；读取配置的接口会隐藏 SecretKey，只返回“已保存”标记。
- SQLite（`sigxor-operations.db`）只保存元数据；备份内容在 COS。
- 存储桶建议**私有读写**。下载接口返回 `302` 到短期预签名 URL（默认 5 分钟），大文件不经过 Go 进程。
- 上传同样直传：平台签发有效期 24 小时的预签名 PUT，应用把文件直接写入桶，平台只用 HEAD 校验对象存在与大小。COS 后端下 multipart 上传会被拒绝，避免占用服务器带宽。
- 在后台页面用浏览器上传时需要给桶配置 CORS：允许站点来源、方法 `PUT`、请求头 `Content-Type`（启用加密或存储类型时再加 `x-cos-server-side-encryption`、`x-cos-storage-class`）。
- 子账号只需 `PutObject / GetObject / DeleteObject` 和分片上传相关权限。
- 对象键格式：`<prefix><appID>/<yyyy>/<mm>/<random>.bin`，原始文件名只存在 SQLite。
- 可选开启服务端加密（AES256）和低频存储类型。
- 已有备份时，切换后端 / 桶 / 地域 / 前缀会被拒绝，避免旧备份下载失效；仅更换密钥、加密方式、存储类型不受影响。
- 本地后端会把文件放在 `<data_dir>/blobs`，适合开发与单机试用。
- 旧版本的 `config.yaml storage` 段和旧的环境变量已不再读取；升级后请到界面重新填写一次。

## 开放 API

Base URL 为桌面版本地 HTTP 服务地址（保存在 `<数据目录>/listen_port`）。应用侧统一使用 `X-API-Key`。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/health` | 平台健康检查（免鉴权） |
| GET | `/api/v1/status` | 当前应用 + 探针/心跳/最近备份汇总 |
| GET | `/api/v1/app` | 当前应用信息与保留策略 |
| POST | `/api/v1/backups/presign` | 申请对象存储直传地址（返回 `key/url/headers`） |
| POST | `/api/v1/backups/complete` | 确认直传完成，写入备份记录 |
| POST | `/api/v1/backups` | multipart 上传（仅本地后端；COS 后端返回 409） |
| GET | `/api/v1/backups` | 分页列表，支持 `kind/from/to/q` |
| GET | `/api/v1/backups/{id}` | 备份元数据 |
| GET | `/api/v1/backups/{id}/download` | 下载；COS 后端返回 302 预签名地址 |
| DELETE | `/api/v1/backups/{id}` | 删除自己的备份 |
| POST | `/api/v1/heartbeat` | 上报实例心跳 |
| GET | `/api/v1/heartbeat` | 当前应用的实例列表 |

完整字段、错误码、curl 示例见 [`docs/API.md`](docs/API.md)；OpenAPI 3 定义见 [`docs/openapi.yaml`](docs/openapi.yaml)，运行时可访问 `/api/openapi.yaml`。

管理 API（`/api/*`）使用桌面会话 JWT，供内嵌后台使用，端点清单同样在 `docs/API.md`。

### 备份类型

`mysql_dump` · `postgres_dump` · `sqlite` · `archive` · `file`

平台把内容当作不透明字节流保存，类型只用于展示、筛选和保留策略。

## 探活与心跳

- **探针**：应用详情或「探针」页新建。HTTP 支持期望状态码（0 表示接受 2xx/3xx），TCP 填 `host:port`；失败连续达到阈值才判定异常，避免偶发抖动。
- **心跳**：应用定时 `POST /api/v1/heartbeat`；`instance` 区分实例，超过应用设置的心跳超时（默认 180 秒）未上报即标记「超时」并产生事件。
- **事件**：异常 / 恢复 / 逾期都会进入事件中心，可单条或全部确认；配置 webhook 后会异步推送 JSON。
- 探针可访问内网地址（这是产品目的），但默认拒绝云元数据地址 `169.254.0.0/16`。

## 配置与数据

桌面版不需要 `config.yaml`，启动配置在程序内部按默认值初始化，业务配置（对象存储、上传上限、保留策略、webhook、站点名称等）全部保存在 SQLite，后台「设置」页修改后立即生效。

| 项目 | 说明 |
|---|---|
| 数据目录 | `%APPDATA%\SigxorOperations\data`（Windows）、`~/Library/Application Support/SigxorOperations/data`（macOS）、`~/.config/SigxorOperations/data`（Linux）；可用 `-data-dir` 或 `SIGXOROPERATIONS_DATA_DIR` 覆盖；首次启动只读导入旧目录 `%APPDATA%\SigxorOps\data`、`%APPDATA%\SigXorOps\data`、`%APPDATA%\FirenebOps\data`、`%APPDATA%\fireneb-ops\data` |
| 数据库 | `<数据目录>/sigxor-operations.db` |
| 本地监听端口 | `<数据目录>/listen_port` |
| 日志 | `<数据目录>/logs/sigxor-operations.log` |

可选环境变量（不配置也能正常工作）：`SIGXOROPERATIONS_DATA_DIR`。对象存储没有环境变量，全部在界面配置。

## 测试

```bash
go test ./...
go vet ./...

# 端到端冒烟（对运行中的本地 HTTP 服务执行；会写入测试数据）
SIGXOROPERATIONS_BASE_URL=http://127.0.0.1:<listen_port> SIGXOROPERATIONS_PASSWORD=smoke-pass-123 python -I scripts/smoke.py

# 浏览器 UI 冒烟（可选，需要 headless Chrome 开 9222 端口）
SIGXOROPERATIONS_BASE_URL=http://127.0.0.1:<listen_port> SIGXOROPERATIONS_PASSWORD=smoke-pass-123 node scripts/ui_smoke.mjs
```

`scripts/smoke.py` 覆盖登录、应用/密钥、上传校验、UTF-8 文件名、Range 下载、跨应用隔离、
心跳状态迁移、HTTP/TCP 探针、事件、概览和设置。`scripts/ui_smoke.mjs` 覆盖 Vue 后台主要页面与
公开文档的渲染。

## 目录

```
main.go                 Wails 桌面版入口
wails.json              Wails 项目配置
build/                  Wails 构建资源（appicon.png、windows/ 模板）与产物 build/bin/
frontend/               Vue 3 + Vite + Element Plus 管理后台源码
frontend/dist/          Vite 构建产物（git 忽略，由 make build-web 生成，供 go:embed 使用）
frontend/embed.go       内嵌前端构建产物
cmd/agent/              监控 agent 客户端
internal/config/        启动引导配置（监听、数据目录等）
internal/storage/       GORM 模型与各类 Store
internal/storagecfg/    对象存储配置 <-> SQLite 映射
internal/blob/          存储抽象：local / 腾讯云 COS，支持运行时热切换
internal/probe/         HTTP/TCP 探测、调度、心跳扫描
internal/retention/     备份保留、结果清理、逾期检测
internal/notify/        webhook 通知
internal/webapi/        管理 API、开放 API、文档接口与内嵌资源
docs/                   API、Web 文档首页与 OpenAPI
examples/               各语言/数据库的备份接入脚本
scripts/                API 与 UI 冒烟测试
```

## 安全与非目标

- 管理 API 使用 JWT，桌面版启动时自动签发本地会话；API Key 只存 SHA-256；登录密码 bcrypt（cost 12）。
- 下载直链使用 5 分钟预签名；存储桶保持私有，不要打开公有读。
- 备份内容未在应用层加密；敏感数据请在「设置 → 备份存储」启用 COS 服务端加密（AES256），或在脚本中自行加密。
- 直传模式下 SHA-256 由客户端上报，平台通过 HEAD 校验对象存在与大小，但不会下载对象重新计算哈希；需要服务端强校验时请改用本地后端。
- COS 密钥保存在 SQLite，请限制数据目录权限，并定期备份/审计数据库文件。
- v1 不做：平台主动 SSH/数据库拉取备份、S3 兼容后端、断点续传、多管理员角色。SSH 目前只用于远程安装 agent，不参与备份传输。
