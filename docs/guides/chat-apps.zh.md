# 💬 聊天应用配置

> 返回 [README](../project/README.zh.md)

## 💬 聊天应用集成 (Chat Apps)

PicoClaw 支持多种聊天平台，使您的 Agent 能够连接到任何地方，包括 Telegram、Discord、WhatsApp、微信、QQ、钉钉、LINE、企业微信、企业微信应用、飞书、Slack、Matrix、邮件、iMessage、IRC、OneBot、MQTT、MaixCam 等。

> **注意**: 依赖 HTTP 回调的渠道共用同一个 Gateway HTTP 服务器（`gateway.host`:`gateway.port`，默认 `127.0.0.1:18790`），无需为每个渠道单独配置端口。飞书、钉钉、企业微信这类 Socket/Stream 模式渠道不依赖共享 webhook 服务器来接收入站消息。

### 核心渠道

| 渠道                 | 设置难度    | 特性说明                                  | 文档链接                                                                                                        |
| -------------------- | ----------- | ----------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| **Telegram**         | ⭐ 简单     | 推荐，支持语音转文字，长轮询无需公网      | [查看文档](../channels/telegram/README.zh.md)                                                                 |
| **Discord**          | ⭐ 简单     | Socket Mode，支持群组/私信，Bot 生态成熟  | [查看文档](../channels/discord/README.zh.md)                                                                  |
| **WhatsApp**         | ⭐ 简单     | 原生 (QR 扫码) 或 Bridge URL              | [查看文档](#whatsapp)                                                                 |
| **微信 (Weixin)**    | ⭐ 简单     | 原生扫码（腾讯 iLink API）                | [查看文档](#weixin)                                                                   |
| **Slack**            | ⭐ 简单     | **Socket Mode** (无需公网 IP)，企业级支持 | [查看文档](../channels/slack/README.zh.md)                                                                    |
| **QQ**               | ⭐⭐ 中等   | 官方机器人 API，适合国内社群              | [查看文档](../channels/qq/README.zh.md)                                                                       |
| **钉钉 (DingTalk)**  | ⭐⭐ 中等   | Stream 模式无需公网，企业办公首选         | [查看文档](../channels/dingtalk/README.zh.md)                                                                 |
| **LINE**             | ⭐⭐⭐ 较难 | 需要 HTTPS Webhook                        | [查看文档](../channels/line/README.zh.md)                                                                     |
| **企业微信 (WeCom)** | ⭐⭐⭐ 较难 | 官方 AI Bot WebSocket 接入，支持流式回复和媒体消息 | [查看文档](../channels/wecom/README.zh.md) |
| **企业微信应用**     | ⭐⭐⭐ 较难 | HTTP 回调 + AES，支持媒体、Markdown | [查看文档](../channels/wecom/README-wecom-app.zh.md) |
| **飞书 (Feishu)**    | ⭐⭐⭐ 较难 | 企业级协作，功能丰富                      | [查看文档](../channels/feishu/README.zh.md)                                                                   |
| **Matrix**           | ⭐⭐ 中等   | CS API 长轮询、线程、媒体、可选 E2EE      | [查看文档](../channels/matrix/README.zh.md)                                                                    |
| **邮件 (Email)**     | ⭐⭐ 中等   | IMAP 轮询 + SMTP 回复，支持附件           | [查看文档](../channels/email/README.zh.md)                                                                     |
| **iMessage**         | ⭐⭐ 中等   | macOS Messages.app 或外部桥命令           | [查看文档](../channels/imessage/README.zh.md)                                                                  |
| **IRC**              | ⭐⭐ 中等   | 服务器 + TLS 配置                         | [查看文档](#irc) |
| **OneBot**           | ⭐⭐ 中等   | 兼容 NapCat/Go-CQHTTP，社区生态丰富       | [查看文档](../channels/onebot/README.zh.md)                                                                   |
| **MQTT**             | ⭐ 简单     | 任意 MQTT 客户端通过 Broker 收发消息      | [查看文档](../channels/mqtt/README.zh.md)                                                                     |
| **MaixCam**          | ⭐ 简单     | 专为 AI 摄像头设计的硬件集成通道          | [查看文档](../channels/maixcam/README.zh.md)                                                                  |
| **Pico**             | ⭐ 简单     | PicoClaw 原生协议通道                     |                                                                                                               |

### 共享 IM 能力

以下能力均为可选，默认保持原有行为：

| 能力 | 配置入口 | 默认 |
| --- | --- | --- |
| 群历史归档 + `group_history` / `group_file` 工具 | `tools.group_history.enabled`、`tools.group_file.enabled`；支持 Telegram、Discord、Slack、飞书、QQ、钉钉、`whatsapp_native`（含多 Bot 实例，群触发早退前旁路归档） | 关闭 |
| 群历史批量注入上下文 | `tools.group_history.inject_into_context`（受 `inject_recent_messages` / `inject_max_chars` 限制） | 关闭 |
| 排队 / 插话 | 每个渠道的 `message_mode`：`steer`（下一步注入）或 `queue`（当前任务结束后执行） | 插话 |
| 上下文增强 | 每个渠道的 `context_enhancement.group` / `.private`，可选字段与增强提示词 | 关闭 |
| 主动投递 | `proactive_delivery.enabled`；稳定的 `bot_id` + `target_id` 发送接口与控制台目标管理 | 关闭 |
| 入站图片策略 | `tools.image_input`：原图大小、单条数量、模型副本大小与总量 | 开启（安全上限） |
| 工具审批 | `tools.approval` 为指定工具启用带脱敏参数摘要与 FIFO 队列的聊天内审批；Discord、Telegram、飞书、QQ 提供原生批准/拒绝按钮，其他渠道文字回退 | 关闭 |
| 机器人命令 | `/new`、`/status`、`/version`、`/model`、`/reasoning`、`/compact`、`/session`、`/workspace`、`/history`、`/steer`、`/batch`、`/send`、`/cancel`、`/menu`、`/delivery` | 按运行时能力提供 |

群历史只有在启用 `inject_into_context` 时才会自动注入；归档正文按不可信引用数据处理，模型不能选择其他群的群标识。

### 1.1.0 新增 IM 能力

| 能力 | 配置 | 默认 | 说明 |
| --- | --- | --- | --- |
| 菜单/命令语言 | `agents.defaults.bot_language` | `zh` | 可选 `zh`、`en`、`pt-BR`、`bn-IN`、`cs`；只影响固定命令、菜单、help、usage 与错误文案，模型自由回复不强制语言 |
| 每 bot Agent 绑定 | 渠道 `agent_id` | 空 | 引用已存在的 Agent；`/workspace` 的聊天级覆盖仍优先 |
| 控制台别名 | 渠道 `alias` | 空 | 仅控制台显示，不改变实例路由 key |
| Telegram DM/群/命令白名单 | `settings.dm_allow_from`、`settings.group_allow_from`、`settings.command_allow_from` | 空 | 分别限制私聊、群聊与命令执行；留空回退渠道 `allow_from`，命令白名单为空表示不额外限制 |
| 飞书话题与命令面板 | `settings.auto_topic_on_mention`、`native_command_panel`、`assistant_center_card` | 关闭 | 群聊 @ 时开启话题，同话题后续消息免 @；`/menu` 卡片按钮可执行命令；`/new` 后发送助手中心卡 |
| 钉钉回复格式与卡片菜单 | `settings.reply_format`、`card_menu` | `card` / 关闭 | `text` 只发纯文本；配置卡片模板与机器人代码后，`/menu` 渲染为 AI 卡片，失败回退文字 |
| WhatsApp LID 自聊 | 无需新配置 | 自动 | 识别 `@lid` 自聊并禁用消息编辑，改为发送新的完整回答 |
| 工具调用原文防护 | 无需配置 | 开启 | 最终回复、流式更新与 message 工具都会拦截 `<run_code>`、`<function_calls>`、`antml:` 等工具协议原文 |
| 出站失败补发 | 无需配置 | 开启 | 最终发送失败写入 `<workspace>/state/outbound-failed.json`（0600）；每聊天最多 4 条、最多重试 3 次。只有确认成功才删除记录；`unknown` 与 `partial` 结果会保留，不自动重放 |

### 1.3.5 新增 IM 能力

| 能力 | 配置 | 默认 | 说明 |
| --- | --- | --- | --- |
| Outbox 指数退避重放与 `/outbox` | 内建 | 开启 | 明确失败的出站记录会在后台按指数退避自动重放。`/outbox [list \| retry <id> \| drop <id>]` 支持查看、手动重试或丢弃队列项（仅限私聊，群聊拦截）；`unknown`/`partial` 仍不自动重放 |
| 4 渠道 `MediaResultSender` | 内建 | 开启 | Discord、Telegram、飞书与微信个人号的媒体出站统一报告确认终态结果 |
| 统一 `IdentityLinks` 与 `/whoami` | `identity_links` | 空 | 将跨渠道用户身份映射到统一身份；`/whoami` 显示当前调用者解析后的身份与路由元数据 |
| 渠道管理 CLI | CLI | 可用 | `picoclaw channel list [--json]` 列出所有已配置渠道（含 `type`、`enabled`、`dm_policy`）；`picoclaw channel test [name] [--json]` 探测指定或全部已启用渠道的连通性 |
| Pico Web 增强与原生审批卡片 | Pico Web 内建 | 开启 | 新增非图片附件上传、会话搜索/重命名/导出/分叉/截断，以及原生审批卡片（`POST /pico/approval` 与 WebSocket `approval.resolve`） |

### 1.3.1 新增 IM 能力

| 能力 | 配置 | 默认 | 说明 |
| --- | --- | --- | --- |
| 统一引用消息上下文 | 无需配置 | 支持渠道默认开启 | QQ 原生（群聊/C2C）、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书会把一层引用消息快照附加到当前 turn。模型收到包含引用文字/作者的 `<im_reply_to>` 块；引用图片下载到 MediaStore 并沿用现有图片限制，引用文件/语音/视频只显示类型和文件名。引用内容不参与命令、审批、问题回答或批量输入判定。Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 暂不支持，见 `docs/design/im-reply-reference-followup.zh.md`。 |

### 1.3.0 新增 IM 能力

| 能力 | 配置 | 默认 | 说明 |
| --- | --- | --- | --- |
| 按渠道独立 DM 配对码 | 渠道 `dm_policy` | `pairing` | 可选 `pairing`、`allowlist`、`open`；豁免 `pico`、`pico_client`、`maixcam`、`mqtt`、`slack_webhook`、`teams_webhook`。陌生私聊在渠道入口前置拦截（不下载附件、不写持久会话）并返回 5 语言引导文案；仅在 Dashboard 渠道页批准/拒绝/撤销（状态存 `PICOCLAW_HOME/state/pairing.json`，权限 `0600`） |
| 命令作用域保护 | 内建 | 开启 | 14 个高危/跨会话命令（`reload`、`model`、`switch`、`workspace`、`delivery`、`session`、`subagents`、`list`、`show`、`check`、`use`、`batch`、`send`、`cancel`）在群聊/公开会话 fail-closed 拦截并返回 5 语言提示，保留 `/status`、`/reasoning` 群聊可用；Telegram 分作用域注册命令，飞书/QQ/钉钉/企微群聊菜单自动隐藏 |
| 工具审批去盲批与原生按钮 | `tools.approval` | 关闭 | 审批提示附带白名单参数键脱敏摘要，并发审批改用 `byChat` FIFO 队列拒绝盲批；除 Discord 外新增 Telegram、飞书、QQ 原生批准/拒绝按钮（Pico Web 按钮拆至 Wave 3.4） |
| 群历史早退归档与企微多实例隔离 | `tools.group_history.enabled` | 关闭 | Telegram、Discord、Slack、飞书、QQ、钉钉与 `whatsapp_native` 在群触发早退前旁路落库群历史；支持钉钉与多 Bot 实例，撤掉 `weixin` 误声明；修复 `wecom`/`wecom_app` 实例命名、群触发过滤与 `reqid_store` 路径隔离 |

### 投递终态与渠道安全

出站发送现在返回明确终态 `DeliveryResult`：`confirmed`、`partial`、`failed` 或 `unknown`（同时携带已确认消息 ID 与失败段位置）。只有 `confirmed` 视为成功。出站补发 outbox 只在 `confirmed` 时删除记录；`unknown`/`partial` 记录保留供核对，不自动重放；确定失败消耗有限重试次数。媒体重试按附件使用稳定的 `PartID`，只重发未确认分片，多附件部分成功时不会重复发送已确认附件。

排队入站消息（`message_mode=queue`）在确认接收前通过 fsync + rename 落盘。恢复与释放按稳定 ID 逐条领取、发布，再按 ID 单独确认；发布失败的消息保留在队列中，新入队消息不会被旧快照整体清空。停机时先停止接单，再用独立上下文限时排空 worker；超时队列中剩余的消息会走失败回调路径上报，不静默丢弃。

渠道热重载按声明的 `type` 与凭据值（包含别名渠道和同类型多实例）生成指纹，因此仅轮换 token 也会触发正确更新。候选渠道实例先启动，再按 worker 代际切换路由；只注销旧一代，候选失败时保留旧一代继续服务。按名注销旧项不会误删新 worker。

渠道安全要点：

- **企业微信应用**：只接受带签名且加密的回调；时间戳限制在 5 分钟窗口内，并缓存 nonce/MsgId 拒绝重放。
- **MaixCam**：每个连接在收发消息前完成逐设备 HMAC-SHA256 挑战；未知设备与重复连接会被拒绝，发送只定向到单个设备（不再广播）。
- **MQTT**：TLS 始终校验证书链与主机名；支持自定义 CA 与客户端证书。
- **Email**：必须配置可信 `authserv_id`，并要求 DMARC/DKIM/SPF 认证结果与 From 域名对齐，之后才信任发件人。
- **LINE**：不支持出站媒体；相关工具会在下载或合成媒体前返回明确错误。

---

## 多个机器人实例

同一渠道类型可以在 `channel_list` 下添加多个不同 key 的条目，并复用相同的 `type`。每个实例拥有独立的凭据、访问规则、会话命名空间与运行状态。控制台渠道页提供「新增机器人」，非内置实例提供「删除实例」；配置重载后 gateway 会重新加载实例。

<a id="telegram"></a>
<details>
<summary><b>Telegram</b>（推荐）</summary>

**1. 创建 Bot**

* 打开 Telegram，搜索 `@BotFather`
* 发送 `/newbot`，按提示操作
* 复制 Token

**2. 配置**

```json
{
  "channel_list": {
    "telegram": {
      "enabled": true,
      "type": "telegram",
      "token": "YOUR_BOT_TOKEN",
      "allow_from": ["YOUR_USER_ID"],
      "use_rich_messages": false
    }
  }
}
```

> 通过 Telegram 上的 `@userinfobot` 获取你的 User ID。`use_rich_messages` 默认关闭；开启后最终回复和流式草稿使用 Bot API 富消息，失败自动回退普通消息。

**3. 运行**

```bash
picoclaw gateway
```

**4. Telegram 命令菜单（启动时自动注册）**

PicoClaw 使用统一的命令定义来源。启动时会自动将 Telegram 支持的命令（例如 `/start`、`/help`、`/show`、`/list`、`/use`、`/btw`）注册到 Bot 命令菜单，确保菜单展示与实际行为一致。
Telegram 侧保留的是命令菜单注册能力；通用命令的实际执行统一走 Agent Loop 中的 commands executor。

如果注册因网络或 API 短暂异常失败，不会阻塞 channel 启动；系统会在后台自动重试。

你也可以直接在 Telegram 中管理已安装技能：

- `/list skills`
- `/use <skill> <message>`
- `/use <skill>`，然后在下一条消息里发送真正的请求
- `/use clear`
- `/btw <question>`，用于发起一个不改动当前会话历史的即时旁支提问；`/btw` 会按一次无工具的直接问答处理，不会进入常规的工具执行流程

</details>

<a id="discord"></a>
<details>
<summary><b>Discord</b></summary>

**1. 创建 Bot**

* 前往 <https://discord.com/developers/applications>
* 创建应用 → Bot → 添加 Bot
* 复制 Bot Token

**2. 启用 Intents**

* 在 Bot 设置中启用 **MESSAGE CONTENT INTENT**
* （可选）启用 **SERVER MEMBERS INTENT**（如需基于成员数据的白名单）

**3. 获取 User ID**

* Discord 设置 → 高级 → 启用 **开发者模式**
* 右键点击头像 → **复制用户 ID**

**4. 配置**

```json
{
  "channel_list": {
    "discord": {
      "enabled": true,
      "type": "discord",
      "token": "YOUR_BOT_TOKEN",
      "allow_from": ["YOUR_USER_ID"]
    }
  }
}
```

**5. 邀请 Bot**

* OAuth2 → URL Generator
* Scopes: `bot`
* Bot Permissions: `Send Messages`, `Read Message History`
* 打开生成的邀请链接，将 Bot 添加到服务器

**可选：群组触发模式**

默认情况下 Bot 会回复服务器频道中的所有消息。如需仅在 @提及时回复：

```json
{
  "channel_list": {
    "discord": {
      "group_trigger": { "mention_only": true }
    }
  }
}
```

也可通过关键词前缀触发（如 `!bot`）：

```json
{
  "channel_list": {
    "discord": {
      "group_trigger": { "prefixes": ["!bot"] }
    }
  }
}
```

**6. 运行**

```bash
picoclaw gateway
```

</details>

<a id="whatsapp"></a>
<details>
<summary><b>WhatsApp</b>（原生 whatsmeow）</summary>

PicoClaw 支持两种 WhatsApp 连接方式：

- **原生（推荐）：** 进程内使用 [whatsmeow](https://github.com/tulir/whatsmeow)，无需独立 Bridge。设置 `"use_native": true` 并留空 `bridge_url`。首次运行时用 WhatsApp 扫描 QR 码（关联设备）。会话存储在工作区下（如 `workspace/whatsapp/`）。原生渠道为**可选**构建，使用 `-tags whatsapp_native` 编译（如 `make build-whatsapp-native` 或 `go build -tags whatsapp_native ./cmd/...`）。
- **Bridge：** 连接外部 WebSocket Bridge。设置 `bridge_url`（如 `ws://localhost:3001`），保持 `use_native` 为 false。

**配置（原生）**

```json
{
  "channel_list": {
    "whatsapp": {
      "enabled": true,
      "type": "whatsapp",
      "use_native": true,
      "session_store_path": "",
      "allow_from": []
    }
  }
}
```

如果 `session_store_path` 为空，会话存储在 `<workspace>/whatsapp/`。运行 `picoclaw gateway`；首次运行时在终端扫描 QR 码（WhatsApp → 关联设备）。

</details>

<a id="weixin"></a>
<details>
<summary><b>微信 (Weixin)</b></summary>

PicoClaw 通过腾讯 iLink 官方 API 支持连接微信个人号。

**1. 登录**

运行交互式扫码登录流程：
```bash
picoclaw auth weixin
```
用微信手机端扫描打印出的二维码。登录成功后，token 会自动保存到配置文件。

**2. 配置**

（可选）在 `allow_from` 中填入你的微信用户 ID，限制可以与机器人对话的用户：
```json
{
  "channel_list": {
    "weixin": {
      "enabled": true,
      "type": "weixin",
      "token": "YOUR_TOKEN",
      "allow_from": ["YOUR_USER_ID"]
    }
  }
}
```

**3. 运行**
```bash
picoclaw gateway
```

</details>


<a id="qq"></a>
<details>
<summary><b>QQ</b></summary>

**快速设置（推荐）**

QQ 开放平台提供了一键创建 OpenClaw 兼容机器人的页面：

1. 打开 [QQ 机器人快速创建](https://q.qq.com/qqbot/openclaw/index.html)，扫码登录
2. 机器人自动创建 — 复制 **App ID** 和 **App Secret**
3. 配置 PicoClaw：

```json
{
  "channel_list": {
    "qq": {
      "enabled": true,
      "type": "qq",
      "app_id": "YOUR_APP_ID",
      "app_secret": "YOUR_APP_SECRET",
      "allow_from": []
    }
  }
}
```

4. 运行 `picoclaw gateway`，打开 QQ 与机器人聊天

> App Secret 仅显示一次，请立即保存 — 再次查看将强制重置。
>
> 通过快速创建页面创建的机器人初始仅限创建者使用，不支持群聊。如需启用群聊访问，请在 [QQ 开放平台](https://q.qq.com/) 配置沙箱模式。

**手动设置**

如果你更喜欢手动创建机器人：

* 登录 [QQ 开放平台](https://q.qq.com/) 注册成为开发者
* 创建 QQ 机器人 — 自定义头像和名称
* 从机器人设置中复制 **App ID** 和 **App Secret**
* 按上述方式配置并运行 `picoclaw gateway`

</details>

<a id="slack"></a>
<details>
<summary><b>Slack</b></summary>

**1. 创建 Slack App**

* 前往 [Slack API](https://api.slack.com/apps) 创建新应用
* 在 **OAuth & Permissions** 中添加 Bot 权限范围：`chat:write`、`app_mentions:read`、`im:history`、`im:read`、`im:write`
* 将应用安装到你的工作区
* 复制 **Bot Token**（`xoxb-...`）和 **App-Level Token**（`xapp-...`，启用 Socket Mode 后获取）

**2. 配置**

```json
{
  "channel_list": {
    "slack": {
      "enabled": true,
      "type": "slack",
      "bot_token": "xoxb-YOUR-BOT-TOKEN",
      "app_token": "xapp-YOUR-APP-TOKEN",
      "allow_from": []
    }
  }
}
```

**3. 运行**

```bash
picoclaw gateway
```

</details>

<a id="irc"></a>
<details>
<summary><b>IRC</b></summary>

**1. 配置**

```json
{
  "channel_list": {
    "irc": {
      "enabled": true,
      "type": "irc",
      "server": "irc.libera.chat:6697",
      "tls": true,
      "nick": "picoclaw-bot",
      "channels": ["#your-channel"],
      "password": "",
      "allow_from": []
    }
  }
}
```

可选：`nickserv_password` 用于 NickServ 认证，`sasl_user`/`sasl_password` 用于 SASL 认证。

**2. 运行**

```bash
picoclaw gateway
```

Bot 将连接到 IRC 服务器并加入指定的频道。

</details>

<a id="dingtalk"></a>
<details>
<summary><b>钉钉 (DingTalk)</b></summary>

**1. 创建 Bot**

* 前往 [开放平台](https://open.dingtalk.com/)
* 创建内部应用
* 复制 Client ID 和 Client Secret

**2. 配置**

```json
{
  "channel_list": {
    "dingtalk": {
      "enabled": true,
      "type": "dingtalk",
      "client_id": "YOUR_CLIENT_ID",
      "client_secret": "YOUR_CLIENT_SECRET",
      "allow_from": []
    }
  }
}
```

> `allow_from` 留空表示允许所有用户，或指定钉钉用户 ID 限制访问。

**3. 运行**

```bash
picoclaw gateway
```

</details>

<a id="line"></a>
<details>
<summary><b>LINE</b></summary>

**1. 创建 LINE Official Account**

- 前往 [LINE Developers Console](https://developers.line.biz/)
- 创建 Provider → 创建 Messaging API Channel
- 复制 **Channel Secret** 和 **Channel Access Token**

**2. 配置**

```json
{
  "channel_list": {
    "line": {
      "enabled": true,
      "type": "line",
      "channel_secret": "YOUR_CHANNEL_SECRET",
      "channel_access_token": "YOUR_CHANNEL_ACCESS_TOKEN",
      "webhook_path": "/webhook/line",
      "allow_from": []
    }
  }
}
```

> LINE Webhook 挂载在共享 Gateway 服务器上（`gateway.host`:`gateway.port`，默认 `127.0.0.1:18790`）。

**3. 设置 Webhook URL**

LINE 要求 HTTPS Webhook。使用反向代理或隧道：

```bash
# 示例：使用 ngrok（Gateway 默认端口 18790）
ngrok http 18790
```

然后在 LINE Developers Console 中将 Webhook URL 设置为 `https://your-domain/webhook/line` 并启用 **Use webhook**。

**4. 运行**

```bash
picoclaw gateway
```

> 在群聊中，Bot 仅在被 @提及时回复。回复会引用原始消息。

</details>

<a id="feishu"></a>
<details>
<summary><b>飞书 (Feishu)</b></summary>

PicoClaw 通过 WebSocket/SDK 模式连接飞书 — 无需公网 Webhook URL 或回调服务器。

**1. 创建应用**

* 前往 [飞书开放平台](https://open.feishu.cn/) 创建应用
* 在应用设置中启用 **机器人** 能力
* 创建版本并发布应用（应用必须发布后才能生效）
* 复制 **App ID**（以 `cli_` 开头）和 **App Secret**

**2. 配置**

```json
{
  "channel_list": {
    "feishu": {
      "enabled": true,
      "type": "feishu",
      "app_id": "cli_xxx",
      "app_secret": "YOUR_APP_SECRET",
      "allow_from": []
    }
  }
}
```

可选：`encrypt_key` 和 `verification_token` 用于事件加密（生产环境推荐）。

**3. 运行并聊天**

```bash
picoclaw gateway
```

打开飞书，搜索你的机器人名称即可开始聊天。也可以将机器人添加到群组 — 使用 `group_trigger.mention_only: true` 设置为仅在 @提及时回复。

完整选项请参考 [飞书渠道配置指南](../channels/feishu/README.zh.md)。

</details>

<a id="wecom"></a>
<details>
<summary><b>企业微信 (WeCom)</b></summary>

PicoClaw 现在将企业微信统一为一个基于 WebSocket 的 AI Bot 渠道。
它不再需要公网 webhook 回调地址。

完整配置说明和迁移说明请参考 [企业微信配置指南](../channels/wecom/README.zh.md)。

**推荐快速接入**

**1. 认证**

```bash
picoclaw auth wecom
```

该命令会显示二维码，等待你在企业微信里确认，然后把 `bot_id` 和 `secret` 写入 `channels.wecom`。

**2. 如需手动配置**

```json
{
  "channel_list": {
    "wecom": {
      "enabled": true,
      "type": "wecom",
      "bot_id": "YOUR_BOT_ID",
      "secret": "YOUR_SECRET",
      "websocket_url": "wss://openws.work.weixin.qq.com",
      "send_thinking_message": true,
      "allow_from": [],
      "reasoning_channel_id": ""
    }
  }
}
```

**3. 运行**

```bash
picoclaw gateway
```

> 这个分支中旧的 `wecom_app` 和 `wecom_aibot` 配置已经被统一的 `channels.wecom` 替代。

</details>

<a id="onebot"></a>
<details>
<summary><b>OneBot（通过 OneBot 协议连接 QQ）</b></summary>

OneBot 是 QQ 机器人的开放协议。PicoClaw 通过 WebSocket 连接任何 OneBot v11 兼容实现（如 [Lagrange](https://github.com/LagrangeDev/Lagrange.Core)、[NapCat](https://github.com/NapNeko/NapCatQQ)）。

**1. 设置 OneBot 实现**

安装并运行 OneBot v11 兼容的 QQ 机器人框架，启用其 WebSocket 服务器。

**2. 配置**

```json
{
  "channel_list": {
    "onebot": {
      "enabled": true,
      "type": "onebot",
      "ws_url": "ws://127.0.0.1:8080",
      "access_token": "",
      "allow_from": []
    }
  }
}
```

| 字段 | 说明 |
|------|------|
| `ws_url` | OneBot 实现的 WebSocket URL |
| `access_token` | 认证用的访问令牌（如果在 OneBot 中配置了的话） |
| `reconnect_interval` | 重连间隔（秒）（默认：5） |

**3. 运行**

```bash
picoclaw gateway
```

</details>

<a id="maixcam"></a>
<details>
<summary><b>MaixCam</b></summary>

专为 Sipeed AI 摄像头硬件设计的集成通道。

```json
{
  "channel_list": {
    "maixcam": {
      "enabled": true,
      "type": "maixcam"
    }
  }
}
```

```bash
picoclaw gateway
```

</details>

<a id="mqtt"></a>
<details>
<summary><b>MQTT</b></summary>

任意 MQTT 客户端均可通过 Broker 与 PicoClaw 通信。设备或服务向 Broker 发布请求，PicoClaw 订阅后处理并将响应发布回去。

**1. 配置**

```json
{
  "channel_list": {
    "mqtt": {
      "enabled": true,
      "type": "mqtt",
      "settings": {
        "broker": "ssl://your-broker:8883",
        "agent_id": "assistant",
        "topic_prefix": "/picoclaw",
        "keep_alive": 60,
        "qos": 0
      }
    }
  }
}
```

用户名和密码存储于 `~/.picoclaw/.security.yml`：

```yaml
channel_list:
  mqtt:
    settings:
      username: your_username
      password: your_password
```

**Topic 格式**

```
{prefix}/{agent_id}/{client_id}/request    # 客户端 → PicoClaw
{prefix}/{agent_id}/{client_id}/response   # PicoClaw → 客户端
```

`client_id` 由客户端自行指定，用于区分不同设备或会话。

**2. 运行**

```bash
picoclaw gateway
```

**3. 测试**

```bash
# 发送消息
mosquitto_pub -t "/picoclaw/assistant/device1/request" \
  -m '{"text": "你好"}'

# 订阅响应
mosquitto_sub -t "/picoclaw/assistant/device1/response"
```

完整配置选项请参考 [MQTT 渠道文档](../channels/mqtt/README.zh.md)。

</details>
