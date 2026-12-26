# 💬 Chat Apps Configuration

> Back to [README](../README.md)

## 💬 Chat Apps

Talk to your picoclaw through Telegram, Discord, WhatsApp, QQ, DingTalk, LINE, WeCom, WeCom App, Feishu, Slack, Matrix, Email, iMessage, IRC, OneBot, MQTT, MaixCam, or Pico (native protocol)

> **Note**: Channels that rely on HTTP callbacks share a single Gateway HTTP server (`gateway.host`:`gateway.port`, default `127.0.0.1:18790`). Socket/stream-based channels such as Feishu, DingTalk, and WeCom do not rely on the shared webhook server for inbound delivery.

| Channel              | Difficulty         | Description                                           | Documentation                                                                                                    |
| -------------------- | ------------------ | ----------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| **Telegram**         | ⭐ Easy            | Recommended, voice-to-text, long polling (no public IP needed) | [Docs](../channels/telegram/README.md)                                                                  |
| **Discord**          | ⭐ Easy            | Socket Mode, group/DM support, rich bot ecosystem     | [Docs](../channels/discord/README.md)                                                                           |
| **WhatsApp**         | ⭐ Easy            | Native (QR scan) or Bridge URL                        | [Docs](#whatsapp)                                                                                                |
| **Weixin**           | ⭐ Easy            | Native QR scan (Tencent iLink API)                    | [Docs](#weixin)                                                                            |
| **Slack**            | ⭐ Easy            | **Socket Mode** (no public IP needed), enterprise     | [Docs](../channels/slack/README.md)                                                                             |
| **QQ**               | ⭐⭐ Medium        | Official bot API, Chinese community                   | [Docs](../channels/qq/README.md)                                                                                |
| **DingTalk**         | ⭐⭐ Medium        | Stream mode (no public IP needed), enterprise         | [Docs](../channels/dingtalk/README.md)                                                                          |
| **LINE**             | ⭐⭐⭐ Advanced    | HTTPS Webhook required                                | [Docs](../channels/line/README.md)                                                                              |
| **WeCom (企业微信)** | ⭐⭐⭐ Advanced    | Official AI Bot over WebSocket, streaming + media     | [Docs](../channels/wecom/README.md) |
| **WeCom App (自建应用)** | ⭐⭐⭐ Advanced | HTTP callback + AES, media, Markdown | [Docs](../channels/wecom/README-wecom-app.md) |
| **Feishu (飞书)**    | ⭐⭐⭐ Advanced    | Enterprise collaboration, feature-rich                | [Docs](../channels/feishu/README.md)                                                                            |
| **Matrix**           | ⭐⭐ Medium        | CS API long polling, threads, media, optional E2EE    | [Docs](../channels/matrix/README.md)                                                                            |
| **Email**            | ⭐⭐ Medium        | IMAP polling + SMTP replies, attachments              | [Docs](../channels/email/README.md)                                                                             |
| **iMessage**         | ⭐⭐ Medium        | macOS Messages.app or an external bridge command      | [Docs](../channels/imessage/README.md)                                                                          |
| **IRC**              | ⭐⭐ Medium        | Server + TLS configuration                            | [Docs](#irc)                                                                                                     |
| **OneBot**           | ⭐⭐ Medium        | NapCat/Go-CQHTTP compatible, community ecosystem      | [Docs](../channels/onebot/README.md)                                                                            |
| **MQTT**             | ⭐ Easy            | Any MQTT client via broker pub/sub                    | [Docs](../channels/mqtt/README.md)                                                                              |
| **MaixCam**          | ⭐ Easy            | Hardware integration channel for Sipeed AI cameras    | [Docs](../channels/maixcam/README.md)                                                                           |
| **Pico**             | ⭐ Easy            | Native PicoClaw protocol channel                      |                                                                                                                  |

## Shared IM capabilities

These features are optional and default to the previous behavior.

| Feature | Where | Default |
| --- | --- | --- |
| Group archive + `group_history` / `group_file` tools | `tools.group_history.enabled`, `tools.group_file.enabled`; Telegram, Discord, Slack, Feishu, QQ, DingTalk, `whatsapp_native` (including multi-bot instances, archived before group-trigger early return) | Off |
| Bulk group-context injection | `tools.group_history.inject_into_context` (bounded by `inject_recent_messages` / `inject_max_chars`) | Off |
| Queue vs steer | Per-channel `message_mode`: `steer` (inject at the next step) or `queue` (run after the current task) | Steer |
| Context enhancement | Per-channel `context_enhancement.group` / `.private` with field selection and guidance text | Off |
| Proactive delivery | `proactive_delivery.enabled`; stable `bot_id` + `target_id` send API (`/api/proactive/send`) and dashboard target management | Off |
| Inbound image policy | `tools.image_input`: source size, count per message, model-copy size and total budget | On with safe limits |
| Tool approvals | `tools.approval` enables chat approval for selected tools with redacted parameter summaries and FIFO queuing; Discord, Telegram, Feishu and QQ show native Approve/Reject buttons, other channels use text fallback | Off |
| Bot commands | `/new`, `/status`, `/version`, `/model`, `/reasoning`, `/compact`, `/session`, `/workspace`, `/history`, `/steer`, `/batch`, `/send`, `/cancel`, `/menu`, `/delivery` | Available where the runtime supports them |

Group history is never read automatically unless `inject_into_context` is enabled. Archived text is treated as untrusted reference data, and the model cannot choose another group's identity.

## New IM capabilities in 1.1.0

| Feature | Configuration | Default | Notes |
| --- | --- | --- | --- |
| Menu and command language | `agents.defaults.bot_language` | `zh` | One of `zh`, `en`, `pt-BR`, `bn-IN`, `cs`. Applies to fixed commands, menus, help, usage and errors only; model replies are not forced |
| Per-bot agent binding | Channel `agent_id` | Empty | Must reference an existing agent. A chat-level `/workspace` override still wins |
| Console alias | Channel `alias` | Empty | Dashboard display only; the instance routing key is unchanged |
| Telegram DM/group/command allowlists | `settings.dm_allow_from`, `settings.group_allow_from`, `settings.command_allow_from` | Empty | Scope direct chats, group chats and command execution separately; empty falls back to the channel `allow_from`, and an empty command list adds no restriction |
| Feishu topics and command panel | `settings.auto_topic_on_mention`, `native_command_panel`, `assistant_center_card` | Off | Opens a thread on group mentions and treats later thread messages as mentions; `/menu` card buttons execute commands; `/new` sends the assistant-center card |
| DingTalk reply format and card menu | `settings.reply_format`, `card_menu` | `card` / off | `text` sends plain text only; with a card template and robot code, `/menu` renders as an AI Card and falls back to text |
| WhatsApp LID self-chat | No new configuration | Automatic | Detects `@lid` self-chat, disables message edits and sends the complete answer as a new message |
| Raw tool-call guard | No configuration | On | Final replies, streaming updates and the message tool strip `<run_code>`, `<function_calls>`, `antml:` and similar protocol markup |
| Outbound failure outbox | No configuration | On | Final-send failures are written to `<workspace>/state/outbound-failed.json` (0600); up to 4 entries per chat, at most 3 retries. Only a confirmed delivery removes an entry; `unknown` and `partial` results stay recorded and are not replayed automatically |

## New IM capabilities in 1.3.5

| Feature | Configuration | Default | Notes |
| --- | --- | --- | --- |
| Outbox backoff replay & `/outbox` | Built-in | On | Definite-failure outbox entries are replayed in the background with exponential backoff. `/outbox [list \| retry <id> \| drop <id>]` inspects, manually retries, or drops queued items (direct-only; blocked in group chats). `unknown`/`partial` entries still are not auto-replayed |
| 4-channel `MediaResultSender` | Built-in | On | Discord, Telegram, Feishu and Weixin report confirmed terminal delivery results for outbound media sends |
| Unified `IdentityLinks` & `/whoami` | `identity_links` | Empty | Maps cross-channel user identities to a unified identity. `/whoami` reports the caller's resolved identity and routing metadata |
| Channel CLI probes | CLI | Available | `picoclaw channel list [--json]` lists configured channels with `type`, `enabled` and `dm_policy`; `picoclaw channel test [name] [--json]` probes one channel (or all enabled channels) |
| Pico Web upgrades & native approval cards | Built-in for Pico Web | On | Adds non-image file uploads, session search/rename/export/fork/truncate, and native in-chat approval cards via `POST /pico/approval` and WebSocket `approval.resolve` |

## New IM capabilities in 1.3.1

| Feature | Configuration | Default | Notes |
| --- | --- | --- | --- |
| Unified quoted-message context | No configuration | On for supported channels | QQ native (group/C2C), WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu attach a one-level quoted-message snapshot to the current turn. The model receives an `<im_reply_to>` block with quoted text/author; quoted images are downloaded into MediaStore and processed through the normal image limits, while quoted files/audio/video are represented only by kind and filename. Quoted content never participates in command, approval, question or batch-input decisions. Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE are not yet supported; see `docs/design/im-reply-reference-followup.zh.md`. |

## New IM capabilities in 1.3.0

| Feature | Configuration | Default | Notes |
| --- | --- | --- | --- |
| Per-channel DM pairing | Channel `dm_policy` | `pairing` | Options: `pairing`, `allowlist`, `open`. Exempts `pico`, `pico_client`, `maixcam`, `mqtt`, `slack_webhook` and `teams_webhook`. Unknown DM senders are stopped at the channel entry (no attachment download, no session write) and receive a 5-language pairing prompt; approve, reject or revoke requests in the Dashboard channel page (`PICOCLAW_HOME/state/pairing.json`, 0600) |
| Direct-only command scope | Built-in | On | 14 sensitive/cross-session commands (`reload`, `model`, `switch`, `workspace`, `delivery`, `session`, `subagents`, `list`, `show`, `check`, `use`, `batch`, `send`, `cancel`) are blocked fail-closed in group/public chats with a 5-language prompt; `/status` and `/reasoning` stay available in groups; Telegram registers scoped menus and Feishu/QQ/DingTalk/WeCom hide `DirectOnly` commands in group menus |
| Safer approvals & native buttons | `tools.approval` | Off | Approval prompts include redacted parameter summaries and use per-chat FIFO queues to prevent blind approvals. Native Approve/Reject buttons are supported on Discord, Telegram, Feishu and QQ (Pico Web buttons are planned for Wave 3.4) |
| Pre-trigger group history & multi-bot fixes | `tools.group_history.enabled` | Off | Telegram, Discord, Slack, Feishu, QQ, DingTalk and `whatsapp_native` archive group messages before `ShouldRespondInGroup` early returns; multi-bot instance names are preserved, `weixin` removes unsupported group-history capability claims, and `wecom`/`wecom_app` isolate instance state and group triggers |

## Delivery outcomes and channel safety

Outbound sends now report a terminal `DeliveryResult` state: `confirmed`, `partial`, `failed` or `unknown` (with confirmed message IDs and the failed part where available). Only `confirmed` counts as success. The outbound outbox deletes an entry only on `confirmed`; `unknown`/`partial` entries remain for inspection and are not replayed automatically, and definite failures consume bounded retries. Media retries reuse a stable `PartID` per attachment and resend only parts that were not confirmed, so a partially successful multi-attachment send does not duplicate confirmed attachments.

Queued inbound messages (`message_mode=queue`) are persisted with fsync + rename before acceptance. Recovery and release claim items by stable ID, publish, then acknowledge each ID individually; a publish failure keeps the item queued, and concurrently enqueued messages are never cleared by an older snapshot. Shutdown stops accepting work, gives workers a bounded drain with an independent context, and reports messages left in timed-out queues through the failure path instead of silently dropping them.

Channel hot reload uses a fingerprint of the declared `type` plus credential values (including aliases and multiple instances of the same type), so rotating only a token still triggers the right update. Candidate channel instances are started before routes are swapped by worker generation; only the old generation is retired, and a failed candidate leaves the old generation serving. Reload of a channel does not unregister the new worker by name.

Channel-specific security notes:

- **WeCom App**: only signed, encrypted callbacks are accepted; timestamps are limited to a 5-minute window and nonces/MsgIds are cached to reject replays.
- **MaixCam**: every connection completes a per-device HMAC-SHA256 challenge before messages or replies; unknown devices and duplicate connections are rejected, and sends are directed to one device (no broadcast).
- **MQTT**: TLS always verifies the chain and hostname; custom CA and client certificates are supported.
- **Email**: a trusted `authserv_id` and aligned DMARC/DKIM/SPF `Authentication-Results` are required before a sender becomes trusted.
- **LINE**: outbound media is not supported and tools fail with an explicit error before downloading or synthesizing media.

## Multiple bot instances

Any channel type can be instantiated more than once by adding another entry under `channel_list` with a unique key and the same `type`. Each instance has its own credentials, access rules, session namespace and runtime state. The dashboard channel page offers **Add bot** (and **Delete instance** for non-built-in entries); the gateway reloads instances on config reload.

<a id="telegram"></a>
<details>
<summary><b>Telegram</b> (Recommended)</summary>

**1. Create a bot**

* Open Telegram, search `@BotFather`
* Send `/newbot`, follow prompts
* Copy the token

**2. Configure**

```json
{
  "channel_list": {
    "telegram": {
      "enabled": true,
      "type": "telegram",
      "token": "YOUR_BOT_TOKEN",
      "allow_from": ["YOUR_USER_ID"],
      "use_markdown_v2": false,
      "use_rich_messages": false
    }
  }
}
```

> Get your user ID from `@userinfobot` on Telegram. `use_rich_messages` defaults to false; when enabled, final replies and streamed drafts use Bot API rich messages and fall back to standard messages on failure.

**3. Run**

```bash
picoclaw gateway
```

**4. Telegram command menu (auto-registered at startup)**

PicoClaw now keeps command definitions in one shared registry. On startup, Telegram will automatically register supported bot commands (for example `/start`, `/help`, `/show`, `/list`, `/use`, `/btw`) so command menu and runtime behavior stay in sync.
Telegram command menu registration remains channel-local discovery UX; generic command execution is handled centrally in the agent loop via the commands executor.

If command registration fails (network/API transient errors), the channel still starts and PicoClaw retries registration in the background.

You can also inspect skills and MCP servers directly from Telegram:

- `/list skills`
- `/list mcp`
- `/show mcp <server>`
- `/use <skill> <message>`
- `/use <skill>` and then send the actual request in the next message
- `/use clear`
- `/btw <question>` to ask an immediate side question without changing the active session history; `/btw` is handled as a no-tool query and does not enter the normal tool-execution flow

**4. Advanced Formatting**
You can set use_markdown_v2: true to enable enhanced formatting options. This allows the bot to utilize the full range of Telegram MarkdownV2 features, including nested styles, spoilers, and custom fixed-width blocks.

</details>

<a id="discord"></a>
<details>
<summary><b>Discord</b></summary>

**1. Create a bot**

* Go to <https://discord.com/developers/applications>
* Create an application → Bot → Add Bot
* Copy the bot token

**2. Enable intents**

* In the Bot settings, enable **MESSAGE CONTENT INTENT**
* (Optional) Enable **SERVER MEMBERS INTENT** if you plan to use allow lists based on member data

**3. Get your User ID**
* Discord Settings → Advanced → enable **Developer Mode**
* Right-click your avatar → **Copy User ID**

**4. Configure**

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

**5. Invite the bot**

* OAuth2 → URL Generator
* Scopes: `bot`
* Bot Permissions: `Send Messages`, `Read Message History`
* Open the generated invite URL and add the bot to your server

**Optional: Group trigger mode**

By default the bot responds to all messages in a server channel. To restrict responses to @-mentions only, add:

```json
{
  "channel_list": {
    "discord": {
      "group_trigger": { "mention_only": true }
    }
  }
}
```

You can also trigger by keyword prefixes (e.g. `!bot`):

```json
{
  "channel_list": {
    "discord": {
      "group_trigger": { "prefixes": ["!bot"] }
    }
  }
}
```

**6. Run**

```bash
picoclaw gateway
```

</details>

<a id="whatsapp"></a>
<details>
<summary><b>WhatsApp</b> (native via whatsmeow)</summary>

PicoClaw can connect to WhatsApp in two ways:

- **Native (recommended):** In-process using [whatsmeow](https://github.com/tulir/whatsmeow). No separate bridge. Set `"use_native": true` and leave `bridge_url` empty. On first run, scan the QR code with WhatsApp (Linked Devices). Session is stored under your workspace (e.g. `workspace/whatsapp/`). The native channel is **optional** to keep the default binary small; build with `-tags whatsapp_native` (e.g. `make build-whatsapp-native` or `go build -tags whatsapp_native ./cmd/...`).
- **Bridge:** Connect to an external WebSocket bridge. Set `bridge_url` (e.g. `ws://localhost:3001`) and keep `use_native` false.

**Configure (native)**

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

If `session_store_path` is empty, the session is stored in `<workspace>/whatsapp/`. Run `picoclaw gateway`; on first run, scan the QR code printed in the terminal with WhatsApp → Linked Devices.

</details>

<a id="weixin"></a>
<details>
<summary><b>Weixin</b> (WeChat Personal)</summary>

PicoClaw supports connecting to your personal WeChat account using the official Tencent iLink API.

**1. Login**

Run the interactive QR login flow:
```bash
picoclaw auth weixin
```
Scan the printed QR code with your WeChat mobile app. On success, the token is saved to your config.

**2. Configure**

(Optional) Update `allow_from` with your WeChat User ID to restrict who can message the bot:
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

**3. Run**
```bash
picoclaw gateway
```

</details>

<a id="qq"></a>
<details>
<summary><b>QQ</b></summary>

**Quick setup (recommended)**

QQ Open Platform provides a one-click setup page for OpenClaw-compatible bots:

1. Open [QQ Bot Quick Start](https://q.qq.com/qqbot/openclaw/index.html) and scan the QR code to log in
2. A bot is created automatically — copy the **App ID** and **App Secret**
3. Configure PicoClaw:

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

4. Run `picoclaw gateway` and open QQ to chat with your bot

> The App Secret is only shown once. Save it immediately — viewing it again will force a reset.
>
> Bots created via the quick setup page are initially for the creator only and do not support group chats. To enable group access, configure sandbox mode on the [QQ Open Platform](https://q.qq.com/).

**Manual setup**

If you prefer to create the bot manually:

* Log in at [QQ Open Platform](https://q.qq.com/) to register as a developer
* Create a QQ bot — customize its avatar and name
* Copy the **App ID** and **App Secret** from the bot settings
* Configure as shown above and run `picoclaw gateway`

</details>

<a id="dingtalk"></a>
<details>
<summary><b>DingTalk</b></summary>

**1. Create a bot**

* Go to [Open Platform](https://open.dingtalk.com/)
* Create an internal app
* Copy Client ID and Client Secret

**2. Configure**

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

> Set `allow_from` to empty to allow all users, or specify DingTalk user IDs to restrict access.

**3. Run**

```bash
picoclaw gateway
```
</details>


<a id="line"></a>
<details>
<summary><b>LINE</b></summary>

**1. Create a LINE Official Account**

- Go to [LINE Developers Console](https://developers.line.biz/)
- Create a provider → Create a Messaging API channel
- Copy **Channel Secret** and **Channel Access Token**

**2. Configure**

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

> LINE webhook is served on the shared Gateway server (`gateway.host`:`gateway.port`, default `127.0.0.1:18790`).

**3. Set up Webhook URL**

LINE requires HTTPS for webhooks. Use a reverse proxy or tunnel:

```bash
# Example with ngrok (gateway default port is 18790)
ngrok http 18790
```

Then set the Webhook URL in LINE Developers Console to `https://your-domain/webhook/line` and enable **Use webhook**.

**4. Run**

```bash
picoclaw gateway
```

> In group chats, the bot responds only when @mentioned. Replies quote the original message.

</details>

<a id="wecom"></a>
<details>
<summary><b>WeCom (企业微信)</b></summary>

PicoClaw now exposes WeCom as a single AI Bot channel over WebSocket.
No public webhook callback URL is required.

See [WeCom Configuration Guide](../channels/wecom/README.md) for the full configuration reference and migration notes.

**Quick Setup - Recommended**

**1. Authenticate**

```bash
picoclaw auth wecom
```

This command shows a QR code, waits for approval in WeCom, and writes `bot_id` + `secret` into `channels.wecom`.

**2. Configure manually if needed**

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

**3. Run**

```bash
picoclaw gateway
```

> Legacy `wecom_app` and `wecom_aibot` entries are replaced by the unified `channels.wecom` config in this branch.

</details>

<a id="feishu"></a>
<details>
<summary><b>Feishu (Lark)</b></summary>

PicoClaw connects to Feishu via WebSocket/SDK mode — no public webhook URL or callback server needed.

**1. Create an app**

* Go to [Feishu Open Platform](https://open.feishu.cn/) and create an application
* In the app settings, enable the **Bot** capability
* Create a version and publish the app (the app must be published to take effect)
* Copy the **App ID** (starts with `cli_`) and **App Secret**

**2. Configure**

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

Optional fields: `encrypt_key` and `verification_token` for event encryption (recommended for production).

**3. Run and chat**

```bash
picoclaw gateway
```

Open Feishu, search for your bot name, and start chatting. You can also add the bot to a group — use `group_trigger.mention_only: true` to only respond when @mentioned.

For full options, see [Feishu Channel Configuration Guide](../channels/feishu/README.md).

</details>

<a id="slack"></a>
<details>
<summary><b>Slack</b></summary>

**1. Create a Slack app**

* Go to [Slack API](https://api.slack.com/apps) and create a new app
* Under **OAuth & Permissions**, add bot scopes: `chat:write`, `app_mentions:read`, `im:history`, `im:read`, `im:write`
* Install the app to your workspace
* Copy the **Bot Token** (`xoxb-...`) and **App-Level Token** (`xapp-...`, enable Socket Mode to get this)

**2. Configure**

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

**3. Run**

```bash
picoclaw gateway
```

</details>

<a id="irc"></a>
<details>
<summary><b>IRC</b></summary>

**1. Configure**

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

Optional: `nickserv_password` for NickServ authentication, `sasl_user`/`sasl_password` for SASL auth.

**2. Run**

```bash
picoclaw gateway
```

The bot will connect to the IRC server and join the specified channels.

</details>

<a id="onebot"></a>
<details>
<summary><b>OneBot (QQ via OneBot protocol)</b></summary>

OneBot is an open protocol for QQ bots. PicoClaw connects to any OneBot v11 compatible implementation (e.g., [Lagrange](https://github.com/LagrangeDev/Lagrange.Core), [NapCat](https://github.com/NapNeko/NapCatQQ)) via WebSocket.

**1. Set up a OneBot implementation**

Install and run a OneBot v11 compatible QQ bot framework. Enable its WebSocket server.

**2. Configure**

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

| Field | Description |
|-------|-------------|
| `ws_url` | WebSocket URL of the OneBot implementation |
| `access_token` | Access token for authentication (if configured in OneBot) |
| `reconnect_interval` | Reconnect interval in seconds (default: 5) |

**3. Run**

```bash
picoclaw gateway
```

</details>

<a id="mqtt"></a>
<details>
<summary><b>MQTT</b></summary>

Any MQTT client can communicate with PicoClaw via a broker. Devices or services publish requests to the broker; PicoClaw subscribes, processes them, and publishes responses back.

**1. Configure**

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

Username and password go in `~/.picoclaw/.security.yml`:

```yaml
channel_list:
  mqtt:
    settings:
      username: your_username
      password: your_password
```

**Topic format**

```
{prefix}/{agent_id}/{client_id}/request    # Client → PicoClaw
{prefix}/{agent_id}/{client_id}/response   # PicoClaw → Client
```

`client_id` is set by your client application to identify different devices or sessions.

**2. Run**

```bash
picoclaw gateway
```

**3. Test**

```bash
# Send a message
mosquitto_pub -t "/picoclaw/assistant/device1/request" \
  -m '{"text": "Hello"}'

# Subscribe to responses
mosquitto_sub -t "/picoclaw/assistant/device1/response"
```

For full configuration options see [MQTT Channel Docs](../channels/mqtt/README.md).

</details>
