# 尖塔竞速后端

Go 模块化单体，包含 Steam OpenID/开发登录、组队与补位匹配、私人房、比赛裁决、Elo、排行榜、WebSocket、完整性校验、签名哈希链遥测及管理 CLI。

## 运行

无 `SPIRE_RACE_DATABASE_URL` 时使用进程内存储，适合单机联调：

```powershell
..\.tools\go\bin\go.exe run .\cmd\server
```

生产/持久化联调使用仓库根目录的 `docker compose up --build`。PostgreSQL 初始化脚本位于 `migrations/`。所有生产密钥必须通过密钥服务注入，并关闭 `SPIRE_RACE_DEV_AUTH`。

第三方部署与官方后端使用相同公开协议。反向代理必须同时转发 `/healthz`、`/v1/*` 和 WebSocket `/v1/ws`，并把 `SPIRE_RACE_PUBLIC_URL` 设置为玩家在 Mod 中填写的外部地址。生产环境应使用 HTTPS；每台第三方服务器独立管理账号、好友、赛季、白名单和反作弊密钥。

当后端所在区域无法直连 Steam OpenID 时，可设置 `SPIRE_RACE_STEAM_RELAY_URL` 和 `SPIRE_RACE_STEAM_RELAY_SECRET`。验证中继只转发固定的 Steam 回验请求，双向消息均使用 HMAC-SHA256、时间戳和随机数签名；不得使用未签名代理或跳过 Steam 回验。

PostgreSQL 是权威持久层；配置 Redis 后启用带节点去重的跨实例实时广播，配置 S3/MinIO 后由四个异步工作协程归档 gzip 签名遥测。单实例开发运行不依赖这些外部服务。

## 验证

```powershell
..\.tools\go\bin\go.exe test ./...
..\.tools\go\bin\go.exe vet ./...
```

Linux CI 额外执行 `go test -race ./...`。管理命令示例：

```powershell
go run .\cmd\admin verify-match m_xxx
go run .\cmd\admin invalidate-match m_xxx
go run .\cmd\admin evidence m_xxx
go run .\cmd\admin approve-cosmetic cosmetic_mod_id
go run .\cmd\admin ban-player player_id 24
go run .\cmd\admin unban-player player_id
go run .\cmd\admin list-appeals open
go run .\cmd\admin resolve-appeal appeal_id accepted
```

可重复的 WebSocket 容量测试：

```powershell
go run .\cmd\loadtest -connections 10000 -concurrency 256 -duration 60s
```
