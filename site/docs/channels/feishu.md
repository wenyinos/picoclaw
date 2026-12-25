---
id: feishu
title: Feishu / Lark (飞书)
---

# Feishu / Lark

Feishu (international version: Lark) is ByteDance's enterprise collaboration platform. PicoClaw integrates with it through event-driven WebSocket, supporting both Chinese and global markets.

## Setup

### 1. Create a Feishu App

1. Go to [Feishu Open Platform](https://open.feishu.cn/) (or [Lark Developer](https://open.larksuite.com/) for international)
2. Click **Create Custom App** → choose **Enterprise Self-built Application**
3. Fill in the app name and description
4. Note down your **App ID** (starts with `cli_`) and **App Secret** from the **Credentials & Basic Info** page

### 2. Configure Permissions

In **Permissions & Scopes**, add the following bot permissions:

| Permission | Description |
| --- | --- |
| `im:message` | Access messages |
| `im:message:send_v2` | Send messages as the bot |
| `im:resource` | Access message resources (images, files) |
| `im:chat` | Access chat info |
| `im:message.reactions:write` | Write message reactions |

### 3. Configure Event Subscriptions

Go to **Event Subscriptions** settings:

1. **Choose connection mode**: Select **WebSocket Mode** (recommended — no public IP needed)
   - Alternative: HTTP callback mode (requires a public-facing URL)
2. Subscribe to the following event:
   - `im.message.receive_v1` — Receive messages

### 4. Set Up Encryption (Recommended for Production)

In the **Event Subscriptions** page:

1. Click **Encrypt Key** → Generate or set a custom key
2. Click **Verification Token** → Generate or set a custom token
3. Copy both values to your PicoClaw config

:::tip
For development/testing, you can leave `encrypt_key` and `verification_token` empty. For production, enabling encryption is strongly recommended.
:::

### 5. Configure PicoClaw

```json
{
  "channel_list": {
    "feishu": {
      "enabled": true,
      "type": "feishu",
      "allow_from": [],
      "reasoning_channel_id": "",
      "group_trigger": {
        "mention_only": true
      },
      "placeholder": {
        "enabled": true,
        "text": "Thinking..."
      },
      "settings": {
        "app_id": "cli_xxx",
        "app_secret": "YOUR_APP_SECRET",
        "encrypt_key": "YOUR_ENCRYPT_KEY",
        "verification_token": "YOUR_VERIFICATION_TOKEN",
        "random_reaction_emoji": []
      }
    }
  }
}
```

### 6. Publish the App

1. Go to **Version Management & Release**
2. Create a new version and submit for review
3. Set **Availability** to define which users/departments can use the bot
4. After approval, the bot will be available in Feishu chats

### 7. Run

```bash
picoclaw gateway
```

## Field Reference

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `app_id` | string | Yes | Feishu App ID (starts with `cli_`) |
| `app_secret` | string | Yes | Feishu App Secret |
| `is_lark` | bool | No | Use the international Lark service instead of Feishu |
| `encrypt_key` | string | No | Event callback encryption key |
| `verification_token` | string | No | Event verification token |
| `allow_from` | array | No | User open ID whitelist (empty = allow all) |
| `group_trigger` | object | No | Group chat trigger settings (see [Common Channel Fields](../#common-channel-fields)) |
| `placeholder` | object | No | Placeholder message config (`enabled`, `text`) |
| `random_reaction_emoji` | array | No | Custom emoji list for message reactions (empty = default "Pin") |
| `reasoning_channel_id` | string | No | Route reasoning output to a separate chat |

### Placeholder

When enabled, PicoClaw sends a placeholder message (e.g., "Thinking...") immediately when a user message is received, then replaces it with the actual response once the agent finishes processing.

```json
"placeholder": {
  "enabled": true,
  "text": "Thinking..."
}
```

### Custom Reaction Emoji

PicoClaw reacts to user messages with an emoji to acknowledge receipt. You can customize the emoji list:

```json
"random_reaction_emoji": ["THUMBSUP", "HEART", "SMILE"]
```

Leave empty to use the default "Pin" emoji. See the [Feishu Emoji List](https://open.larkoffice.com/document/server-docs/im-v1/message-reaction/emojis-introduce) for available emojis.

:::note
Empty or whitespace-only entries in the `random_reaction_emoji` list are automatically filtered out. For example, `["", "Pin"]` is treated the same as `["Pin"]`. If the list contains no valid entries after filtering, the default "Pin" emoji is used.
:::

## How It Works

- PicoClaw uses the Lark SDK with **WebSocket mode** for event handling. The SDK does not support 32-bit platforms.
- Messages are received via the `im.message.receive_v1` event subscription
- Responses are sent as **Interactive Card JSON 2.0** format with Markdown support
- In group chats, the bot detects @mentions via the bot's `open_id`

### Reply context enrichment

When a user **replies** to an earlier message (including bot messages, cards, and file/image messages), PicoClaw automatically fetches the original message and prepends a short context block before the user's text. This gives the agent the conversational thread it needs to make sense of short replies like "yes do it" or "send that to bob".

- The original message is looked up via the Feishu API and cached for 30 seconds (`messageCacheTTL`)
- The injected context is capped at **600 characters** (`maxReplyContextLen`)
- Card and file replies are also enriched, not just plain text
- The lookup is bounded by a 5-second timeout — if it fails, the message is processed without enrichment

This is automatic and has no configuration knobs.

## Streaming display

`step_push_mode` selects how task progress is rendered:

| Value | Behavior |
| --- | --- |
| `card` (default) | Sends one interactive card and patches it while the answer streams. |
| `live` | Opens a native Feishu thinking-process (COT) message and appends RUN/TEXT/REASONING events. If COT creation fails, PicoClaw falls back to the card path. |
| `messages` | Disables streaming; only the final answer is sent. |

`streaming.enabled` must be true for `card`/`live`. `reply_in_thread` sends group replies in a thread, and `card_menu` enables the interactive `/menu` card.

## 1.1.0 topics and command panel

- `auto_topic_on_mention` opens a thread when a group message mentions the bot and treats later messages in that thread as mentions.
- `native_command_panel` wires `/menu` card buttons to command callbacks; only the menu command whitelist is accepted.
- `assistant_center_card` sends the command menu card after `/new`.
- With the channel-level `voice_enabled` switch on, transcribed voice input asks the model to answer through `send_tts`; if TTS is unavailable it falls back to text.

## Quoted messages

When a user replies to a message, PicoClaw attaches a one-level quoted-message context to the current turn. Quoted text and author are passed to the model as untrusted reference data; quoted images are downloaded and processed through the normal image limits, while quoted files/audio/video are represented only by kind and filename. Quoted text never participates in command, approval, or question matching.
