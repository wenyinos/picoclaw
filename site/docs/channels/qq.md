---
id: qq
title: QQ
---

# QQ

PicoClaw supports QQ group and C2C (private) chat through the official [QQ Open Platform](https://q.qq.com/) Bot API v2. WebSocket is the default transport; an optional webhook mode is also available. QQ channels (Guild) are not part of this integration.

## Setup

### 1. Create a Bot Application

1. Go to [QQ Open Platform](https://q.qq.com/#) and register/log in
2. Click **Create Application** → select **Bot**
3. Fill in the application info and submit for review

### 2. Get Credentials

1. After the application is approved, go to the application dashboard
2. Copy the **AppID** and **AppSecret** from the credentials page

### 3. Configure Sandbox Mode

:::info
Newly created bots default to **sandbox mode**. You must add test users and groups to the sandbox before they can interact with the bot.
:::

1. In the application dashboard, go to **Sandbox Configuration**
2. Add your test QQ users to the sandbox
3. Add test groups to the sandbox
4. The bot will only respond to users and groups in the sandbox until it passes review

### 4. Configure PicoClaw

```json
{
  "channel_list": {
    "qq": {
      "enabled": true,
      "type": "qq",
      "allow_from": [],
      "reasoning_channel_id": "",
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

### 5. Run

```bash
picoclaw gateway
```

The Launcher QQ settings page exposes all fields below; manual JSON editing is optional.

## Field Reference

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `app_id` | string | Yes | QQ bot AppID |
| `app_secret` | string | Yes | QQ bot AppSecret |
| `allow_from` | array | No | QQ user ID whitelist (empty = allow all) |
| `group_trigger` | object | No | Group chat trigger settings (see [Common Channel Fields](../#common-channel-fields)) |
| `reasoning_channel_id` | string | No | Route reasoning output to a separate chat |
| `send_markdown` | bool | No | Send Markdown instead of plain text |
| `receive_all_group_messages` | bool | No | Receive every group message (`GROUP_MESSAGE_CREATE`); requires the platform permission |
| `notify_group_events` | bool | No | Send group/friend lifecycle notices to the chat |
| `allowed_groups` | array | No | Optional QQ group OpenID allowlist; empty allows every group. Messages and cron jobs from other groups are ignored |
| `transport` | string | No | `websocket` (default) or `webhook` |
| `webhook_path` | string | No | Shared-gateway path for webhook mode (default `/webhook/qq`) |

## How It Works

### Message Types

PicoClaw handles these QQ bot message types:

| Type | Scenario | Trigger |
| --- | --- | --- |
| **C2C** | Private chat (1:1 DM) | Any message from the user |
| **GroupAT** | Group chat | User @mentions the bot |
| **Group full** | Group chat | Every message, when `receive_all_group_messages=true`; follows `group_trigger` |
| **Interaction** | Group/C2C | Button, quick menu or message feedback callback |

### Key Behaviors

- **Group allowlist**: `allowed_groups` is an optional group OpenID allowlist. Empty allows every group; messages, interactions, and cron jobs from other groups are rejected. Session-scoped IDs such as `group:<openid>` are normalized to the bare `group_openid` before persistence and delivery.
- **Group chats default to @mention**: AT events always count as a mention. Full group messages follow `group_trigger`; with no trigger configured, the bot responds to every message.
- **Message deduplication**: PicoClaw tracks processed message IDs to prevent duplicate processing
- **Token auto-refresh**: The bot SDK automatically manages access token renewal
- **WebSocket mode**: Uses the QQ Bot SDK's WebSocket connection for real-time message delivery
- **Passive replies**: Replies reuse the inbound `msg_id` (or interaction `event_id`) with `msg_seq`

### Sandbox vs Production

| | Sandbox | Production |
| --- | --- | --- |
| Access | Only sandbox-registered users/groups | All users |
| Activation | Default for new bots | After review approval |
| Purpose | Development and testing | Live deployment |

## Message actions and interactions

`QQChannel` exposes QQ-native operations in addition to the generic channel interface:

| Operation | Method | Notes |
| --- | --- | --- |
| Recall a message | `RecallMessage(ctx, chatID, messageID)` | Routes to group or C2C recall |
| Send a keyboard | `SendStructured` with `Keyboard` | Template ID or custom rows |
| Send a Markdown template | `SendStructured` with `Markdown` | `custom_template_id` + `params` |
| Quote a message | `SendStructured` with `Reference` | `message_reference` |
| Send Ark/Embed | `SendStructured` with `Ark` / `Embed` | Platform capability required |

Button and quick-menu callbacks arrive as `INTERACTION_CREATE`. Type 11 (inline
keyboard) and type 12 (quick menu) are acknowledged with `PUT /interactions/{id}`;
their `button_data` or `feature_id` enters the agent as normal user input. Type 13
(message feedback) is logged without a reply. Interaction callbacks still pass through
`allow_from` and group-trigger checks.

## Lifecycle events

With `notify_group_events=true`, PicoClaw sends best-effort notices for:

- bot added to / removed from a group;
- group member joined / left;
- group join request;
- C2C and group message receiving enabled / disabled;
- friend added / removed.

Notifications are active messages, not passive replies. They do not enter long-term
memory extraction. `GROUP_DEL_ROBOT` is log-only because the bot has already left.

## Voice replies

Voice is disabled for every channel by default. Configure MiMo, Qwen-Audio-TTS or Voice Studio on the
dashboard **Voice** page, then enable **Allow voice replies** on the QQ channel page.

`send_tts` produces non-streaming MP3. Audio up to 60 seconds is sent as a QQ voice
message; longer or unparseable files fall back to a file attachment. Since 1.1.2 the
original MP3 (validated for full MP3 structure, not just a magic prefix) is uploaded
directly as a QQ `file_type=3` voice message; if the platform rejects it, the file is
sent instead. Legacy SILK settings (`voice_silk_enabled`, `voice_max_seconds`) are
accepted for config compatibility and ignored; no SILK conversion path exists.
Enabling voice does not automatically turn every assistant reply into audio.

Inbound voice uses only the platform-provided `asr_refer_text`. If it is missing or empty,
PicoClaw replies “没听清，再说一遍” without downloading SILK/WAV or running local ASR.

## Webhook mode

Set `transport: "webhook"` and configure the callback URL on the QQ Open Platform. The
shared gateway HTTP server must be running; QQ only allows callback ports 80, 443, 8080
and 8443. The handler:

1. answers the `op=13` validation using the AppSecret-derived Ed25519 key;
2. checks `X-Bot-Appid` and requires a valid `X-Signature-Ed25519` signature;
3. acknowledges the event before dispatch.

WebSocket and webhook modes are mutually exclusive.

## Not supported

QQ channels (Guild), channel/role/permission management, group management write APIs,
group/C2C reactions and message history are not integrated.

## Native menu

Set `menu_keyboard: true` in the QQ channel settings to answer `/menu` with a native QQ keyboard. Buttons send their command text back through the interaction callback, so normal command permissions still apply.

## Quoted messages

When a user replies to a message, PicoClaw attaches a one-level quoted-message context to the current turn. Quoted text and author are passed to the model as untrusted reference data; quoted images are downloaded and processed through the normal image limits, while quoted files/audio/video are represented only by kind and filename. Quoted text never participates in command, approval, or question matching.
