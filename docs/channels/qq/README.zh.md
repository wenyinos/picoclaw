> 返回 [README](../../project/README.zh.md)

# QQ

PicoClaw 通过 [QQ 开放平台](https://q.qq.com/) Bot API v2 接入 QQ 群聊与 C2C 单聊。QQ 频道（Guild）不在本接入范围内。

## 配置

```json
{
  "channel_list": {
    "qq": {
      "enabled": true,
      "type": "qq",
      "allow_from": [],
      "group_trigger": {
        "mention_only": true
      },
      "settings": {
        "app_id": "YOUR_APP_ID",
        "app_secret": "YOUR_APP_SECRET",
        "send_markdown": false,
        "receive_all_group_messages": false,
        "notify_group_events": false,
        "allowed_groups": [],
        "transport": "websocket",
        "webhook_path": "/webhook/qq"
      }
    }
  }
}
```

| 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `app_id` | string | — | QQ 机器人 AppID |
| `app_secret` | string | — | QQ 机器人 AppSecret |
| `send_markdown` | bool | `false` | 使用 Markdown 消息而不是纯文本 |
| `menu_keyboard` | bool | `false` | 用原生 QQ 键盘响应 `/menu`，按钮点击会执行对应命令。 |
| `receive_all_group_messages` | bool | `false` | 接收 `GROUP_MESSAGE_CREATE`（群内所有消息）；需先在 QQ 平台开启“接收所有消息” |
| `notify_group_events` | bool | `false` | 把群/好友生命周期事件通知到会话；不会触发记忆抽取 |
| `allowed_groups` | array | `[]` | 可选的 QQ 群 OpenID 白名单；留空允许所有群。其他群的消息与定时任务会被忽略 |
| `transport` | string | `websocket` | `websocket` 或 `webhook` |
| `webhook_path` | string | `/webhook/qq` | Webhook 模式在共享 gateway 上的路径 |
| `max_message_length` | int | `2000` | 超过该长度的出站消息会拆分 |
| `max_base64_file_size_mib` | int | `0` | 以 base64 发送本地媒体的最大大小；`0` 使用平台限制 |

公共字段（`enabled`、`type`、`allow_from`、`group_trigger`、`reasoning_channel_id`）位于通道条目层，不放在 `settings` 内。

Launcher 的 QQ 设置页提供这些字段，无需手工编辑 JSON。

## 接入步骤

### 快速创建

1. 打开 [QQ 机器人快速创建](https://q.qq.com/qqbot/openclaw/index.html)，扫码登录。
2. 复制 **App ID** 与 **App Secret**。
3. 填入上面的配置。
4. 运行 `picoclaw gateway`。

App Secret 只显示一次。快速入口创建的机器人仅供创建者个人使用，不支持群聊；群聊请在 [QQ 开放平台](https://q.qq.com/) 创建或配置机器人。

### 手动创建

1. 在 [QQ 开放平台](https://q.qq.com/) 注册开发者。
2. 创建机器人并获取 AppID/AppSecret。
3. 开发阶段启用沙箱模式并添加测试用户/群。
4. 启动 gateway 后与机器人对话。

## 能力

| 能力 | 说明 |
| --- | --- |
| C2C 单聊 | 文本、Markdown、媒体、输入状态、被动回复 |
| 群 @ 消息 | `GROUP_AT_MESSAGE_CREATE` |
| 群全量消息 | `GROUP_MESSAGE_CREATE`，默认关闭，需要平台权限 |
| 富媒体 | 图片、视频、语音、文件上传；入站附件下载 |
| 按钮/键盘 | 通过 `QQChannel.SendStructured` 发送；回调进入 `INTERACTION_CREATE` |
| 撤回 | `QQChannel.RecallMessage`，支持群聊与 C2C |
| Markdown 模板 | `dto.Markdown` 的 `custom_template_id` 与 `params` |
| 引用消息 | `dto.MessageReference` |
| 生命周期事件 | 机器人入群/退群、成员增删、入群申请、好友事件、C2C/群消息接收开关 |
| Webhook | 可选 HTTP 回调，支持 Ed25519 验证；WebSocket 仍为默认 |

## 语音回复

QQ 语音默认关闭，需要在后台“语音”页配置服务，再在 QQ 渠道设置中开启
`voice_enabled`。所有渠道默认均为 `false`。

`send_tts` 使用非流式 MP3。QQ 对不超过 60 秒的音频发送原生语音条；超长或无法解析时
上传为文件。开启语音不会把所有助手回复自动转成语音。

1.1.2 起不再把 TTS 转为 SILK，直接上传原始 MP3 作为 QQ `file_type=3` 语音；平台拒绝时按文件发送。旧配置中的 `voice_silk_enabled`/`voice_max_seconds` 会被忽略。

QQ 入站语音只使用平台提供的 `asr_refer_text`。字段缺失或为空时直接回复“没听清，再说一遍”，
不下载 SILK/WAV，也不运行本地 ASR。

`allowed_groups` 是可选的群 OpenID 白名单。留空允许所有群；设置后，其他群的群消息、
互动回调和从这些群创建的定时任务都会被拒绝。`group:<openid>` 这类会话作用域 ID 会在
持久化和发送前归一化为裸 `group_openid`。

## 群触发行为

- @ 消息始终视为 mention。
- 群全量消息遵循 `group_trigger`：
  - `mention_only: true` 时忽略未 @ 机器人的消息。
  - `prefixes` 只响应匹配前缀的消息。
  - 未配置触发条件时，机器人会响应所有消息；开启 `receive_all_group_messages` 时建议配置触发条件。

## 传输层

0.9.20 起连接由 GoQQBot v0.3.0（MIT）负责：access-token 获取/刷新与 WebSocket 重连由 SDK 内置，替换了 botgo v0.2.1 的失效 session 重连与 token 刷新链路。消息构造、语音、ASR、按钮、撤回、webhook 模式与 cron 主动发送行为不变。

部署验证（2026-12-07，只读）：0.9.20 上线后 10 小时窗口内无 `4004 Authentication fail` / `9005 invalid session` / botgo 错误日志（部署前 12-06 全天：4004×19、9005×42），QQ API TCP 连接保持 ESTABLISHED。

## Webhook 模式

设置 `transport: "webhook"`，并在 QQ 平台配置回调地址。共享 gateway HTTP 服务必须运行；QQ 仅允许 80、443、8080、8443 端口。处理器实现 `op=13` 的 Ed25519 回调验证，并在分发事件前校验 `X-Bot-Appid`，并要求有效的 `X-Signature-Ed25519` 签名。WebSocket 与 Webhook 互斥。

## 不支持

QQ 频道（Guild）、频道/身份组/权限管理、群管理写接口、群/C2C 表情回应与历史消息均未接入。

## 引用消息

用户回复一条消息时，PicoClaw 会把一层引用消息作为当前 turn 的不可信参考数据传给模型：引用文字和作者会进入引用块，引用图片会下载到 workspace 媒体缓存并沿用现有图片限制，引用文件/语音/视频只保留类型和文件名。引用文字不会参与命令、审批或问题回答判定。
