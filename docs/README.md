# databak 文档

databak 是一个用 Go 编写的自托管备份与探活平台：SQLite 只保存元数据，备份文件写入腾讯云 COS（本地目录用于开发调试），内置 Vue 管理后台与开放 API。

## 快速导航

| 文档 | 内容 |
|---|---|
| [API 文档](/docs/api) | 开放 API、管理 API、鉴权、错误码、直传流程 |
| [部署文档](/docs/deploy) | systemd、Nginx、COS 权限、CORS、备份自身数据 |
| [OpenAPI 3](/docs/openapi) | 可直接导入 Postman / Apifox 的接口定义 |

## 平台能力

- **推送式备份**：各服务器用自己的脚本导出数据后上传，平台不保存 SSH / 数据库密码，能穿透 NAT。
- **对象存储直传**：COS 后端下平台只签发预签名 PUT 地址并保存元数据，文件由接入方直接写入 COS，上传和下载都不经过 Go 进程。
- **多应用隔离**：每个应用独立 API Key（只存 SHA-256 哈希），只能访问自己的备份与状态。
- **主动探活**：HTTP / TCP 定时探测，支持期望状态码、失败阈值、状态迁移与手动检查。
- **心跳上报**：应用定时上报实例状态，超时自动标记离线并产生事件。
- **事件与通知**：探针异常、心跳超时、备份逾期统一记录，支持通用 JSON webhook。

## 接入流程

1. 登录后台，在「应用」页新建应用。
2. 在应用详情页新建 API 密钥，复制只显示一次的 `dbk_...`。
3. 在目标服务器上调用开放 API 上传备份：

```bash
# 1) 申请直传地址（COS 后端）
curl -sS -X POST "$DATABAK_URL/api/v1/backups/presign" \
  -H "X-API-Key: $DATABAK_API_KEY" \
  -H 'Content-Type: application/json' \
  -d "{\"filename\":\"order.sql.gz\",\"kind\":\"mysql_dump\",\"size\":$(stat -c%s order.sql.gz)}"

# 2) 用返回的 url / headers 原样 PUT 文件

# 3) 调用 /api/v1/backups/complete 确认
```

本地后端会返回 `501`，此时改用 multipart 的 `POST /api/v1/backups`。完整脚本见代码仓库 `examples/` 目录。

4. 可选：定时上报心跳：

```bash
curl -X POST "$DATABAK_URL/api/v1/heartbeat" \
  -H "X-API-Key: $DATABAK_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"instance":"web-1","status":"ok","version":"1.2.3"}'
```

## 本地运行

```bash
cp config.yaml.example config.yaml
make run
```

打开 <http://localhost:8095>。默认管理员为 `admin@fireneb.com` / `password`，首次登录后请立即修改。

前端开发：

```bash
make web-dev          # Vite 开发服务器，默认代理到 127.0.0.1:8095
make web              # 构建 web/dist，随后 make build 会把新前端嵌入二进制
```

## 目录

```text
cmd/databak/            启动装配
internal/config/        启动引导配置
internal/storage/       GORM 模型与各类 Store
internal/blob/          存储抽象：local / 腾讯云 COS
internal/probe/         HTTP/TCP 探测、调度、心跳扫描
internal/retention/     备份保留、结果清理、逾期检测
internal/notify/        webhook 通知
internal/webapi/        管理 API、开放 API、文档与内嵌资源
web/                    Vue 3 + Vite + Element Plus 管理后台
docs/                   API、部署、OpenAPI 与本文档
examples/               各数据库的备份接入脚本
```

## 安全提示

- 管理后台使用 JWT；API Key 只存 SHA-256；登录密码使用 bcrypt。
- 下载直链使用短期预签名；存储桶保持私有，不要打开公有读。
- 备份内容未在应用层加密；敏感数据请启用 COS 服务端加密（AES256），或在脚本中自行加密。
- 直传模式下 SHA-256 由客户端上报，平台通过 HEAD 校验对象存在与大小，但不会下载对象重新计算哈希。
