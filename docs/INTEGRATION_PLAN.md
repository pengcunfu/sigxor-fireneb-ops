# SigxorOperations 燧岚运维集成执行计划

> 状态：阶段 0–7 已完成（2026-10-30）。阶段 7 中「远程应急处置（进程/服务管理）」
> 与「通知渠道扩展（SMTP/飞书等）」为未实现的剩余可选项，按需再启动。
>
> 本计划把 `D:\Fireneb\Projects\InternalProjects\_archived\fireneb-auth`（软件授权管理系统）
> 与 `D:\Fireneb\Projects\InternalProjects\_archived\monitor`（单机系统监控）的功能集成进本项目，
> 项目定位从「自托管备份与探活平台」升级为：
>
> **SigxorOperations 燧岚运维 — 数据备份 · 服务器状态监控 · 软件授权验证 一体化平台**
>
> 注意：agent 与平台的传输已在后续版本改为 WebSocket 长连接（`GET /api/v1/agent/ws`）。
> 本文下方的 `POST /api/v1/agent/report` 是初始设计记录，当前接口以 `docs/API.md` 为准。

按阶段顺序执行，每个阶段独立可验证。Go module 名为 `SigxorOperations`，桌面版二进制为 `SigxorOperations.exe`；
新增第二个二进制 `agent`（客户端 exe），module 不拆分，直接在仓库内加 `cmd/agent`。

---

## 1. 目标架构

```
被监控服务器 N 台                                管理服务器（单 Go 二进制）
┌──────────────────────────┐
│  agent.exe（新增客户端）   │   HTTPS POST /api/v1/agent/report
│  gopsutil 采集:           │ ────────────────────────────▶  ┌─────────────────────────────┐
│  CPU/内存/负载/磁盘/IO/    │   X-Agent-Key 认证             │ 燧岚运维（sigxoroperations 二进制）  │
│  网卡/Top进程/系统服务     │ ◀────────────────────────────  │                             │
└──────────────────────────┘   GET /api/v1/agent/config      │  · 备份（现有，不动）         │
                               （可选：下发采集间隔）          │  · 探针/心跳（现有，不动）     │
┌──────────────────────────┐                                 │  · 服务器指标接收/存储/告警    │
│  授权验证客户端（桌面软件） │   POST /api/v1/licenses/verify  │  · 授权发放与验证             │
│  machine_code + license   │ ────────────────────────────▶  │  · Webhook 通知（现有，扩展）  │
└──────────────────────────┘                                 └─────────────────────────────┘
```

核心概念变化：

| 概念 | 现状 | 变化 |
|---|---|---|
| App（应用） | 备份/探针/心跳的归属单位 | 保留不动，备份与心跳继续挂 App |
| Host（服务器） | 无（App 上只有一个 `Server` 文本字段） | **新增一等实体**，agent 上报的归属单位 |
| License（授权） | 无 | **新增**，机器码 → license_key 的发放/验证 |

---

## 2. 调研结论与复用资产

### 2.1 fireneb-auth（授权系统）

不是通用 IAM，而是「按机器码发放/验证软件授权 + 版本更新分发」，架构与本项目同构
（Go 单二进制 + 纯 Go SQLite + Vue3/Element Plus + JWT）。可直接复用：

| 源文件（`_archived/fireneb-auth/server/`） | 用途 | 去向 |
|---|---|---|
| `security.go` | IP 限流、登录失败锁定、token 黑名单（内存实现，~170 行） | `internal/webapi/security.go` |
| `handlers_license.go` + `db.go` 中 license 部分 | 授权 CRUD / 验证 / 激活逻辑 | `internal/webapi/licenses.go` + `internal/storage/licenses.go` |
| `timeutil.go` 的 `hasNewerVersion` | 点分版本比较 | 阶段 7 agent 自更新用 |
| `handlers_update.go` | 更新文件分发（目录 + 白名单） | 阶段 7（可选） |

注意：原版 `POST /api/verify_license` 是完全公开端点，任何人可枚举机器码探测授权状态。
集成时必须加防护：端点级 IP 限流（security.go）+ 可选的 app 绑定密钥（见阶段 6）。

### 2.2 monitor（系统监控）

单机自监控架构（collector → SQLite → 告警引擎 → WS/REST），**没有 agent 上报协议**，
所以「agent exe + 接收端」是新建的，但以下代码几乎原样搬运：

| 源文件（`_archived/monitor/backend/`） | 用途 | 去向 |
|---|---|---|
| `internal/collector/collector.go` | 采集循环骨架（动态间隔、panic 恢复、首轮基线、接口注入） | `internal/agent/collector/` |
| `internal/collector/metrics.go` | CPU/内存/负载/磁盘用量/磁盘 IO/网卡速率采集（含 lo 排除、计数器回退保护） | 同上 |
| `internal/collector/proc.go` | 8 worker 并发 Top-N 进程采样 | 同上 |
| `internal/collector/service_linux.go` / `service_windows.go` / `service_other.go` | 跨平台服务状态采集（Windows 用最小权限 SCM，普通用户可运行） | 同上 |
| `internal/model/models.go` 的 `MetricSnapshot/ProcessSample/ServiceState/DiskUsage/DiskIORate/NetRate` | agent→服务端上报 payload 结构（JSON 序列化直传） | `internal/agentproto/`（协议包，agent 与服务端共用） |
| `internal/alert/engine.go` + `rule.go` | 告警状态机（连续 N 周期、去重、冷却、恢复通知，~300 行） | `internal/metricalert/`，状态 key 从「规则×target」改为「规则×host×target」 |
| `internal/api/metrics.go` 的 `downsample` | 历史曲线降采样（分桶取平均，≤1000 点） | `internal/storage/hosts.go` |
| `internal/store/cleanup.go` | SQLite 分批过期清理（主键子查询 DELETE） | 扩展 `internal/retention/` |
| `internal/manager/` 全包 | 进程 kill/restart、服务 start/stop（跨平台） | **阶段 8（可选）**：agent 远程应急处置 |

不适合复用：React 前端（本项目是 Vue3+Element Plus，仅参考页面功能清单）、
gin/gorm-jwt 等框架差异部分、monitor 单机假设的查询逻辑。

### 2.3 本项目现有的、直接挂接的扩展点

| 扩展点 | 位置 |
|---|---|
| AutoMigrate 表注册 | `internal/storage/db.go` |
| X-API-Key 认证中间件（agent key 照此写 X-Agent-Key） | `internal/webapi/v1.go` `requireAPIKey` |
| 后台周期任务模式（Sweeper：ticker + ctx） | `internal/probe/sweeper.go`，agent 掉线判定照此写 |
| 事件 + Webhook 通知 | `internal/storage/events.go` + `internal/notify/webhook.go`，指标告警直接产出 Event |
| 过期清理任务 | `internal/retention/cleaner.go`，加指标表清理 |
| 前端路由/菜单/页面模板 | `web/src/router.js` + `AppLayout.vue` + 现有 Views |

---

## 3. 新增数据模型（GORM，全部进 `db.go` 的 AutoMigrate）

```go
// 服务器（agent 的归属单位）
type Host struct {
    ID               uint   `gorm:"primaryKey"`
    MachineID        string `gorm:"uniqueIndex;size:64;not null"` // agent 首次启动生成的机器指纹（uuid）
    Hostname         string `gorm:"size:255;not null"`
    Name             string `gorm:"size:128"`              // 管理员起的别名
    OS               string `gorm:"size:32"`               // windows | linux | darwin
    OSVersion        string `gorm:"size:128"`
    Arch             string `gorm:"size:32"`
    AgentVersion     string `gorm:"size:64"`
    CPUCores         int
    MemTotal         int64
    PublicIP         string `gorm:"size:64"`
    Tags             string `gorm:"size:512"`              // JSON []string
    Enabled          bool   `gorm:"default:true"`
    Status           string `gorm:"size:16;default:unknown"` // online | offline | unknown
    OfflineAfterSec  int    `gorm:"default:120"`            // 掉线判定阈值
    LastReportAt     *time.Time
    FirstSeenAt      time.Time
    Note             string `gorm:"size:1024"`
    CreatedAt / UpdatedAt
}

// agent 密钥（与 APIKey 同构：只存 SHA-256，明文只显示一次，前缀 agk_）
type AgentKey struct {
    ID         uint   `gorm:"primaryKey"`
    HostID     uint   `gorm:"index;not null"`
    KeyHash    string `gorm:"uniqueIndex;size:64;not null"`
    Prefix     string `gorm:"size:16"`
    LastUsedAt *time.Time
    RevokedAt  *time.Time
    CreatedAt  time.Time
}

// 指标快照（明细 JSON 列的设计照抄 monitor：单分区/单网卡历史可用 json_extract 查）
type HostSnapshot struct {
    ID         uint `gorm:"primaryKey"`
    HostID     uint `gorm:"index:idx_snap_host_time,priority:1;not null"`
    Ts         time.Time `gorm:"index:idx_snap_host_time,priority:2;not null"`
    CPUUsage   float64
    CPUCores   int
    Load1/5/15 float64        // 仅 Linux
    MemTotal/Used/Avail/UsagePct int64/float64
    SwapTotal/SwapUsed  int64
    DiskUsage  string `gorm:"type:text"`  // JSON: [{mount,total,used,usedPct}]
    DiskIO     string `gorm:"type:text"`  // JSON: [{device,readBps,writeBps,readIops,writeIops}]
    Net        string `gorm:"type:text"`  // JSON: [{name,rxBps,txBps}]
    NetRx/TxBps int64                     // 汇总
    UptimeSec  int64
}

// 进程样本 / 服务状态（host_id + ts 复合索引，保留天数比快照短）
type HostProcess struct { HostID, Ts, PID, Name, User, CPUPercent, MemPercent, MemRSS, State, Cmdline }
type HostService struct { HostID, Ts, Name, Description, ActiveState, IsActive, Enabled, MainPID, ExitCode }

// 软件授权
type License struct {
    ID             uint   `gorm:"primaryKey"`
    MachineCode    string `gorm:"uniqueIndex;size:128;not null"`
    LicenseKey     string `gorm:"size:64;not null"`
    Name           string `gorm:"size:128"`       // 备注名
    ValidUntil     time.Time              // 按天粒度
    IsActive       bool   `gorm:"default:true"`
    AppID          *uint  `gorm:"index"`         // 可选绑定到 App，verify 时需带对应 key
    LastVerifiedAt *time.Time
    CreatedAt / UpdatedAt
}

// 授权审计日志（管理员操作留痕，照抄 fireneb-auth audit_logs）
type LicenseAudit struct { ID, Username, Action, MachineCode, Detail, CreatedAt }

// 指标告警规则（状态机运行态放内存，参考 monitor engine）
type MetricRule struct {
    ID, Name, HostID *uint(空=全部主机), Metric, Target, Operator, Threshold,
    DurationTicks, Severity, CooldownSec, NotifyOnResolve, Enabled, CreatedAt/UpdatedAt
}
```

`Event` 表加 `HostID *uint` 列，新增事件 kind：`host_offline`、`host_online`、`metric_firing`、
`metric_resolved` —— 复用现有 Webhook 通知链路，零改动。

**写入量与保留策略**（SQLite 压力评估，10 台服务器、上报间隔 30s）：

| 表 | 行/天 | 默认保留 | 说明 |
|---|---|---|---|
| host_snapshots | ~29k | 7 天 | 主存储 |
| host_processes | ~58k（10 进程×60s 间隔） | 2 天 | agent 进程采样间隔 60s，非 30s |
| host_services | ~29k | 3 天 | |
| metric_alert_events → Event | 极少 | 沿用现有 90 天 | |

在 `internal/retention/cleaner.go` 加这三张表的分批清理，天数进 `settingDefaults`。

---

## 4. Agent（客户端 exe）设计

新增 `cmd/agent/main.go`，采集逻辑放 `internal/agent/`（collector 从 monitor 搬运改造）：

- **机器指纹**：首次运行生成 UUID 存本地文件（`%ProgramData%/sigxor-ops-agent/agent.id` 或
  `/var/lib/sigxor-ops-agent/agent.id`），加上 hostname 一起作为 MachineID 上报，跨重启稳定。
- **认证**：管理员在后台「服务器」页新建 Host → 生成一次性 agent key（`agk_...`）→
  agent 配置文件填入。与服务端 APIKey 同构，服务端只存哈希。
- **上报**：单端点 `POST /api/v1/agent/report`，一次带全量（host 信息 + 快照 + Top 进程 + 服务状态），
  服务端 upsert Host 并落三张表。失败本地缓存最近 1 次快照，下轮补报（简单重试即可，不做队列）。
- **配置**：`-c agent.yaml`（server_url、agent_key、interval_sec、process_interval_sec、
  service_interval_sec、process_top_n），默认 30/60/60/10。
- **服务化**：
  - Windows：文档写 `sc.exe create sigxor-ops-agent binPath= ... start= auto`（monitor 的做法），
    阶段 7 可加 `-install` 自注册。
  - Linux：提供 systemd unit 模板（照抄 `deploy/monitor.service` 的低权限写法）。
  - 采集本身普通用户即可运行（monitor 的最小权限 SCM + systemd user bus 实践）。
- **构建**：Makefile 加 `agent` / `agent-cross` 目标，
  `CGO_ENABLED=0 go build -o bin/agent-windows-amd64.exe ./cmd/agent` 等（照抄现有 cross 目标写法）。

---

## 5. API 设计（服务端新增）

```
# agent（X-Agent-Key）
POST /api/v1/agent/report          # 全量上报，服务端 upsert host + 落表 + 刷新 last_report_at
GET  /api/v1/agent/config          # 可选：下发 interval（阶段 2 可不实现）

# 管理端（JWT，照现有风格）
GET/POST        /api/hosts                     # 列表（状态/标签筛选）/ 手工新建
GET/PATCH/DELETE /api/hosts/{id}               # 详情（含最新快照）/ 改名打标签停用 / 归档
GET             /api/hosts/{id}/keys           # agent key 管理
POST            /api/hosts/{id}/keys           # 生成 key（明文只返回一次）
DELETE          /api/hosts/{id}/keys/{keyId}
GET             /api/hosts/{id}/metrics/history?metric&from&to&target   # 降采样 ≤1000 点
GET             /api/hosts/{id}/processes?ts=  # 某时刻 Top 进程（默认最新）
GET             /api/hosts/{id}/processes/names
GET             /api/hosts/{id}/services?state=
GET             /api/hosts/{id}/services/names
GET/POST        /api/metric-rules              # 指标告警规则 CRUD
GET/PUT/DELETE  /api/metric-rules/{id}

# 授权（公开 + 限流）
POST /api/v1/licenses/verify    # {machine_code} → 有效/过期/禁用/不存在（403/404 语义照原版）
POST /api/v1/licenses/activate  # {machine_code, license_key}
# 管理端（JWT）
GET/POST      /api/licenses                     # 列表（搜索/状态筛选/分页）/ 新建（自动生成 key）
POST          /api/licenses/{id}/revoke | restore | extend
DELETE        /api/licenses/{id}
GET           /api/licenses/stats               # 总数/有效/即将过期/失效
GET           /api/license-audits               # 审计日志
```

---

## 6. 前端新增页面（Vue3 + Element Plus，照现有 Views 风格）

| 页面 | 内容 | 参考现有 |
|---|---|---|
| `HostsView.vue` 服务器列表 | 状态点（在线/掉线）、OS、IP、agent 版本、最新 CPU/内存、标签筛选 | `AppsView.vue` |
| `HostDetailView.vue` 服务器详情 | 指标曲线（ECharts，折线，时间范围选择）、Top 进程表、服务状态表、agent key 管理 | `ProbeDetailView.vue` |
| `MetricRulesView.vue` 指标告警 | 规则 CRUD（指标/比较符/阈值/持续周期/严重度/冷却） | `ProbesView.vue` |
| `LicensesView.vue` 授权管理 | 统计卡片 + 列表（搜索/状态筛选/分页）+ 发放/延期/吊销弹窗 + 审计日志 Tab | fireneb-auth `Dashboard.vue` 的交互逻辑（换 Element Plus 实现） |
| `OverviewView.vue` 改造 | 顶部加服务器在线数 / 授权即将过期数卡片 | 现有 |

依赖：`npm i echarts`（唯一新增前端依赖）。路由与菜单在 `router.js` + `AppLayout.vue` 注册。

---

## 7. 阶段划分（按此顺序逐阶段执行）

### 阶段 0：定位与文档（半天）
- [ ] README.md、docs/README.md 的项目定位改为「SigxorOperations 燧岚运维：数据备份 · 服务器监控 · 软件授权验证」
- [ ] `web/index.html` 标题、登录页副标题相应微调（「备份与探活管理平台」→「一体化运维平台」）
- [ ] docs 目录新增本计划的可浏览版本（`server.go` 的 `docFile` 白名单加新文件名，可选）
- [ ] `go get github.com/shirou/gopsutil/v4`（monitor 用 v3，直接上 v4，API 兼容）
- **验收**：`make build` 通过，文档定位准确

### 阶段 1：Host 数据模型 + agent 上报 API（1 天）
- [ ] `internal/storage/models.go`：Host / AgentKey / HostSnapshot / HostProcess / HostService
- [ ] `internal/storage/hosts.go`：upsert、列表/详情、最新快照、历史查询（含降采样）、
      `ListOffline()`（照 `HeartbeatStore.ListStale` 写法）
- [ ] `internal/webapi/hosts.go`：`/api/v1/agent/report`（`requireAgentKey` 中间件照
      `requireAPIKey` 写）+ `/api/hosts*` 管理端点，注册进 `server.go` 路由
- [ ] `internal/probe/` 旁新建 `internal/agent/sweeper.go`：Host 掉线判定 → 产出
      `host_offline` / `host_online` 事件（照 Sweeper 模式，main.go 里 go 起来）
- [ ] `internal/webapi/server_test.go` 加上报/掉线用例
- **验收**：curl 模拟 agent 上报 → Host 建立、快照落库、停止上报 2 分钟后出现 host_offline 事件并触发 webhook

### 阶段 2：Agent exe（1–1.5 天）
- [ ] 搬运 monitor `internal/collector/*` → `internal/agent/collector/`，
      把落库调用替换为「组装 payload → POST /api/v1/agent/report」（协议结构体放
      `internal/agentproto/`，服务端复用同一包，避免字段漂移）
- [ ] `cmd/agent/main.go`：flag 解析、机器指纹、上报循环（panic 恢复 + 失败重试）、优雅退出
- [ ] Makefile：`agent`、`agent-cross` 目标（windows-amd64 / linux-amd64 / linux-arm64）
- [ ] `deploy/agent.service` systemd 模板 + README 的 Windows `sc.exe` 安装说明
- [ ] 真机验证：本机跑 agent → 后台看到在线、指标入库
- **验收**：Windows 与 Linux 各一台跑 agent，服务器列表双机在线，详情页有数据

### 阶段 3：保留清理 + 历史查询 API（半天）
- [ ] `internal/retention/cleaner.go` 加三张指标表的分批清理（照 monitor `store/cleanup.go`）
- [ ] 快照/进程/服务保留天数进 `settingDefaults`，设置页加输入项
- [ ] `/api/hosts/{id}/metrics/history` 降采样、`/processes`、`/services` 联调
- **验收**：把保留天数改成 0.02 天级别验证清理生效；前端临时页或 curl 验证降采样点数 ≤1000

### 阶段 4：服务器前端页面（1.5 天）
- [ ] `npm i echarts`；封装一个可复用的折线图组件（`web/src/components/LineChart.vue`）
- [ ] `HostsView.vue` / `HostDetailView.vue` / agent key 弹窗
- [ ] `router.js` + `AppLayout.vue` 菜单注册；`OverviewView.vue` 加服务器统计卡
- **验收**：浏览器走通 列表 → 详情 → 曲线缩放/时间范围 → 进程/服务表

### 阶段 5：指标告警（1 天）
- [ ] `internal/storage/metricrules.go` + `/api/metric-rules*`
- [ ] `internal/metricalert/engine.go`：从 monitor `alert/engine.go` 移植，状态 key
      「规则×host×target」，firing/resolved 产出 Event（走现有 webhook），冷却/去重语义保留
- [ ] `MetricRulesView.vue`；Event 列表/详情支持按 Host 过滤
- **验收**：建一条 CPU > 1% 持续 1 周期的规则 → 收到 webhook，恢复后收到 resolved

### 阶段 6：授权模块（1.5 天）
- [ ] `internal/storage/licenses.go`（License / LicenseAudit + key 生成规则照原版：
      machine_code 哈希取 32 字符）
- [ ] `internal/webapi/licenses.go`：verify / activate（公开）+ 管理 CRUD / stats / audits；
      **security.go 限流中间件**（从 fireneb-auth 搬）先挂在 verify/activate 上，
      顺手把登录失败锁定也挂到 `/api/auth/login`
- [ ] 可选 App 绑定：License.AppID 非空时 verify 需带该 app 的 X-API-Key
- [ ] `LicensesView.vue`（统计卡 + 列表 + 发放/延期/吊销弹窗 + 审计 Tab）
- **验收**：发放 → 客户端 verify 通过 → 过期/吊销后 verify 返回 403；审计日志有记录；限流生效

### 阶段 7：收尾与可选增强（按需）
- [ ] docs：API.md / openapi.yaml / DEPLOY.md 补 agent 与 license 章节；冒烟脚本
      `scripts/smoke.py` 加 agent 上报与 license 流程
- [ ] （可选）版本更新分发：`/api/check_update` + 更新文件管理，agent `-update` 自更新
      （复用 fireneb-auth `handlers_update.go` + `hasNewerVersion`）
- [ ] （可选）agent 远程应急处置：移植 monitor `internal/manager/`，服务端下发
      kill/restart/start/stop 指令（agent 拉模式轮询指令表，避免开入站端口）
- [ ] （可选）通知渠道扩展：SMTP/飞书/钉钉等（monitor `internal/notifier/`，Webhook 已够用则缓）
- [ ] （可选）agent `-install` Windows 服务自注册（`golang.org/x/sys/windows/svc`）

---

## 8. 风险与注意事项

1. **SQLite 写入量**：指标表是本项目第一张高频写入表。保持 WAL + busy_timeout（已有），
   上报默认 30s 而非 monitor 的 10s，进程采样 60s + Top 10。单机 ≤50 台服务器没问题；
   更多时优先调大上报间隔，不要急着上 TSDB。
2. **时间统一 UTC**：沿用现有 `NowFunc` UTC 约定；agent 时间不可信，服务端收到后用
   服务端时间落 `Ts`，agent 时间仅作参考字段。
3. **公开 verify 端点**：原版完全裸奔。集成版必须挂 IP 限流；对外正式使用时启用 App 绑定。
4. **agent 密钥与 APIKey 隔离**：X-Agent-Key 与 X-API-Key 分开校验、分开前缀（agk_/sxo_），
   避免 agent key 被拿来调备份 API。
5. **gopsutil 平台差异**：load 仅 Linux（monitor 已处理，直接照搬返回 0）；
   Windows 服务采集用最小权限 SCM，不要改成 `mgr.Connect()`。
6. **采集器搬运时的解耦**：monitor collector 通过 `SetAlertEngine/SetSampleUpdater/SetHub`
   注入依赖，搬运时删掉这三个注入点，替换为单一 `Reporter` 接口（上报 HTTP），
   不要把告警引擎塞进 agent——告警在服务端算，agent 保持薄。
7. **每阶段结束跑全量验证**：`go test ./...` + `npm run build` + `make build`，
   通过后再进下一阶段。
