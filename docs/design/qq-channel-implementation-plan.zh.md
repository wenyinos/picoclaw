# QQ 渠道（群聊 + 单聊）完整实施计划

> 基线：`main` @ `49b3b182`，PicoClaw 0.7.26。
> 范围：**只接入 QQ 群聊与 C2C 单聊能力；不接入 QQ 频道（Guild）相关功能。**
> 事实源：QQ 机器人官方 API v2 文档（`bot.q.qq.com/wiki/develop/api-v2/`，页面版本 2026-07/11）、当前代码 `pkg/channels/qq/`、botgo `v0.2.1`。

## 1. 目标与非目标

### 目标

1. 在现有 WebSocket + botgo 实现上，补齐官方群聊/单聊的可用能力。
2. 所有新能力默认关闭或保持现行为，升级不影响存量用户。
3. 每项能力都有单元测试与文档，构建通过。

### 非目标

- QQ 频道/Guild：频道消息、子频道管理、身份组、公告、置顶、论坛、日程、语音频道、小程序、API 权限申请。
- 群管理写操作：官方「群管理」页当前为空，没有可接入的踢人/禁言/审批接口。
- 群/C2C 表情回应、历史消息拉取：官方这些接口只面向频道。
- 外部模型侧功能（联网搜索、模型切换等）由 QQ 客户端互动事件携带，PicoClaw 只记录/转发，不实现 QQ 侧配置。

## 2. 现状事实

### 2.1 当前实现

文件：`pkg/channels/qq/qq.go`（1082 行）、`audio_duration.go`、`botgo_logger.go`、`init.go`、`qq_test.go`。

已实现：

- Access Token：AppID/AppSecret，自动刷新。
- WebSocket：`botgo.NewSessionManager()`。
- 事件：`C2C_MESSAGE_CREATE`、`GROUP_AT_MESSAGE_CREATE`。
- 发送：文本、Markdown（`content`）、富媒体（图片/视频/语音/文件）、输入状态。
- 入站附件下载与存储、群触发过滤、`allow_from`、被动回复 `msg_id`/`msg_seq`、URL 脱敏、去重。
- 配置：`app_id`、`app_secret`、`max_message_length`、`max_base64_file_size_mib`、`send_markdown`。

### 2.2 botgo v0.2.1 能直接复用的接口

| 能力 | botgo 接口 |
| --- | --- |
| 撤回群消息 | `RetractGroupMessage(ctx, groupID, msgID)` |
| 撤回单聊消息 | `RetractC2CMessage(ctx, userID, msgID)` |
| 发送按钮/键盘 | `dto.MessageToCreate.Keyboard`（`keyboard.MessageKeyboard`） |
| 互动回应 | `PutInteraction(ctx, interactionID, body)` |
| 引用消息 | `MessageReference` |
| Markdown 模板 | `Markdown.CustomTemplateID` + `Params` |
| 流式消息 | `dto.Stream` |
| 好友事件 | `C2CFriendEventHandler` |
| 群 @ / 单聊消息 | 现有 |

### 2.3 botgo 缺口

- 没有 `GROUP_MESSAGE_CREATE`（群全量消息）事件常量与 handler；需要自定义 DTO + 透传 handler。
- 没有群成员/入群申请/机器人入退群事件的 handler；需要透传。
- 群管理写接口、群/C2C 表情回应、群/C2C 历史消息：官方不面向群/C2C，跳过。

## 3. 目标能力清单

| 编号 | 能力 | 官方依据 | 实现方式 | 默认 |
| --- | --- | --- | --- | --- |
| F01 | 群全量消息 | `GROUP_MESSAGE_CREATE`，Intent `1<<25` | 透传事件 + 自定义 DTO，复用群处理 | 关闭 |
| F02 | 撤回群/单聊消息 | `DELETE /v2/groups/{id}/messages/{msg_id}`、C2C 对应接口 | botgo 直接调用 | 可用 |
| F03 | 按钮/键盘发送 | `keyboard` 字段（模板或自定义 rows） | 扩展发送结构 | 可用 |
| F04 | 按钮回调 | `INTERACTION_CREATE` type=11 | 事件 + `PutInteraction` 回应 | 可用 |
| F05 | 快捷菜单回调 | `INTERACTION_CREATE` type=12 | 同 F04 | 可用 |
| F06 | 消息反馈事件 | `INTERACTION_CREATE` type=13 | 记录/转发，不回应 | 可用 |
| F07 | Markdown 模板 | `custom_template_id` + `params` | 扩展发送结构 | 可用 |
| F08 | 引用消息 | `message_reference` | 扩展发送结构 | 可用 |
| F09 | 流式消息 | `stream` 字段 | 独立 M5，不纳入本次实施范围 | 暂不实施 |
| F10 | 机器人入群/退群事件 | `GROUP_ADD_ROBOT` / `GROUP_DEL_ROBOT` | 透传事件 → 通知 | 关闭 |
| F11 | 群成员加入/退出事件 | `GROUP_MEMBER_ADD` / `GROUP_MEMBER_REMOVE` | 透传事件 → 通知 | 关闭 |
| F12 | 入群申请事件 | `GROUP_JOIN_REQUEST` | 透传事件 → 通知；无审批 API | 关闭 |
| F13 | 好友新增/删除事件 | `FRIEND_ADD` / `FRIEND_DEL` | botgo `C2CFriendEventHandler` | 关闭 |
| F14 | 单聊消息接收/拒绝回执 | `C2C_MSG_RECEIVE` / `C2C_MSG_REJECT` | 透传事件 → 日志/通知 | 关闭 |
| F15 | Webhook 事件接入 | `event-emit/webhook` | 独立 HTTP 接收器，与 WebSocket 二选一 | 关闭 |

## 4. 配置设计

全部放在 `channel_list.qq.settings` 下，不新增顶层字段。

```json
{
  "channel_list": {
    "qq": {
      "enabled": true,
      "type": "qq",
      "settings": {
        "app_id": "...",
        "app_secret": "...",
        "receive_all_group_messages": false,
        "notify_group_events": false,
        "transport": "websocket",
        "webhook_path": "/webhook/qq"
      }
    }
  }
}
```

| 字段 | 类型 | 默认 | 说明 |
| --- | --- | --- | --- |
| `receive_all_group_messages` | bool | `false` | 开启后处理 `GROUP_MESSAGE_CREATE`；机器人必须在 QQ 管理端开启“接收所有消息”。 |
| `notify_group_events` | bool | `false` | 群成员/入群/好友事件转为系统通知，不触发普通对话。 |
| `transport` | string | `"websocket"` | `websocket` 或 `webhook`。 |
| `webhook_path` | string | `/webhook/qq` | Webhook 模式的回调路径，挂在共享 gateway HTTP 服务上。 |

配置兼容：新增字段全部可选；旧配置不改动行为。补充“上一版本配置仍可加载”的回归测试。

## 5. 分阶段实施

### 阶段 M0：基线（0.5 天）

1. 记录当前 HEAD、配置结构与现有测试通过情况。
2. 新增本设计文档。
3. 跑基线：

   ```bash
   go test -tags 'goolm stdjson' ./pkg/channels/qq -count=1
   go build -tags 'goolm stdjson' ./...
   ```

验收：基线全绿。

### 阶段 M1：群全量消息（F01，1 天）

代码：

- 新增 `pkg/channels/qq/group_events.go`：
  - `groupMessageData` DTO，字段对齐官方文档：`id`、`author`、`content`、`group_openid`、`timestamp`、`attachments`、`mentions`、`message_scene`、`msg_elements`、`ark_data`。
  - 透传 handler：识别 `GROUP_MESSAGE_CREATE`，反序列化后调用统一 `handleGroupMessage`。
- 重构 `qq.go`：把现有 `handleGroupATMessage` 的消息处理逻辑抽成共用函数；AT 事件继续设置 `Mentioned=true`，全量事件按 `ShouldRespondInGroup` 判断。
- 仅在 `receive_all_group_messages=true` 时注册全量 handler。
- 复用去重、附件下载、URL 脱敏、`msg_seq`、`allow_from`。

测试：

- AT 与全量消息共用路径不重复处理同一 `id`。
- `receive_all_group_messages=false` 时不注册全量事件。
- 群触发 `mention_only` / `prefixes` 行为正确。
- 附件、空消息、@全体成员（`<@all>`）解析正确。

文档：说明 QQ 管理端需开启“接收所有消息”。

### 阶段 M2：消息操作与互动（F02–F08，1–2 天）

互动映射采用以下固定规则，不再保留多种解释：

- 按钮 `data` 原样作为一条普通用户消息进入 agent；`button_id` 与 `interaction_id` 写入 metadata。
- 快捷菜单 `feature_id` 作为命令文本进入 agent。
- type=11/12 必须立即调用 `PutInteraction`，同一 `interaction_id` 只回应一次。
- type=13 只写审计日志，不生成回复，不进入长期记忆自动抽取。
- 所有互动事件继续经过 `allow_from` 与群触发过滤；按钮回调不是权限旁路。
- 发送侧通过 QQChannel 的结构化发送方法暴露 `keyboard` / `message_reference` / Markdown 模板，不修改 `bus` 公共消息结构。

代码：

- 新增 `pkg/channels/qq/message_actions.go`：
  - `RecallMessage(ctx, chatID, messageID)`：按 chat kind 调用 botgo 撤回接口。
  - 发送选项：支持 `keyboard`、`message_reference`、Markdown 模板参数。
- 新增 `pkg/channels/qq/interaction.go`：
  - 注册 `InteractionEventHandler`。
  - type=11/12：解析 `button_data` / `button_id` / `feature_id`，转成标准 inbound 事件或命令，并调用 `PutInteraction`。
  - type=13：记录点赞/点踩。
  - 其他 type：记录日志，不回应。
  - 同一 `interaction_id` 只回应一次。
- 互动事件必须遵守现有渠道权限与记忆可见性规则，不绕过 `allow_from`。

测试：

- 撤回按 chat kind 选择正确接口。
- type=11/12 一定回应，type=13 不回应。
- 重复 interaction 不重复回应。
- 按钮数据被正确映射为命令/消息。
- 无权限发送者不能通过按钮绕过控制。

文档：新增按钮/快捷菜单用法与限制（按钮模板需 QQ 管理端申请）。

### 阶段 M3：群与好友事件通知（F10–F14，0.5–1 天）

代码：

- 新增 `pkg/channels/qq/lifecycle_events.go`：
  - 透传 `GROUP_ADD_ROBOT`、`GROUP_DEL_ROBOT`、`GROUP_MEMBER_ADD`、`GROUP_MEMBER_REMOVE`、`GROUP_JOIN_REQUEST`、`C2C_MSG_RECEIVE`、`C2C_MSG_REJECT`。
  - `FRIEND_ADD`/`FRIEND_DEL` 用 botgo handler。
- `notify_group_events=false` 时仅记录 debug 日志；开启后转成系统通知（不进入长期记忆自动抽取）。

测试：事件解析、开关、通知内容不含敏感正文。

文档：列出可收到的事件与用途。

### 阶段 M4：Webhook 接入（F15，可选，1 天）

签名规则固定为：op=13 回调验证按官方示例使用 AppSecret 派生 Ed25519 私钥，对 `event_ts + plain_token` 签名并返回 `plain_token` + `signature`；事件请求必须校验 `X-Bot-Appid` 与配置 AppID 一致，并要求事件请求携带有效的同样的 Ed25519 签名。验签失败一律拒绝，不进入业务。实现前用官方示例报文做单元测试。

代码：

- 新增 `pkg/channels/qq/webhook.go`：
  - `transport=webhook` 时注册 HTTP handler，默认 `/webhook/qq`。
  - 实现 op=13 回调验证：按文档用 AppSecret 生成 Ed25519 签名并返回 `plain_token` + `signature`。
  - 事件请求校验签名后再解析；验签失败直接 401，不进入业务。
  - 复用 M1/M2 的事件 DTO 与处理函数。
- WebSocket 仍是默认；两种模式不并行接收同一事件。

测试：回调验证、错误签名拒绝、重复事件去重、正常事件分发。

文档：公网 HTTPS 要求、平台允许端口 80/443/8080/8443、回调地址配置步骤。

## 6. 文件变更清单

| 文件 | 动作 | 阶段 |
| --- | --- | --- |
| `pkg/channels/qq/qq.go` | 重构共用处理 | M1 |
| `pkg/channels/qq/group_events.go` | 新增 | M1 |
| `pkg/channels/qq/message_actions.go` | 新增 | M2 |
| `pkg/channels/qq/interaction.go` | 新增 | M2 |
| `pkg/channels/qq/lifecycle_events.go` | 新增 | M3 |
| `pkg/channels/qq/webhook.go` | 新增 | M4 |
| `pkg/channels/qq/*_test.go` | 新增/扩展 | 全部 |
| `pkg/config/config.go` | QQSettings 新字段 | M1/M4 |
| `pkg/config/*_test.go` | 兼容回归 | M1/M4 |
| `docs/channels/qq/README.md` / `.zh.md` | 更新 | 全部 |
| `site/docs/channels/qq.md` / 中文 | 更新 | 全部 |
| `CHANGELOG.md` | 版本变更记录 | 发布时 |

不新增第三方依赖；Ed25519 使用标准库 `crypto/ed25519`。

## 7. 风险与降级

| 风险 | 处理 |
| --- | --- |
| QQ 管理端未开启全量消息权限 | 默认关闭；文档明确开启步骤；收不到事件不影响现有 AT/单聊 |
| botgo 缺新事件 | 透传 + 自定义 DTO，不等待 SDK 升级 |
| 按钮模板未申请 | 文档标注；自定义按钮失败时回退纯文本/Markdown |
| Webhook 验签错误 | 失败关闭，不处理事件 |
| 主动消息频率限制 | 优先被动回复；`msg_seq` 去重保持现状 |
| 互动事件绕过权限 | 复用 `allow_from` 与群触发过滤，按钮回调不豁免 |
| 记忆污染 | 生命周期事件只通知，不自动写入长期记忆 |

## 8. 验证矩阵

每个阶段完成后必须执行：

```bash
go test -tags 'goolm stdjson' ./pkg/channels/qq -count=1 -timeout=120s
go test -tags 'goolm stdjson' ./pkg/config -count=1 -timeout=120s
go build -tags 'goolm stdjson' ./...
```

文档变更后：

```bash
cd site && npm run build
```

真实 QQ 环境验证（需主人提供测试机器人与权限）：

- 群 @、群全量消息、单聊。
- 撤回、按钮回调、快捷菜单。
- 机器人入退群、成员增删事件。
- Webhook 回调验证与事件接收（若启用）。

## 9. 发布与回滚

- 每个阶段独立提交，不混入其他渠道改动。
- 新配置默认关闭；发现问题可单独 revert 对应阶段。
- 发布说明按“新增/修复/已知边界”组织，不宣称未实测的 QQ 能力。
- 不修改数据库 Schema、不修改鉴权核心逻辑、不修改支付/财务代码。

## 10. 里程碑

| 里程碑 | 内容 | 预估 |
| --- | --- | --- |
| M0 | 基线与设计 | 0.5 天 |
| M1 | 群全量消息 | 1 天 |
| M2 | 撤回、按钮、快捷菜单、Markdown 模板、引用 | 1–2 天 |
| M3 | 群/好友事件通知 | 0.5–1 天 |
| M4 | Webhook（可选） | 1 天 |

建议先做 M1 + M2，这是群聊/单聊最实用的完整闭环；M3 随后；M4 仅在主人需要公网回调时执行。


## 11. 评审决议（已按推荐方案写入）

以下原先开放的问题已确定，不再作为实施时的自由选择：

1. **频道能力**：全部排除，包括频道消息、身份组、公告、论坛、日程、语音频道与小程序。
2. **流式消息**：F09 移出本次范围，单独作为 M5 后续评估。
3. **群全量消息**：新增 `receive_all_group_messages=false`；开启后仍复用 AT 处理路径与消息 ID 去重，避免重复处理。
4. **互动语义**：按钮 `data` 与快捷菜单 `feature_id` 直接进入 agent；不引入新的命令命名空间，不豁免权限。
5. **事件通知**：默认只写日志；`notify_group_events=true` 时以系统通知形式发送到来会话，但不触发长期记忆抽取。
6. **发送扩展**：通过 QQChannel 的结构化发送方法提供，不修改 `bus` 公共结构，避免影响其他渠道。
7. **Webhook**：仅作为可选 M4；验签失败关闭，WebSocket 与 Webhook 不并行接收。
8. **群管理写操作**：不实施，因为官方群管理页当前没有可接入接口。
9. **群/C2C 表情与历史消息**：不实施，官方接口仅面向频道。
10. **文档**：每阶段同步 `docs/channels/qq/README*` 与 `site/docs/channels/qq*`；发布说明只写已验证能力。

## 12. 实施状态（2026-12-02）

- M1 群全量消息：已实现 `group_events.go`，使用 `GROUP_MESSAGE_CREATE` + 自定义 `group_openid` DTO，并覆盖 botgo 的 AT 解析器。
- M2 消息操作与互动：已实现 `RecallMessage`、`SendStructured`（键盘/引用/Markdown 模板/Ark/Embed）与 `INTERACTION_CREATE` 处理。
- M3 生命周期事件：已实现群入退、成员增删、入群申请、好友事件、C2C 接收/拒绝通知。
- M4 Webhook：已实现共享 gateway 路径、`op=13` 验证、`X-Bot-Appid` 与 Ed25519 签名校验、事件分发。
- 配置：`receive_all_group_messages`、`notify_group_events`、`transport`、`webhook_path` 已加入 `QQSettings`、默认配置与 `config.example.json`。
- 文档：仓库 `docs/channels/qq/README*` 与站点 `channels/qq.md`（en/zh）已更新。
- 验证：`go build -tags 'goolm stdjson' ./...`、`go test ./pkg/channels/qq ./pkg/channels ./pkg/config ./pkg/gateway`、race 测试、`make lint-docs`、`site npm run build` 均通过。
