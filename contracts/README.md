# 公共契约

`proto/spire_race.proto` 是实时比赛消息的规范定义，`openapi.yaml` 描述命令 API。当前 Mod 为减少游戏运行时依赖，使用与这些消息同字段的 JSON；后端 WebSocket 同时以信封中的 `type` 和 `payload` 保持向前兼容。后续可由 Protobuf 生成器替换 JSON 编码而不改变领域接口。
