> Back to [README](../../README.md)

# QQ

PicoClaw provides QQ group and C2C (private) chat support through the official
[QQ Open Platform](https://q.qq.com/) Bot API v2. QQ channels (Guild) are not part of
this integration.

The Launcher QQ settings page exposes these fields; manual JSON editing is optional.

## Configuration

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

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `app_id` | string | — | QQ bot AppID |
| `app_secret` | string | — | QQ bot AppSecret |
| `send_markdown` | bool | `false` | Send Markdown messages instead of plain text |
| `menu_keyboard` | bool | `false` | Answer `/menu` with a native QQ keyboard (button clicks run the listed commands). |
| `receive_all_group_messages` | bool | `false` | Receive `GROUP_MESSAGE_CREATE` for every group message; enable “receive all messages” on the QQ platform first |
| `notify_group_events` | bool | `false` | Send group/friend lifecycle notifications to the chat; does not trigger memory extraction |
| `allowed_groups` | array | `[]` | Optional QQ group OpenID allowlist; empty allows every group. Messages and cron jobs from other groups are ignored |
| `transport` | string | `websocket` | `websocket` or `webhook` |
| `webhook_path` | string | `/webhook/qq` | Shared-gateway path used in webhook mode |
| `max_message_length` | int | `2000` | Split outbound messages longer than this |
| `max_base64_file_size_mib` | int | `0` | Maximum local media size sent as base64; `0` uses the platform limit |

Common channel fields (`enabled`, `type`, `allow_from`, `group_trigger`,
`reasoning_channel_id`) stay on the channel entry, not inside `settings`.

## Setup

### Quick setup

1. Open [QQ Bot Quick Create](https://q.qq.com/qqbot/openclaw/index.html) and log in by
   scanning the QR code.
2. Copy the **App ID** and **App Secret**.
3. Fill them into the configuration above.
4. Run `picoclaw gateway`.

The App Secret is shown once. Bots created through the quick entry are for personal use
and do not support group chats; create or configure a bot on the
[QQ Open Platform](https://q.qq.com/) for group support.

### Manual setup

1. Register as a developer on the [QQ Open Platform](https://q.qq.com/).
2. Create a bot and obtain its AppID/AppSecret.
3. During development, enable sandbox mode and add test users/groups.
4. Start the gateway and chat with the bot.

## Capabilities

| Capability | Notes |
| --- | --- |
| C2C messages | Text, Markdown, media, typing indicator, passive replies |
| Group @ messages | `GROUP_AT_MESSAGE_CREATE` |
| Group full messages | `GROUP_MESSAGE_CREATE`, disabled by default; needs the platform permission |
| Media | Image, video, voice and file upload; inbound attachment download |
| Buttons / keyboards | Send via `QQChannel.SendStructured`; callbacks arrive as `INTERACTION_CREATE` |
| Recall | `QQChannel.RecallMessage` for group and C2C |
| Markdown templates | `dto.Markdown` with `custom_template_id` and `params` |
| Message references | `dto.MessageReference` |
| Lifecycle events | Bot added/removed, member add/remove, join request, friend events, C2C/group message receive switches |
| Webhook mode | Optional HTTP callbacks with Ed25519 validation; WebSocket remains the default |

## Voice replies

QQ voice is opt-in per channel. Configure a provider on the dashboard **Voice** page, then set
`voice_enabled: true` on the QQ channel. Every channel defaults to `false`.

`send_tts` generates a non-streaming MP3. QQ sends audio up to 60 seconds as a native voice
message; longer or unparseable audio is uploaded as a file. Enabling voice does not convert
every assistant reply automatically.

Since 1.1.2, PicoClaw no longer transcodes TTS to SILK; it uploads the original MP3 as a QQ
`file_type=3` voice message and falls back to a file if the platform rejects it. The legacy
`voice_silk_enabled` / `voice_max_seconds` settings are ignored.

Inbound voice messages use the platform-provided `asr_refer_text` only. If the field is
missing or empty, PicoClaw replies “没听清，再说一遍” and does not download SILK/WAV or run
local ASR.

`allowed_groups` is an optional group OpenID allowlist. Empty allows every group;
when set, group messages, interactions, and cron jobs created from other groups are
rejected. Session-scoped IDs such as `group:<openid>` are normalized to the bare
`group_openid` before they are persisted or sent.

## Group trigger behavior

- AT messages always count as a mention.
- Full group messages follow `group_trigger`:
  - `mention_only: true` ignores messages that do not mention the bot.
  - `prefixes` responds only to matching prefixes.
  - With no trigger configured, the bot responds to every message. Use a trigger when
    enabling `receive_all_group_messages`.

## Transport

Since 0.9.20 the connection is owned by GoQQBot v0.3.0 (MIT): access-token
acquisition/refresh and WebSocket reconnects are built in, replacing botgo v0.2.1's
stale-session resume and token-refresh chain. Message construction, voice, ASR,
buttons, recall, webhook mode and cron sending are unchanged.

Deployment verification (2026-12-07, read-only): the 10-hour window after deploying
0.9.20 had zero `4004 Authentication fail` / `9005 invalid session` / botgo errors
(pre-deploy 12-06: 4004×19, 9005×42), and the QQ API TCP connections stayed
established.

## Webhook mode

Set `transport: "webhook"` and configure the callback URL on the QQ platform. The
shared gateway HTTP server must be running; QQ only allows callback ports 80, 443, 8080
and 8443. The handler implements the `op=13` Ed25519 callback validation and checks
`X-Bot-Appid` and requires valid `X-Signature-Ed25519` headers before dispatching events.
WebSocket and webhook modes are mutually exclusive.

## Not supported

QQ channels (Guild), channel/role/permission management, group management write APIs,
group/C2C reactions and message history are not integrated.

## Quoted messages

When a user replies to a message, PicoClaw attaches a one-level quoted-message context to the current turn. The quoted text and author are passed to the model as untrusted reference data; quoted images are downloaded into the workspace media cache and processed through the normal image limits, while quoted files/audio/video are represented only by kind and filename. Quoted text never participates in command, approval, or question matching.
