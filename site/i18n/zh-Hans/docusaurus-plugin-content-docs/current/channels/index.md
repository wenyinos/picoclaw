---
id: index
title: 聊天通道
sidebar_label: 概览
---

# 聊天通道

通过 **gateway** 模式把 PicoClaw 连接到即时通讯平台：

```bash
picoclaw gateway
```

## 配置结构

通道位于顶层 `channel_list` 下（配置 schema 版本 3）。每个条目都有 `type`，渠道专属字段放在 `settings` 中：

```json
{
  "channel_list": {
    "telegram": {
      "enabled": true,
      "type": "telegram",
      "allow_from": ["123456789"],
      "settings": {
        "token": "YOUR_TOKEN"
      }
    }
  }
}
```

<a id="通用通道字段"></a>

### 通用通道字段

公共字段保留在通道条目这一层：

| 字段 | 说明 |
| --- | --- |
| `enabled` | gateway 启动时是否启用该通道 |
| `type` | 下表中的通道类型 |
| `allow_from` | 发送者白名单；留空时私聊由 `dm_policy` 决定（默认 `pairing`），`["*"]` 显式允许所有人 |
| `dm_policy` | 按渠道私聊接入策略：`pairing`（默认）、`allowlist` 或 `open`；豁免 `pico`、`pico_client`、`maixcam`、`mqtt`、`slack_webhook`、`teams_webhook` |
| `reasoning_channel_id` | 把思考过程输出到单独会话 |
| `group_trigger` | 群聊行为：`mention_only`、`prefixes` |
| `typing` | 正在输入状态配置 |
| `placeholder` | 占位消息配置 |
| `message_mode` | `steer`（下一步注入）或 `queue`（等当前任务结束） |
| `context_enhancement` | 可选的群聊/私聊来源字段与增强提示词 |
| `settings` | token、endpoint 等渠道专属字段 |

旧版顶层 `channels` 与平铺通道结构会在加载版本 2 配置时迁移为 `channel_list` + `settings`。新配置应直接使用当前结构。

## 1.3.5 新增

- **Pico Web 升级**：原生审批卡片、非图片文件上传，以及会话搜索、重命名、导出与分叉。
- **4 渠道 `MediaResultSender`**：在 4 个 IM 渠道统一投递媒体结果。
- **Outbox 退避与 `/outbox`**：可重试出站失败采用指数退避，新增 `/outbox` 命令查看队列。
- **`IdentityLinks` 与 `/whoami`**：跨渠道身份关联与 `/whoami` 查看。

## 1.3.1 新增

- **引用消息上下文**：QQ 原生（群聊/C2C）、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书把一层引用快照附加到当前 turn；引用文字/作者进入 `<im_reply_to>` Prompt 块，引用图片下载并沿用现有图片限制，引用文件/语音/视频只保留类型和名称摘要。
- **命令安全**：引用内容不进入 `msg.Content`，不参与命令、审批、问题回答或批量输入判定。Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 暂不支持，见 `docs/design/im-reply-reference-followup.zh.md`。

## 1.3.0 新增

- **按渠道 DM 配对码**：19 个 IM 渠道默认 `dm_policy: "pairing"`（豁免 `pico`、`pico_client`、`maixcam`、`mqtt`、`slack_webhook`、`teams_webhook`）。陌生私聊在下载附件和写会话前前置拦截并返回 5 语言引导文案；仅在 Dashboard 渠道页批准/拒绝/撤销（`PICOCLAW_HOME/state/pairing.json`，`0600`）。
- **命令作用域保护**：14 个高危/跨会话命令在群聊/公开会话 fail-closed 拦截（保留 `/status`、`/reasoning`）；Telegram 分作用域注册命令，飞书/QQ/钉钉/企微群聊菜单自动隐藏。
- **审批摘要与原生按钮**：工具审批附带白名单脱敏参数摘要并使用 per-chat FIFO 队列；除 Discord 外新增 Telegram、飞书、QQ 原生批准/拒绝按钮（Pico Web 按钮拆至 Wave 3.4）。
- **群历史与企微隔离**：6 渠道 + `whatsapp_native` 在群触发早退前旁路归档群历史（支持钉钉与多 Bot，撤掉 `weixin` 误声明），并修复 `wecom`/`wecom_app` 实例隔离与群触发过滤。

## 1.1.0 新增

- **五语言机器人文案**：`agents.defaults.bot_language`（默认 `zh`，可选 `en`、`pt-BR`、`bn-IN`、`cs`）本地化固定命令、菜单、help、usage 与错误。
- **Telegram 分域白名单**：`settings.dm_allow_from`、`group_allow_from`、`command_allow_from`；留空回退 `allow_from`。
- **飞书**：`auto_topic_on_mention`、`native_command_panel`、`assistant_center_card`，语音输入自动语音回复。
- **钉钉**：`reply_format=card|text` 与 `card_menu`。
- **WhatsApp native**：LID 自聊禁用编辑，改为发送新的完整回答。
- **连接测试**：`POST /api/channels/{name}/test` 探测凭证与连通性，不创建会话、不调用模型。

## 支持的通道类型

| 类型 | 通道 | 说明 |
| --- | --- | --- |
| `telegram` | Telegram | 推荐。长轮询、可选 MarkdownV2、语音转写。 |
| `discord` | Discord | Bot token、消息 intent、群聊触发。 |
| `slack` | Slack | Socket Mode，无需公网 IP。 |
| `qq` | QQ | 官方 QQ Bot API（`app_id` + `app_secret`）。 |
| `dingtalk` | 钉钉 | Stream 模式，无需公网 IP。 |
| `wecom` | 企业微信 | 基于 WebSocket 的 AI Bot，支持流式与媒体。 |
| `wecom_app` | 企业微信应用 | 仅加密 HTTP 回调的自建应用（AES、签名与 CorpID/AgentID 校验）。 |
| `weixin` | 微信 | 通过腾讯 iLink API 扫码登录。 |
| `feishu` | 飞书 / Lark | 企业协作；国际版需设置 `is_lark`。 |
| `matrix` | Matrix | CS API 长轮询、线程、媒体、可选 E2EE。 |
| `email` | 邮件 | IMAP 轮询 + SMTP 回复；需要可信 `authserv_id` 与对齐的 DMARC/DKIM/SPF。 |
| `imessage` | iMessage | macOS 使用 Messages.app，其他平台可用外部桥。 |
| `line` | LINE | 通过共享 gateway HTTP 服务的 HTTPS webhook；出站仅文本（明确拒绝媒体/语音）。 |
| `onebot` | OneBot | 兼容 NapCat / Go-CQHTTP 的 WebSocket。 |
| `whatsapp` | WhatsApp bridge | 连接 WhatsApp bridge URL。 |
| `whatsapp_native` | WhatsApp 原生 | 原生模式，需要使用 `whatsapp_native` 构建标签。 |
| `maixcam` | MaixCam | 带 HMAC 设备认证与定向回复的 Sipeed AI 摄像头集成。 |
| `vk` | VK | 通过 Long Poll API 的社区机器人。 |
| `irc` | IRC | 服务器、TLS、SASL/NickServ 与频道列表。 |
| `mqtt` | MQTT | 通过 broker 发布/订阅；TLS 始终校验证书链与主机名。 |
| `deltachat` | Delta Chat | 基于邮件、端到端加密，通过 JSON-RPC 通信。 |
| `teams_webhook` | Microsoft Teams | 只输出 webhook 目标。 |
| `slack_webhook` | Slack webhook | 只输出 Slack Incoming Webhook。 |
| `pico` | Pico | 原生 PicoClaw WebSocket 服务端通道。 |
| `pico_client` | Pico client | 把 PicoClaw 连接到远程 Pico 端点。 |

Webhook 类通道共享 gateway HTTP 服务（`gateway.host`、`gateway.port`，默认端口 `18790`）。Socket、Stream 与轮询通道不依赖该共享服务：Telegram、Discord、Slack Socket Mode、飞书、钉钉、企业微信、IRC、MQTT 与 Delta Chat 各自维护连接。

## 访问控制与隐私

受控 IM 渠道的 `dm_policy` 默认为 `"pairing"`：已在 `allow_from` 白名单内的发送者直接放行；陌生私聊会收到配对码提示，需在 Dashboard 渠道页批准后才进入 Agent。设为 `"allowlist"` 则直接拒绝未授权私聊而不发配对码，设为 `"open"` 才允许所有私聊。`allow_from` 中的 `["*"]` 是显式允许全部，并在启动时记录警告。

通道可见性与访问控制是两件事：

- 默认所有通道都能读取 `audience=private` 的记忆；用 `memory.private_channel_exclusions` 排除指定通道。
- 群聊与公开会话在 prompt 和 `memory` 工具中都看不到私密记忆，也不会进入自动抽取。
- 群聊与公开会话只接受 `realm=real`。显式请求 `fictional` 或 `work` 会返回 `ErrRealmNotAllowed`。
- 已废弃的 `memory.private_channels` 仅为配置兼容而保留，值会被忽略。请使用 `memory.private_channel_exclusions`。

## 日志

`gateway.log_level` 控制 gateway 日志级别。默认 `warn`，支持 `debug`、`info`、`warn`、`error`、`fatal`。

## 多个机器人实例

在 `channel_list` 下用不同的 key、相同的 `type` 可以创建多个实例。每个实例拥有独立凭据、访问规则、会话与运行状态。控制台渠道页提供「新增机器人」，非内置实例提供「删除实例」。
