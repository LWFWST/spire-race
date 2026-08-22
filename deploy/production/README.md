# 生产部署

当前官方服务部署在 `82.156.34.63` 的 `/opt/spirerace`，外部地址为 `https://spirerace.site`。

服务由 Docker Compose 管理：Caddy、后端、PostgreSQL、Redis 和 MinIO。只有 SSH、HTTP 和 HTTPS 端口对外开放；数据库、Redis 与对象存储只连接内部 Docker 网络。

Caddy 显式加载 `/opt/spirerace/certs/spirerace.site_bundle.pem` 和 `/opt/spirerace/certs/spirerace.site.key`。证书文件不进入 Git；部署或续期时必须上传完整证书链和对应私钥，并保持证书目录及私钥仅管理员可写。

Steam OpenID 回验通过境外签名中继 `https://107-170-44-203.sslip.io` 完成。中继仅允许本服务器 IP 访问，并与主后端共享独立的 HMAC 密钥。

```bash
cd /opt/spirerace
sudo docker compose ps
sudo docker compose logs -f --tail=200 backend caddy
sudo docker compose up -d
sudo docker compose restart backend
sudo docker compose exec caddy caddy validate --config /etc/caddy/Caddyfile
```

生产密钥保存在 `/opt/spirerace/.env`，权限为 `0600 root:root`。不要将该文件下载到仓库或提交到版本控制。

PostgreSQL、Redis、MinIO 和 Caddy 数据分别保存在 Docker 命名卷中。升级服务时不得使用 `docker compose down -v`，否则会删除持久化数据。
