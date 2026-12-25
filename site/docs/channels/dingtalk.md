---
id: dingtalk
title: DingTalk (钉钉)
---

# DingTalk

DingTalk is Alibaba's enterprise communication platform, widely used in Chinese workplaces. PicoClaw uses DingTalk's **Stream Mode** SDK, which maintains a persistent WebSocket connection — no public IP or webhook configuration needed.

## Setup

### 1. Create an Internal App

1. Go to [DingTalk Open Platform](https://open.dingtalk.com/)
2. Click **Application Development** → **Enterprise Internal Development** → **Create Application**
3. Fill in the app name and description

### 2. Get Credentials

1. Go to **Credentials & Basic Info** in your app settings
2. Copy the **Client ID** (AppKey) and **Client Secret** (AppSecret)

### 3. Enable Robot Capability

1. Go to **App Features** → **Robot**
2. Enable the robot capability
3. The robot can work in both **group chats** and **private chats**

### 4. Configure Permissions

In **Permissions & Scopes**, ensure the following permissions are granted:

- Receive messages (for receiving user messages)
- Send messages (for sending bot replies)

### 5. Configure PicoClaw

```json
{
  "channel_list": {
    "dingtalk": {
      "enabled": true,
      "type": "dingtalk",
      "allow_from": [],
      "reasoning_channel_id": "",
      "group_trigger": {
        "mention_only": true
      },
      "settings": {
        "client_id": "YOUR_CLIENT_ID",
        "client_secret": "YOUR_CLIENT_SECRET"
      }
    }
  }
}
```

### 6. Run

```bash
picoclaw gateway
```

## Field Reference

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `client_id` | string | Yes | DingTalk app Client ID (AppKey) |
| `client_secret` | string | Yes | DingTalk app Client Secret (AppSecret) |
| `allow_from` | array | No | DingTalk user ID whitelist (empty = allow all) |
| `group_trigger` | object | No | Group chat trigger settings (see [Common Channel Fields](../#common-channel-fields)) |
| `reasoning_channel_id` | string | No | Route reasoning output to a separate chat |

## How It Works

### Stream Mode

DingTalk Stream Mode uses a persistent WebSocket connection maintained by the SDK:

- **No public IP needed** — the SDK connects outbound to DingTalk servers
- **Automatic reconnection** — the SDK handles disconnections and reconnects automatically
- **Real-time delivery** — messages are pushed instantly via the WebSocket channel

### Message Handling

- **Private chats**: Messages are received directly
- **Group chats**: The bot responds when @-mentioned (configurable via `group_trigger`)
- **Session Webhook**: Each incoming message carries a `sessionWebhook` URL for direct replies
- **Max message length**: 20,000 characters per message (longer responses are split into multiple messages by the gateway)

### Mention Handling in Groups

When the bot is @-mentioned in a group chat, PicoClaw automatically strips leading `@mention` tags from the message before passing it to the agent. This ensures the agent receives clean input text without the `@BotName` prefix. The bot uses DingTalk's `IsInAtList` field to reliably detect whether it was mentioned, rather than parsing the text manually.

### Group vs Private Chat

| Feature | Private Chat | Group Chat |
| --- | --- | --- |
| Trigger | Any message | @mention by default |
| Reply | Direct response | Reply via session webhook |
| Context | Per-user session | Per-group session |

## 1.1.0 reply format and menu

- `reply_format`: `card` (default, Markdown) or `text` (plain text only).
- `card_menu`: renders `/menu` as an AI Card when `card_template_id` and `robot_code` are configured; failures fall back to the text menu.

## Quoted messages

Quoted-message context is not yet forwarded to the model for this channel. The current turn contains only the user's reply text; the skipped channel is tracked in `docs/design/im-reply-reference-followup.zh.md`.
