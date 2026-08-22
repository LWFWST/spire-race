# Steam OpenID 验证中继

中继只接受来自主后端 `82.156.34.63` 的 HTTPS 请求。每个请求和响应均使用共享密钥进行 HMAC-SHA256 签名，并包含 90 秒时间窗口和一次性随机数；中继只向固定的 Steam OpenID 地址发起请求，不提供通用代理功能。

当前 512 MB 中继服务器使用原生 systemd 和 Caddy 部署，以减少容器运行开销。生产密钥保存在服务器 `/etc/spirerace-auth-relay.env`，不得提交到仓库。维护命令：

```bash
systemctl status spirerace-auth-relay caddy
journalctl -u spirerace-auth-relay -u caddy -f
```
