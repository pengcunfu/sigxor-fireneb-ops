# 部署指南

生产推荐拓扑：单台管理服务器运行 `databak`，只监听 `127.0.0.1`，由 Nginx/Caddy 提供 HTTPS；
备份文件写入腾讯云 COS 私有桶；SQLite 放本地磁盘。

## 1. 构建

```bash
make dist
# 产出 dist/databak-linux-amd64、dist/databak-linux-arm64
```

管理后台是 Vue 3 + Vite，构建产物 `web/dist` 被嵌入二进制。`web/dist` 已被 git 忽略，首次交叉编译前需先执行 `make build-web` 生成（需要 Node），之后交叉编译不需要 Node。
修改 `web/src` 后先执行 `make build-web` 重新生成 `web/dist`。

纯 Go SQLite（glebarez）交叉编译不需要 CGO。

上传到服务器：

```bash
scp dist/databak-linux-amd64 root@bak.example.com:/opt/databak/databak
ssh root@bak.example.com 'useradd -r -s /usr/sbin/nologin databak 2>/dev/null || true'
ssh root@bak.example.com 'mkdir -p /opt/databak/data && chown -R databak:databak /opt/databak'
```

## 2. 配置

```bash
cp config.yaml.example config.yaml
```

生产关键项：

```yaml
listen: "127.0.0.1:8095"
data_dir: "/opt/databak/data"
jwt_secret: ""          # 留空则首次启动生成并保存到 SQLite，重启不会失效
bootstrap:
  admin_username: admin@fireneb.com
  admin_password: "改成一个强密码"
```

对象存储、上传上限、保留策略、webhook 等都在管理后台配置，**不需要环境变量**。
`max_upload_bytes` 和 `probe` / `retention` 等配置只在首次建库时作为默认值，之后以后台设置为准。
COS 的 SecretId / SecretKey 也保存在 SQLite，请限制 `/opt/databak/data` 的访问权限并定期备份数据库。

## 3. 腾讯云 COS

### 3.1 创建存储桶

1. 控制台 → 对象存储 → 创建存储桶。
2. 地域与服务器尽量同地域（例如 `ap-guangzhou`）。
3. 访问权限选 **私有读写**。
4. 建议开启版本控制或生命周期，作为误删的第二道保险。
5. 如需服务端加密，在后台「设置 → 备份存储」选择 AES256；存储类型也可在界面选低频/归档。
6. 若要在后台页面用浏览器上传（而不是服务器脚本），还需配置 CORS，见 3.4。

### 3.2 最小权限子账号

创建 CAM 子用户（仅编程访问），绑定自定义策略。把 `1250000000` 换成你的 APPID，
`databak-1250000000` 换成桶名：

```json
{
  "version": "2.0",
  "statement": [
    {
      "effect": "allow",
      "action": [
        "name/cos:PutObject",
        "name/cos:GetObject",
        "name/cos:DeleteObject",
        "name/cos:InitiateMultipartUpload",
        "name/cos:UploadPart",
        "name/cos:CompleteMultipartUpload",
        "name/cos:AbortMultipartUpload",
        "name/cos:ListMultipartUploads"
      ],
      "resource": [
        "qcs::cos:ap-guangzhou:uid/1250000000:databak-1250000000/databak/*"
      ]
    }
  ]
}
```

平台不需要 `ListBucket`：对象键由服务端生成，列表来自 SQLite。上传与下载都使用预签名 URL，
签名由服务端完成，因此**不要**把桶设为公有读。直传时 PUT 请求以子账号身份授权，
所以 `PutObject` 仍然必须保留；`GetObject` 同时覆盖 HEAD 校验。

### 3.3 在后台配置

1. 启动 databak，用管理员登录。
2. 进入「设置 → 备份存储」。
3. 后端选「腾讯云 COS」，填写：
   - SecretId / SecretKey（子账号）
   - 存储桶（带 APPID 后缀）
   - 地域
   - 对象前缀（默认 `databak/`）
   - 可选：服务端加密 AES256、存储类型、下载预签名有效期（上传直传地址固定 24 小时）
4. 点击「保存存储配置」，再点「测试存储读写」。
5. 成功后在服务器上用 `examples/_common.sh` 上传一个小文件（后台页面直传还需配置 CORS），
   确认 COS 控制台出现 `databak/<appID>/<年>/<月>/<随机>.bin`；点击下载应 302 到预签名地址并成功保存。

启动日志只会在配置就绪后显示：

```
blob storage ready backend=cos location=https://databak-1250000000.cos.ap-guangzhou.myqcloud.com prefix=databak/ direct_upload=true
```

如果密钥暂时填错，服务不会启动失败，仍可登录后台修正；此时上传接口会返回错误。

常见问题：

| 现象 | 原因 |
|---|---|
| `403 SignatureDoesNotMatch` | SecretID/SecretKey 错误，或桶名未带 APPID 后缀 |
| `403 AccessDenied` | CAM 策略 resource 的桶名/前缀不匹配 |
| `NoSuchBucket` | region 或 bucket 名错误 |
| 上传中断 | 反向代理 body 限制/超时（仅本地后端）；COS 直传应检查网络与 24 小时有效期 |
| 下载 302 后失败 | 预签名过期（默认 300 秒）或客户端未跟随重定向 |
| 浏览器直传报 CORS | 存储桶未允许本站点来源、PUT 或 Content-Type；见 3.4 |
| 直传完成返回 400 大小不一致 | 上传被截断，或 presign 里的 `size` 与文件实际字节数不同 |

### 3.4 存储桶 CORS（仅浏览器直传需要）

服务器脚本直接 PUT 到 COS 不受 CORS 限制；只有后台页面里的浏览器上传需要。
在 COS 控制台「存储桶 → 安全与访问管理 → 跨域访问 CORS」添加规则：

- 来源 Origin：填平台自身地址，例如 `https://bak.example.com`（不要用 `*`）
- 允许方法：`PUT`、`GET`、`HEAD`
- 允许头部：`Content-Type`
- 若启用 AES256 或存储类型，再加：`x-cos-server-side-encryption`、`x-cos-storage-class`
- 暴露头部：`ETag`
- 最大缓存时间：`600`

如果桶只允许服务器所在网络访问，浏览器直传不可用，请改用服务器上的备份脚本。

## 4. systemd

```ini
# /etc/systemd/system/databak.service
[Unit]
Description=databak backup and health platform
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=databak
Group=databak
WorkingDirectory=/opt/databak
ExecStart=/opt/databak/databak -config /opt/databak/config.yaml
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ReadWritePaths=/opt/databak/data

[Install]
WantedBy=multi-user.target
```

```bash
systemctl daemon-reload
systemctl enable --now databak
journalctl -u databak -f
```

## 5. Nginx

```nginx
# WebSocket：agent 上报长连接与浏览器 SSH 终端
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl http2;
    server_name bak.example.com;

    ssl_certificate     /etc/letsencrypt/live/bak.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/bak.example.com/privkey.pem;

    # 备份文件可能很大
    client_max_body_size 0;
    proxy_request_buffering off;   # 上传直接流向后端
    proxy_read_timeout 3600;
    proxy_send_timeout 3600;

    location / {
        proxy_pass http://127.0.0.1:8095;
        proxy_http_version 1.1;
        # agent 走 /api/v1/agent/ws，浏览器 SSH 终端走 /api/hosts/{id}/terminal
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

agent 使用 WebSocket 上报数据，反向代理必须转发 `Upgrade` 与 `Connection` 头，并保持足够长的
读超时；浏览器 SSH 终端也依赖同样配置。使用 Caddy 时 WebSocket 默认透传，只需放宽超时。

使用 COS 直传时，备份文件只经过 presign / complete 两个小请求，不受上述请求体限制影响；
本地后端仍走 multipart，需要直连或放宽代理限制。

## 6. 平台自身数据

SQLite 只存元数据，但仍然重要：

```bash
# 热备份（WAL 模式下安全）
sqlite3 /opt/databak/data/databak.db ".backup '/backup/databak-$(date +%F).db'"
```

- 备份文件本身在 COS，不在服务器磁盘上；无需打包 `data/blobs`（local 后端除外）。
- 建议对 COS 桶开启版本控制，并配置生命周期（例如 180 天后转归档）。
- 如果 `data/` 有本地临时上传残留，服务启动时会清理超过 24 小时的 `.part` 文件。
- 未确认的直传会话（预签名超过 26 小时）由后台任务自动删除，并尽力删除 COS 中对应对象；无需手工维护。

## 7. 升级

```bash
systemctl stop databak
cp /opt/databak/databak /opt/databak/databak.bak
scp dist/databak-linux-amd64 root@bak.example.com:/opt/databak/databak
systemctl start databak
curl -fsS https://bak.example.com/api/health
```

SQLite 迁移由 GORM `AutoMigrate` 启动时自动执行；升级前仍建议保留一份 `.backup`。

## 8. 安全检查清单

- [ ] `listen` 绑定 `127.0.0.1`，只通过 HTTPS 反向代理暴露。
- [ ] `jwt_secret` 使用 32 字节以上随机值，不提交到仓库。
- [ ] 管理员密码已从默认的 `password` 改为强随机；忘记密码用 `databak -config config.yaml -reset-admin`。
- [ ] COS 桶为私有读写；子账号只授予必要权限。
- [ ] 存储配置仅通过后台写入；数据库文件权限限制为 databak 用户可读。
- [ ] 每个应用独立 API Key；人员/服务器变更时吊销旧 Key。
- [ ] 反向代理限制来源 IP（如可行），至少开启访问日志。
- [ ] 备份内容如需加密，在「设置 → 备份存储」启用 AES256，或在脚本中加密后再上传。
- [ ] 定期验证恢复流程：下载最近备份并校验 SHA-256。
