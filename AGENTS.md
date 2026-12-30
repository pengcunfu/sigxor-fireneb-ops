# AGENTS.md

给在本仓库工作的 AI 编码助手（Claude Code / Cursor / Codex 等）的说明，人类贡献者同样适用。
与 `Makefile`、`scripts/verify-version.ps1` 冲突时以脚本实际校验为准。

## 项目

**SigxorOperations**（显示名「燧岚运维」）：数据备份 · 服务器监控 · 软件授权验证一体化桌面运维平台，Go + Wails v2 桌面壳 + 内嵌本地 HTTP 服务 + Vue 3 管理后台。桌面版数据目录、内嵌 API 与 agent 分发都在本仓库。

- `main.go`、`wails.json`：Wails 桌面入口与项目配置
- `internal/`：配置、数据目录、存储、探针、备份、webapi 等
- `cmd/agent/`、`internal/agent/`、`internal/agentproto/`：运维 Agent 组件
- `frontend/`：Vue 3 + Vite + Element Plus 管理后台
- `build/windows/installer/project.nsi`：NSIS 安装脚本
- `scripts/`：版本、安装包与冒烟脚本

## 常用命令

```bash
make build-web   # 构建前端 -> frontend/dist
make build       # 构建 Wails 桌面版 -> build/bin/SigxorOperations.exe
make publish     # 便携 zip（绿色版）-> publish/release/
make package     # NSIS 安装包 -> dist/installer/SigxorOperations-Setup-<版本>-win-x64.exe
make agent       # 构建 bin/sigxor-ops-agent
make test        # Go 单元测试
make verify      # 校验 VERSION / wails.json / CHANGELOG 一致
make clean
```

## 硬性约定

1. **提交信息用中文**：`类型: 标题` 加详细正文；**绝不添加 AI 署名**。
2. **`Makefile` 保持纯 ASCII**：`LC_ALL=C grep -c '[^ -~\t]' Makefile` 必须为 `0`。
3. **版本号三处同改**：`VERSION`、`wails.json` 的 `info.productVersion`、`CHANGELOG.md`；改完跑 `make verify`。
4. **品牌**：英文产品标识 `SigxorOperations`（Go 模块名、可执行文件 `SigxorOperations.exe`、安装目录 `%LOCALAPPDATA%\Programs\SigxorOperations`、卸载键、安装脚本）；中文显示名「燧岚运维」；品牌英文固定写作 `Sigxor`（`BRAND-01`、`BRAND-03`、`BRAND-07`）。旧标识 `SigxorOps`、`SigXorOps`、`fireneb-ops` 与旧显示名「燧岚运维台」只在安装 / 卸载清理、旧数据只读导入与历史 `CHANGELOG.md` 中出现（`BRAND-08`）。
5. **开始菜单**：`$SMPROGRAMS\SigxorOperations` 目录只创建「燧岚运维.lnk」一个启动快捷方式，不创建英文别名与卸载快捷方式；桌面快捷方式为可选组件且默认不勾选；安装与卸载清理旧别名（`Sigxor Ops` / `SigXor Ops`）、旧显示名与旧标识入口（`BRAND-05`）。
6. **数据目录**：`%APPDATA%\SigxorOperations\data`（macOS `~/Library/Application Support/SigxorOperations/data`，Linux `~/.config/SigxorOperations/data`），数据库 `sigxor-operations.db`，日志 `logs/sigxor-operations.log`，端口文件 `listen_port`；可用 `-data-dir` 或 `SIGXOROPERATIONS_DATA_DIR` 覆盖（`DATA-01`、`DATA-03`、`DATA-07`）。首次启动由 `internal/datadir` 依次只读导入旧标识目录 `SigxorOps`、`SigXorOps`、`FirenebOps`、`fireneb-ops` 的 `data`，幂等、不改不删旧目录、失败不阻塞启动（`DATA-05`）；卸载默认保留数据，仅在确认后删除新数据目录（`DATA-06`）。
7. **环境变量前缀**：`SIGXOROPERATIONS_`（`DATA_DIR`、`LISTEN`、`DB_PATH`、`JWT_SECRET`、`ADMIN_USERNAME`、`ADMIN_PASSWORD`、`LOG_LEVEL`、`MAX_UPLOAD_BYTES`；前端开发 `SIGXOROPERATIONS_DEV_URL`；冒烟脚本 `SIGXOROPERATIONS_BASE_URL` 等）。
8. **运维 Agent 组件独立命名**：命令 / 二进制 / systemd 服务 / 更新文件名 / 协议仍为 `sigxor-ops-agent`，并保留 `fireneb-ops-agent`、`smon-agent` 旧名兼容；不要因为桌面产品改名而修改这些命令名或协议名。模块导入路径随 Go 模块 `SigxorOperations` 更新。
9. **前端**：`frontend/dist` 由 `make build-web` 生成并被 `go:embed` 嵌入；localStorage 键使用 `sigxoroperations_*` 前缀。
10. **安装包**：`build/windows/installer/project.nsi` 含中文，必须保存为 UTF-8 with BOM；卸载只删除新数据目录 `%APPDATA%\SigxorOperations\data`（确认后），旧数据目录保留不动。
