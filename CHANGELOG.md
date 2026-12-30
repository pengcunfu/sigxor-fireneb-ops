# Changelog

本文件记录 SigxorOps（燧岚运维台）各版本的用户可见变更。版本号与根目录 `VERSION`、`wails.json` 的 `info.productVersion` 保持一致（`make verify` 校验）；发布新版本时先在此补写条目，再执行 `scripts/bump-version.ps1` 与 `make release`。

格式基于 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)。

## [未发布]

### 变更

- 按 BRAND-01、BRAND-07 将产品标识由 `fireneb-ops` / `SigXorOps` 统一为 `SigxorOps`（中文显示名「燧岚运维台」，英文搜索别名「Sigxor Ops」）：Go 模块、工程与可执行文件（`SigxorOps.exe`）、Wails 配置与窗口/前端文案、发布脚本与工作流同步；agent 二进制与服务名改为 `sigxor-ops-agent`，日志改为 `sigxor-ops.log`，环境变量前缀改为 `SIGXOROPS_`，API 密钥前缀改为 `sxo_`
- 桌面数据目录统一为 `%APPDATA%\SigxorOps\data`（数据库 `sigxor-ops.db`）；首次启动只读导入旧目录 `%APPDATA%\FirenebOps\data`，不修改、不删除旧目录（BRAND-08）
- 新增 Wails NSIS 安装器（`build/windows/installer/project.nsi`）：安装到 `%LOCALAPPDATA%\Programs\SigxorOps`，开始菜单目录 `SigxorOps` 只创建「燧岚运维台」与「Sigxor Ops」两个启动快捷方式，不创建卸载快捷方式，桌面快捷方式可选且默认不勾选；安装与卸载清理旧名 `fireneb-ops` / `SigXorOps` 遗留入口并保留用户数据（BRAND-03 至 BRAND-06、BRAND-08）
- 按 `BRAND-01`、`BRAND-03`、`BRAND-07` 将产品英文标识由 `SigxorOps` 改为 `SigxorOperations`、中文显示名由「燧岚运维台」改为「燧岚运维」：Go 模块与包路径、`wails.json`、`build/windows/info.json`、可执行文件（`SigxorOperations.exe`）、安装目录、安装脚本（`build/windows/installer/project.nsi`）、注册表卸载键、`Makefile`、脚本、工作流与前端文案同步；环境变量前缀改为 `SIGXOROPERATIONS_`，日志改为 `sigxor-operations.log`，COS 默认前缀改为 `SigxorOperations/`
- 桌面数据目录改为 `%APPDATA%\SigxorOperations\data`（数据库 `sigxor-operations.db`）；首次启动依次只读导入旧标识目录 `%APPDATA%\SigxorOps\data`、`%APPDATA%\SigXorOps\data`、`%APPDATA%\FirenebOps\data` 与 `%APPDATA%\fireneb-ops\data`，旧数据库 `sigxor-ops.db` / `databak.db` 及 WAL/SHM/journal 映射为新文件名，幂等、只读、失败不阻塞启动，旧目录不修改、不删除（`DATA-05`）
- 开始菜单按 `BRAND-05` 只创建「燧岚运维.lnk」一个启动快捷方式，不再创建英文别名快捷方式；安装与卸载按 `BRAND-08` 清理旧别名 `Sigxor Ops` / `SigXor Ops`、旧显示名「燧岚运维台」与旧标识 `SigxorOps` / `SigXorOps` / `fireneb-ops` 的开始菜单目录与快捷方式、桌面快捷方式、Run 值、卸载键与旧安装目录；卸载保留数据，仅确认后删除新数据目录
- 运维 Agent 组件保持独立命名：命令、二进制、systemd 服务与协议仍为 `sigxor-ops-agent`（保留 `fireneb-ops-agent` / `smon-agent` 旧名兼容），仅模块导入路径与显示文案随产品更新

## [0.2.0] - 2026-11-17

### 新增

- 推送式备份：各服务器自行导出数据后经预签名地址直传腾讯云 COS（本地目录后端用于开发调试），平台只保存备份元数据
- 多应用隔离：每个应用独立 API Key（仅存 SHA-256 哈希），按应用筛选、下载与清理备份
- 主动探活与心跳上报：HTTP / TCP 定时探测、连续失败阈值、心跳超时离线标记与恢复事件
- 服务器监控：内置 agent 通过 WebSocket 上报 CPU、内存、磁盘、网络、Top 进程与系统服务，支持在后台一键安装 `fireneb-ops-agent`
- 事件与通知：探针异常 / 恢复、心跳超时 / 恢复、备份逾期统一记录并支持通用 JSON webhook
- 内嵌 Vue 3 + Vite + Element Plus 管理后台，构建产物随桌面程序发布，提供 `/docs` 在线 API 文档
- 仅保留 Wails v2 桌面版，移除独立部署的 Web 版本与登录界面，启动后自动进入控制台

### 变更

- 项目结构迁移为标准 Wails v2 布局（`cmd/agent`、`internal/`、`frontend/`），服务端与 agent 版本号统一并在侧边栏展示
