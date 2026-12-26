---
id: index
title: Chat Channels
sidebar_label: Overview
---

# Chat Channels

Connect PicoClaw to messaging platforms through **gateway** mode:

```bash
picoclaw gateway
```

## Configuration shape

Channels live under the top-level `channel_list` key (config schema version 3). Every
entry has a `type` and keeps channel-specific fields under `settings`:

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

<a id="common-channel-fields"></a>

### Common channel fields

Common fields stay at the channel entry level:

| Field | Description |
| --- | --- |
| `enabled` | Start the channel when the gateway starts |
| `type` | Channel type from the table below |
| `allow_from` | Sender allowlist; empty lets `dm_policy` decide for DMs (`pairing` by default), `["*"]` allows all explicitly |
| `dm_policy` | Per-channel DM access policy: `pairing` (default), `allowlist` or `open`. Exempts `pico`, `pico_client`, `maixcam`, `mqtt`, `slack_webhook` and `teams_webhook` |
| `agent_id` | Bind this bot to an existing agent; a chat-level `/workspace` override still wins |
| `alias` | Console-only display name; routing keeps the config key |
| `reasoning_channel_id` | Route reasoning output to a separate chat |
| `group_trigger` | Group behavior: `mention_only`, `prefixes` |
| `typing` | Typing indicator settings |
| `placeholder` | Placeholder message settings |
| `message_mode` | `steer` (inject at the next step) or `queue` (wait for the current task) |
| `context_enhancement` | Optional per-scene source fields and guidance prompt |
| `settings` | Channel-specific fields such as tokens and endpoints |

The legacy top-level `channels` key and the flat channel layout are migrated to
`channel_list` + `settings` when a version 2 config is loaded. New configs should use
the current shape directly.

## New in 1.3.5

- **Pico Web upgrades** — native approval cards, non-image file uploads, and session search, rename, export and fork.
- **4-channel `MediaResultSender`** — unified media result delivery across 4 IM channels.
- **Outbox backoff & `/outbox`** — exponential backoff for retryable failed deliveries and a `/outbox` command to inspect queued items.
- **`IdentityLinks` & `/whoami`** — cross-channel identity linking and `/whoami` inspection.

## New in 1.3.1

- **Quoted-message context** — QQ native (group/C2C), WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu attach a one-level quoted-message snapshot to the current turn. Quoted text and author enter an `<im_reply_to>` prompt block; quoted images are downloaded and processed through the normal image limits, while quoted files/audio/video stay type/name summaries.
- **Command-safe design** — quoted content never enters `msg.Content` and never participates in command, approval, question-answer or batch-input decisions. Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE remain unsupported; see `docs/design/im-reply-reference-followup.zh.md`.

## New in 1.3.0

- **Per-channel DM pairing** — `dm_policy` defaults to `pairing` across 19 IM channels (exempting `pico`, `pico_client`, `maixcam`, `mqtt`, `slack_webhook` and `teams_webhook`). Unknown DM senders receive a 5-language pairing prompt before attachment download or session writes; approve, reject or revoke requests in the Dashboard channel page (`PICOCLAW_HOME/state/pairing.json`, `0600`).
- **Command scope protection** — 14 sensitive/cross-session commands are blocked fail-closed in group/public chats (`/status` and `/reasoning` stay available); Telegram registers scoped menus and Feishu/QQ/DingTalk/WeCom hide `DirectOnly` commands in group menus.
- **Approval summaries & native buttons** — tool approvals carry redacted parameter summaries and per-chat FIFO queues; native Approve/Reject buttons now support Discord, Telegram, Feishu and QQ (Pico Web buttons deferred to Wave 3.4).
- **Group history & WeCom isolation** — pre-trigger group-history archiving across 6 channels + `whatsapp_native` (with DingTalk and multi-bot support; unsupported `weixin` claim removed), plus `wecom`/`wecom_app` instance isolation and group-trigger fixes.

## New in 1.1.0

- **Five-language bot text** — `agents.defaults.bot_language` (default `zh`; also
  `en`, `pt-BR`, `bn-IN`, `cs`) localizes fixed commands, menus, help, usage and
  errors.
- **Telegram scoped allowlists** — `dm_allow_from`, `group_allow_from` and
  `command_allow_from` under `settings`; empty values fall back to `allow_from`.
- **Feishu** — `auto_topic_on_mention`, `native_command_panel`,
  `assistant_center_card`, and automatic voice replies for voice input.
- **DingTalk** — `reply_format=card|text` and `card_menu`.
- **WhatsApp native** — LID self-chat edits are disabled; the answer is sent as a
  new message.
- **Connection tests** — `POST /api/channels/{name}/test` probes credentials and
  connectivity without creating a session or calling the model.

## Supported channel types

| Type | Channel | Notes |
| --- | --- | --- |
| `telegram` | Telegram | Recommended. Long polling, MarkdownV2 option, voice transcription. |
| `discord` | Discord | Bot token, message intents, group trigger. |
| `slack` | Slack | Socket Mode, no public IP needed. |
| `qq` | QQ | Official QQ bot API (`app_id` + `app_secret`). |
| `dingtalk` | DingTalk | Stream mode, no public IP needed. |
| `wecom` | WeCom | AI Bot over WebSocket, streaming and media. |
| `wecom_app` | WeCom App | Self-built application over encrypted HTTP callback (AES, signature and CorpID/AgentID checks). |
| `weixin` | WeChat | Native QR login through the Tencent iLink API. |
| `feishu` | Feishu / Lark | Enterprise collaboration; set `is_lark` for the international service. |
| `matrix` | Matrix | CS API long polling, threads, media, optional E2EE. |
| `email` | Email | IMAP polling and SMTP replies; requires a trusted `authserv_id` with aligned DMARC/DKIM/SPF. |
| `imessage` | iMessage | Messages.app on macOS or an external bridge on any platform. |
| `line` | LINE | HTTPS webhook through the shared gateway server; outbound text only (media/voice rejected). |
| `onebot` | OneBot | NapCat / Go-CQHTTP compatible WebSocket. |
| `whatsapp` | WhatsApp bridge | Connects to a WhatsApp bridge URL. |
| `whatsapp_native` | WhatsApp native | Native mode, requires a build with the `whatsapp_native` tag. |
| `maixcam` | MaixCam | Sipeed AI camera integration with HMAC device authentication and targeted replies. |
| `vk` | VK | Community bot over the Long Poll API. |
| `irc` | IRC | Server, TLS, SASL/NickServ and channel list. |
| `mqtt` | MQTT | Publish/subscribe through a broker; TLS always verifies chain and hostname. |
| `deltachat` | Delta Chat | Email-based, end-to-end encrypted chat over JSON-RPC. |
| `teams_webhook` | Microsoft Teams | Output-only webhook targets. |
| `slack_webhook` | Slack webhook | Output-only Slack Incoming Webhooks. |
| `pico` | Pico | Native PicoClaw WebSocket server channel. |
| `pico_client` | Pico client | Connects PicoClaw to a remote Pico endpoint. |

Webhook-based channels share the gateway HTTP server (`gateway.host` and
`gateway.port`, default port `18790`). Socket, stream and polling channels do not
depend on that shared server: Telegram, Discord, Slack Socket Mode, Feishu, DingTalk,
WeCom, IRC, MQTT and Delta Chat manage their own connections.

## Access control and privacy

`dm_policy` defaults to `"pairing"` on controlled IM channels: senders already listed in `allow_from` are admitted directly, while unknown DM senders receive a pairing code prompt until approved in the Dashboard channel page. Set `dm_policy` to `"allowlist"` to reject unlisted senders without issuing a pairing prompt, or `"open"` to allow all DMs. `["*"]` in `allow_from` is an explicit allow-all and logs a warning at startup.

Channel visibility is separate from access control:

- Private memories are readable in every channel by default. Use
  `memory.private_channel_exclusions` to opt specific channels out.
- Group and public chats never receive `audience=private` memories in prompts or in
  the `memory` tool, and never enter automatic memory extraction.
- Group and public chats only accept `realm=real`. Explicit `fictional` or `work`
  retrieval is rejected with `ErrRealmNotAllowed`.
- The deprecated `memory.private_channels` field is accepted for config
  compatibility but ignored. Use `memory.private_channel_exclusions`.

## Logging

`gateway.log_level` controls gateway verbosity. Default is `warn`; supported values are
`debug`, `info`, `warn`, `error` and `fatal`.

## Multiple bot instances

Add another entry under `channel_list` with a unique key and an existing `type`. Each instance has independent credentials, access rules, sessions and runtime state. The dashboard channel page exposes **Add bot**, and non-built-in entries expose **Delete instance**.
