# SigxorOperations 燧岚运维 文档

SigxorOperations 燧岚运维（Wails 桌面版）是一个用 Go 编写的桌面一体化运维平台：**数据备份 · 服务器监控 · 软件授权验证**。SQLite 只保存元数据，备份文件写入腾讯云 COS（本地目录用于开发调试），内置 Vue 管理后台与开放 API。

## 快速导航

| 文档 | 内容 |
|---|---|
| [API 文档](/docs/api) | 开放 API、管理 API、鉴权、错误码、直传流程 |
| [OpenAPI 3](/docs/openapi) | 可直接导入 Postman / Apifox 的接口定义 |

## 平台能力

- **推送式备份**：各服务器用自己的脚本导出数据后上传，备份链路不依赖 SSH，能穿透 NAT。新建服务器时登记的 SSH 连接信息用于运维，密码与私钥以 AES-GCM 加密保存。
- **对象存储直传**：COS 后端下平台只签发预签名 PUT 地址并保存元数据，文件由接入方直接写入 COS，上传和下载都不经过 Go 进程。
- **多应用隔离**：每个应用独立 API Key（只存 SHA-256 哈希），只能访问自己的备份与状态。
- **主动探活**：HTTP / TCP 定时探测，支持期望状态码、失败阈值、状态迁移与手动检查。
- **心跳上报**：应用定时上报实例状态，超时自动标记离线并产生事件。
- **服务器监控（Agent）**：在每台被监控服务器上运行轻量 agent，定时上报 CPU/内存/负载/磁盘/IO/网卡/Top 进程/系统服务状态；掉线自动告警，支持阈值指标告警与历史曲线。
- **软件授权验证**：按机器码发放/验证/激活软件授权，支持禁用、延期、应用绑定与操作审计。
- **事件与通知**：探针异常、心跳超时、备份逾期、服务器掉线、指标告警统一记录，支持通用 JSON webhook。

## 服务器监控 Agent

在管理后台「服务器」页新建服务器（登记 SSH 信息）并生成 agent key（`agk_...`，只显示一次），然后二选一：

**方式一：后台一键安装（Linux systemd）**

先在「设置」页的「Agent 安装包」上传对应平台的 agent 二进制（或调用 `/api/updates`），然后在服务器详情页点「通过 SSH 安装 Agent」。平台会用登记的 SSH 凭据登录目标机，上传二进制、写入 `/etc/sigxor-ops-agent/agent.yaml` 与 `sigxor-ops-agent.service`，并执行 `systemctl enable` 与 `restart`。要求目标机为 Linux + systemd，SSH 用户为 root 或具备免密 sudo。

安装完成后可在服务器详情页或列表页点「终端」直接打开 SSH 会话。

**方式二：手动安装**

```bash
# 1. 分发 agent（make agent-dist 产物在 dist/ 下）
#    Windows: sigxor-ops-agent-<版本>-windows-amd64.exe  Linux: sigxor-ops-agent-<版本>-linux-amd64

# 2. 写配置（参见仓库 agent.example.yaml）
cat > agent.yaml <<'EOF'
server_url: http://127.0.0.1:18095
agent_key: agk_替换为你的key
interval_sec: 30
process_interval_sec: 60
service_interval_sec: 60
process_top_n: 10
EOF

# 3. 运行（普通用户即可，无需管理员）
./sigxor-ops-agent -c agent.yaml

# Windows 注册为服务（管理员）：
sc.exe create sigxor-ops-agent binPath= "C:\smon\sigxor-ops-agent.exe -c C:\smon\agent.yaml" start= auto

# Linux 注册为服务：参见仓库 deploy/agent.service
```

agent 首次运行会在配置同目录生成 `agent.id` 机器指纹，跨重启稳定。超过「掉线判定秒数」未上报即标记掉线并产生 `host_offline` 事件。指标告警在「指标告警」页配置：连续 N 个周期越限才触发，恢复自动产生恢复事件，全部走 webhook。

### Agent 自更新

在桌面版分发新版本（文件名必须符合 `sigxor-ops-agent-<版本>-<os>-<arch>[.exe]`，旧 `smon-agent-` 前缀仍兼容：

```bash
# 上传新版本（管理员 JWT，BASE_URL 为桌面版本地 HTTP 服务地址）
curl -X POST "$BASE_URL/api/updates" \
  -H "Authorization: Bearer $TOKEN" \
  -F "file=@dist/sigxor-ops-agent-1.1.0-windows-amd64.exe"

# 查看已分发版本 / 删除
curl "$BASE_URL/api/updates" -H "Authorization: Bearer $TOKEN"
```

在各台服务器上执行自更新（用 agent key 向平台检查并下载新版本，替换自身二进制）：

```bash
./sigxor-ops-agent -c agent.yaml -update
# 更新完成后重启服务：systemctl restart sigxor-ops-agent（Windows: sc.exe start sigxor-ops-agent）
```

Windows 下替换采用「改名旧 exe → 写入新 exe」方式，残留的 `.old` 文件会在下次启动时自动清理。

## 软件授权验证接入

后台「授权管理」页发放授权（输入客户端上报的机器码），客户端调用（公开端点，已限流）：

```bash
# 验证授权
curl -X POST "$BASE_URL/api/v1/licenses/verify" \
  -H 'Content-Type: application/json' \
  -d '{"machine_code":"客户端机器码"}'
# 200 授权有效 {"status":"success","valid_until":"2027-10-30","days_remaining":365}
# 403 已禁用/已过期 · 404 未找到

# 激活（机器码 + 授权码配对校验）
curl -X POST "$BASE_URL/api/v1/licenses/activate" \
  -H 'Content-Type: application/json' \
  -d '{"machine_code":"...","license_key":"..."}'
```

授权可绑定到某个应用：绑定后 verify 必须额外携带该应用的 `app_key`（即应用的 API Key），防止授权端点被枚举滥用。

## 接入流程（备份）

1. 打开后台，在「应用」页新建应用。
2. 在应用详情页新建 API 密钥，复制只显示一次的 `sxo_...`。
3. 在目标服务器上调用开放 API 上传备份：

```bash
# 1) 申请直传地址（COS 后端）
curl -sS -X POST "$SIGXOROPERATIONS_URL/api/v1/backups/presign" \
  -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
  -H 'Content-Type: application/json' \
  -d "{\"filename\":\"order.sql.gz\",\"kind\":\"mysql_dump\",\"size\":$(stat -c%s order.sql.gz)}"

# 2) 用返回的 url / headers 原样 PUT 文件

# 3) 调用 /api/v1/backups/complete 确认
```

本地后端会返回 `501`，此时改用 multipart 的 `POST /api/v1/backups`。完整脚本见代码仓库 `examples/` 目录。

4. 可选：定时上报心跳：

```bash
curl -X POST "$SIGXOROPERATIONS_URL/api/v1/heartbeat" \
  -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"instance":"web-1","status":"ok","version":"1.2.3"}'
```

## 运行桌面版

```bash
make run      # 开发模式：wails dev，Go 热重载 + DevTools
make build    # 正式构建，产物：build/bin/SigxorOperations.exe
```

桌面版启动后自动进入控制台，不需要登录界面。数据目录默认在系统用户配置目录下的 `SigxorOperations/data`（Windows 为 `%APPDATA%\SigxorOperations\data`），可用 `-data-dir` 或 `SIGXOROPERATIONS_DATA_DIR` 覆盖。

前端与 agent 构建：

```bash
make build-web        # 构建 frontend/dist，随后 make build / make run 会把新前端嵌入桌面程序
make agent            # 构建 bin/sigxor-ops-agent（本机平台）
make agent-dist       # 交叉编译 agent（windows/linux/darwin）
```

## 目录

```text
main.go                 Wails 桌面版入口
wails.json              Wails 项目配置
build/                  Wails 构建资源与产物 build/bin/
frontend/               Vue 3 + Vite + Element Plus 管理后台
cmd/agent/              监控 agent 客户端
internal/agentproto/    agent 与平台共用的上报协议
internal/agent/         agent 掉线判定 + 采集器（collector）
internal/metricalert/   指标告警状态机
internal/config/        启动引导配置
internal/storage/       GORM 模型与各类 Store
internal/blob/          存储抽象：local / 腾讯云 COS
internal/probe/         HTTP/TCP 探测、调度、心跳扫描
internal/retention/     备份保留、结果清理、逾期检测
internal/notify/        webhook 通知
internal/webapi/        管理 API、开放 API、文档与内嵌资源
docs/                   API、OpenAPI 与本文档
examples/               各数据库的备份接入脚本
```

## 安全提示

- 管理 API 使用 JWT，桌面版启动时自动签发本地会话；API Key 与 Agent Key 只存 SHA-256 且前缀隔离（`sxo_` / `agk_`）；登录密码使用 bcrypt；登录连续失败 5 次锁定 15 分钟。
- 授权验证端点公开但按 IP 限流；正式对外建议把授权绑定到应用并要求 `app_key`。
- 下载直链使用短期预签名；存储桶保持私有，不要打开公有读。
- 备份内容未在应用层加密；敏感数据请启用 COS 服务端加密（AES256），或在脚本中自行加密。
- 直传模式下 SHA-256 由客户端上报，平台通过 HEAD 校验对象存在与大小，但不会下载对象重新计算哈希。
