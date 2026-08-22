# 尖塔竞速

《杀戮尖塔 2》双队同种子竞速平台。仓库只包含独立 Mod、后端和公开协议，不包含官方游戏源码、程序、程序集或美术资源。

Steam Workshop：[Spire Race | 尖塔竞速](https://steamcommunity.com/sharedfiles/filedetails/?id=3787848767)（当前为私密测试版）

## 目录

- `competition-mod/`：加载到正版游戏中的 C# Mod，提供游戏内菜单、比赛 HUD、完整性报告和遥测。
- `backend/`：Go 后端，提供 Steam 登录、匹配、房间、比赛裁决、Elo、排行榜和管理接口。
- `contracts/`：Mod 与后端共享的 Protobuf/OpenAPI 契约。

## 本地启动

1. 复制 `backend/.env.example` 为 `.env`，开发环境可保持默认内存存储。
2. 运行 `powershell -ExecutionPolicy Bypass -File scripts/dev.ps1`。
3. 使用 `scripts/start-local-duel.ps1` 或 `scripts/start-local-party.ps1` 时，脚本会让测试实例连接本机后端并启用隔离测试账号。

## 第三方服务器

后端源代码、数据库迁移和公开协议均随仓库提供。服务器管理者可以自行部署 `backend/`，并暴露 HTTPS、WebSocket、`/healthz` 与 `/v1/*` 接口。玩家在 Mod 的“账号 → 服务器”中输入部署地址即可切换；地址可以包含反向代理路径前缀。切换服务器会清除当前登录令牌，因为不同服务器的账号、好友、比赛和 Elo 完全隔离。比赛或匹配期间禁止切换。

Mod 默认连接官方服务 `https://spirerace.site`；也可以在游戏内切换到自行部署的第三方服务器。

需要在一台电脑上模拟两名玩家时，先启动后端并安装 Mod，再运行：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/start-local-duel.ps1
```

脚本会启动 A、B 两个游戏进程。它们分别使用 `spire_race_A.json` 与 `spire_race_B.json`，登录令牌、设备密钥、当前比赛、SL 状态和 UI 位置完全隔离；游戏内标题栏会显示当前实例标识。不要用未带槽位参数的第三个进程参与同一场本地验证。

模拟四名玩家时运行：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/start-local-party.ps1
```

脚本会检查本地后端与已安装 Mod，随后启动 A–D 四个隔离实例，并自动创建、登录“测试玩家一”至“测试玩家四”四个本地平台账号。可用 `-Names 玩家甲,玩家乙,玩家丙,玩家丁` 自定义名称。好友搜索至少输入两个字符；搜索完整测试昵称最稳定。2v2 及以上始终使用官方合作联机：每支队伍由队长创建一个官方 Steam 大厅，队友加入该大厅。同一台电脑上的四个进程仍共用一个 Steam 身份，因此脚本只能验证平台账号与 UI；完整的 2v2–4v4 联机必须使用不同 Steam 账号或不同测试设备。

生产环境使用 PostgreSQL、Redis 和 S3 兼容对象存储；详见 `backend/README.md`。

本机自动化、10,000 WebSocket 容量数据及正版游戏加载结果见 `docs/VALIDATION.md`。
