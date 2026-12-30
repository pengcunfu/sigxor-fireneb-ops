# 接入示例

这些脚本只依赖 `bash`、`curl` 和目标数据库的官方 CLI。复制到对应服务器后：

```bash
chmod +x *.sh
export SIGXOROPERATIONS_URL="https://bak.example.com"
export SIGXOROPERATIONS_API_KEY="sxo_..."     # 后台应用详情页创建，只显示一次
```

## 上传方式

`_common.sh` 的 `upload_backup` 会先请求 `/api/v1/backups/presign`：

- 平台使用 **腾讯云 COS**：返回预签名 PUT 地址，脚本把文件直接写入 COS，再由
  `/api/v1/backups/complete` 确认。**备份流量不经过 sigxoroperations 服务器**，适合低带宽服务器。
- 平台使用**本地后端**：`presign` 返回 `501`，脚本自动回退到 multipart 上传。

脚本只依赖 `bash`、`curl` 和 `sha256sum`（macOS 用 `shasum`）。直传模式下 SHA-256
由脚本计算后上报，平台通过 HEAD 校验对象大小。

## 脚本

| 脚本 | 用途 | 必填环境变量 |
|---|---|---|
| `backup-mysql.sh` | `mysqldump` + gzip | `MYSQL_DATABASE` |
| `backup-postgres.sh` | `pg_dump -Fc` | `PGDATABASE` |
| `backup-dir.sh` | 目录 tar.gz | `BACKUP_PATH` |
| `backup-sqlite.sh` | `sqlite3 .backup` + gzip | `SQLITE_DB` |
| `heartbeat.sh` | 循环上报心跳 | 无（可选 `HEALTH_URL`） |

## cron 示例

```cron
# 每天 03:15 备份订单库
15 3 * * * cd /opt/sigxoroperations-scripts && MYSQL_DATABASE=order MYSQL_USER=backup ./backup-mysql.sh >> /var/log/sigxoroperations-order.log 2>&1

# 每小时归档上传目录
30 * * * * cd /opt/sigxoroperations-scripts && BACKUP_PATH=/var/www/app/storage ./backup-dir.sh >> /var/log/sigxoroperations-uploads.log 2>&1
```

## systemd 常驻心跳

```ini
[Unit]
Description=sigxoroperations heartbeat
After=network-online.target

[Service]
Environment=SIGXOROPERATIONS_URL=https://bak.example.com
Environment=SIGXOROPERATIONS_API_KEY=sxo_...
Environment=HEALTH_URL=http://127.0.0.1:8080/health
ExecStart=/opt/sigxoroperations-scripts/heartbeat.sh
Restart=always

[Install]
WantedBy=multi-user.target
```

## 恢复

下载是两条命令：

```bash
curl -fL -H "X-API-Key: $SIGXOROPERATIONS_API_KEY" \
  -o order.sql.gz \
  "$SIGXOROPERATIONS_URL/api/v1/backups/42/download"

# MySQL
gunzip -c order.sql.gz | mysql order

# PostgreSQL
pg_restore -d order order.dump

# 目录
tar -xzf upload.tar.gz -C /var/www/app
```

COS 后端下载会先返回 `302`，`curl` 必须加 `-L`。上传接口返回的 `sha256` 可用于恢复后校验。
