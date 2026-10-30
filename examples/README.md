# 接入示例

这些脚本只依赖 `bash`、`curl` 和目标数据库的官方 CLI。复制到对应服务器后：

```bash
chmod +x *.sh
export DATABAK_URL="https://bak.example.com"
export DATABAK_API_KEY="dbk_..."     # 后台应用详情页创建，只显示一次
```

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
15 3 * * * cd /opt/databak-scripts && MYSQL_DATABASE=order MYSQL_USER=backup ./backup-mysql.sh >> /var/log/databak-order.log 2>&1

# 每小时归档上传目录
30 * * * * cd /opt/databak-scripts && BACKUP_PATH=/var/www/app/storage ./backup-dir.sh >> /var/log/databak-uploads.log 2>&1
```

## systemd 常驻心跳

```ini
[Unit]
Description=databak heartbeat
After=network-online.target

[Service]
Environment=DATABAK_URL=https://bak.example.com
Environment=DATABAK_API_KEY=dbk_...
Environment=HEALTH_URL=http://127.0.0.1:8080/health
ExecStart=/opt/databak-scripts/heartbeat.sh
Restart=always

[Install]
WantedBy=multi-user.target
```

## 恢复

下载是两条命令：

```bash
curl -fL -H "X-API-Key: $DATABAK_API_KEY" \
  -o order.sql.gz \
  "$DATABAK_URL/api/v1/backups/42/download"

# MySQL
gunzip -c order.sql.gz | mysql order

# PostgreSQL
pg_restore -d order order.dump

# 目录
tar -xzf upload.tar.gz -C /var/www/app
```

COS 后端下载会先返回 `302`，`curl` 必须加 `-L`。上传接口返回的 `sha256` 可用于恢复后校验。
