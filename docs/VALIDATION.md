# 验证记录

验证日期：2026-08-22（Asia/Hong_Kong）

## 构建与自动化

- `go test ./...`：通过，覆盖规则、SL 配额、死亡重开、三小时结算、Elo、赛季软重置、隐藏分、同英雄 1v1、补位、重复对手规避、反作弊哈希链与签名、严格 API、私人房及统一开赛。
- `go vet ./...`：通过。
- Go server/admin/loadtest Windows 二进制：构建通过。
- `dotnet build competition-mod/SpireRaceMod.csproj -c Release`：0 警告、0 错误，引用本机正版 v0.111.0 程序集。

## 容量测试

同机回环、内存权威存储、10,000 个独立开发账号与 WebSocket：

- 连接成功：10,000 / 10,000；失败：0。
- 心跳确认失败：0。
- 登录 API p95：39ms（验收线 150ms）。
- WebSocket 建连 p95：1ms，p99：1ms。
- 实时心跳确认 p95：45ms，p99：46ms（验收线 250ms）。
- 另一次 10,000 连接持续 30 秒测试：0 连接失败、0 心跳失败。

测试工具：`backend/cmd/loadtest`。这项结果验证单节点应用层容量，不替代香港多可用区网络、PostgreSQL/Redis/MinIO 和真实 Steam 的分布式压测。

## 游戏加载

- 正版《杀戮尖塔 2》v0.111.0、commit `41cef1ea`。
- 官方 `sts2.dll` SHA-256：`0861bfa1df347538d932f22d580e75420f08082792eb914e53b4882764acdbe9`。
- 官方 PCK SHA-256：`c60f672ee7804e6aefa1e19a582fa1c80b126a7b0eef4d084d3abf110df2eab7`。
- Mod SHA-256：`79900aac5e3d856f688820f4e31961863b6b297a65a9be8eaf07e1dcca487598`。
- Headless 启动进入完整主菜单，游戏日志确认发现 manifest、加载 DLL、调用 initializer，未出现 C# Mod 异常。Godot 在公共资源预加载后会记录一次原生 `Invalid Task ID`；将 Mod 完全移出游戏扫描目录复测仍稳定复现，因此确认是 v0.111.0 的 headless 路径问题，不由本 Mod 引入。诊断后 Mod 已还原且安装哈希一致。
- 完整单机双端联调：私人 1v1 房创建、模拟对手加入并通过 WebSocket 接收比赛、双方上报就绪、10 秒统一开赛均通过。Mod 使用官方标准模式种子覆盖进入角色选择，最终日志确认以进阶 6、种子 `PNJNZKAV5C7HQ4ES` 开始铁甲战士对局；认证 HUD 正常显示，未再出现 `Seed should not be changed in standard mode`。
- 官方流程联调：匹配成功后由全屏竞技锁定页完全遮蔽官方英雄/进阶选择，显示服务器 10 秒倒计时并自动进入进阶 6、种子 `7NFNSQQN4WQBGVED` 的铁甲战士对局。事件房使用官方“保存并退出”后回到主菜单，通过官方“继续游戏”恢复，HUD 的非战斗 SL 从 3 正确减少到 2；游戏日志无 Mod 异常。
- 遥测、对手与精确计时回归：Mod 在比赛前自动完成设备公钥完整性认证，后台证据接口确认收到连续的 `run_started`、`room_entered` 签名事件，不再出现 `device key has not been certified`。模拟对手上报第 7 层后，HUD 正确显示对手尝试、当前层、最佳层及中文状态；最低 RTT 五样本校时显示 `±3.0 ms / RTT 6.0 ms`，比赛时间与开赛倒计时均显示到毫秒。主菜单入口与战斗 HUD 已加入 420ms 长按拖动、视口边界限制和位置持久化。
- 真实双进程账号隔离回归：`scripts/start-local-duel.ps1` 同时启动 A、B 两个正版游戏进程，分别生成 `spire_race_A.json` 和 `spire_race_B.json`。两端开发登录得到不同玩家 ID、不同设备状态；私人 1v1 房 `RUMNUM` 启动后，两端在同一服务器时刻直接进入进阶 8、种子 `7ME3QBBV38HAZEV6` 的对局，无英雄或进阶选择窗口。比赛 `m_1b09ce28a47e7f075fa22342` 中，A/B 的 `assigned_player_id` 分别与各自登录玩家一致，队伍 ID 不同。后台证据接口收到两名玩家各自连续、签名且哈希链独立的 `run_started` 与 `room_entered`（序号 1、2），两次遥测上传均成功，不再出现 `telemetry does not belong to player`；双方 HUD 均显示对手第 1 层进度和毫秒计时。

## 环境限制

- 本机 Docker CLI 可用，但 Docker Desktop Linux 引擎未运行，因此没有在本机执行容器化 PostgreSQL/Redis/MinIO 烟雾测试；适配器、迁移、Compose 配置和各模块编译均已验证。
- Windows 未安装 C 编译器，无法本机执行 `go test -race`；CI 的 Linux 作业已配置竞态检测。
- 真正的八名 Steam 玩家联机、跨公网断线重连和香港多可用区故障转移需要对应账号与部署环境，不能由单机自动测试替代。
