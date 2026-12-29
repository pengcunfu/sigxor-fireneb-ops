# SigXorOps 燧岚运维台 桌面版（Wails）

这个目录是 Wails v2 的桌面入口。它**不是**一个独立的 SPA：`app.Start` 在进程内启动与
命令行版完全相同的 HTTP 服务（只监听 `127.0.0.1` 的随机端口），Wails 的 WebView 首次
请求时被重定向到该地址。这样浏览器能力（SPA 路由、Cookie 会话、下载、WebSocket SSH
终端）全部保持原样，桌面版和服务器版共用同一套后端与前端。

```
Wails WebView ──加载──▶ http://127.0.0.1:<随机端口>  (app.Start 的 HTTP 服务)
      │
      └── 编辑器中打开：远程服务器 ──ssh -R──▶ 服务器 127.0.0.1:18095
                                              ▲
                                     fireneb-ops-agent WebSocket 上报
```

agent 与平台之间使用 WebSocket 长连接（`/api/v1/agent/ws`），SSH 隧道转发的是原始 TCP，
因此 WebSocket 可以透明穿过隧道，不需要额外配置。

## 构建

```bash
make pc       # 开发模式：wails dev，Go 热重载 + DevTools
make desktop  # 正式构建
# 产物：desktop/build/bin/fireneb-ops.exe
```

`make pc` 固定使用 `localhost:34117` 作为 Wails 开发服务器端口，避免与本机其他 Wails
项目（默认 34115）冲突。修改前端后先 `make build-web`，再刷新桌面窗口。

`make desktop` 会依次：

1. `npm ci && npm run build` 生成 `web/dist`（由 `web/embed.go` 内嵌）；
2. 交叉编译 linux/amd64、linux/arm64 的 agent 到 `internal/agentdist/bin`（由
   `agentdist` 内嵌，首次启动释放到 `<data_dir>/updates`）；
3. 在 `desktop/` 下执行 `wails build`。

依赖：Go、Node.js 20+、Wails CLI、Windows WebView2 Runtime。

## 代码约定

- `main.go` 带 `//go:build desktop || dev` 标签，因此普通的 `go build ./...` /
  `go test ./...` 不会编译 Wails 依赖；`wails build` 会自动加 `desktop` 标签。
- 窗口尺寸在 `main.go` 的 `options.App` 中：默认 1280×760，最小 1024×640，
  最大 1600×900（DIP）。不要恢复全屏启动。
- 数据目录：`os.UserConfigDir()/FirenebOps/data`，可用 `-data-dir` 或
  `DATABAK_DATA_DIR` 覆盖；日志在同目录的 `logs/fireneb-ops.log`。
- 登录状态：本地监听端口保存在 `<数据目录>/listen_port` 并在后续启动复用，WebView 的
  localStorage 来源因此保持稳定；桌面模式登录有效期为 30 天，重新打开无需再次登录。
- 隧道由 `internal/tunnel` 维护，远端固定监听 `127.0.0.1:18095`。这个端口是
  agent 配置的一部分，**不要随意修改**；改了必须重新安装所有 agent。
