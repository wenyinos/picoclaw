> Back to [README](../../README.md)

# Feishu

Feishu (international name: Lark) is an enterprise collaboration platform by ByteDance. It supports both Chinese and global markets through event-driven WebSocket connections.

## Configuration

```json
{
  "channel_list": {
    "feishu": {
      "enabled": true,
      "type": "feishu",
      "app_id": "cli_xxx",
      "app_secret": "xxx",
      "encrypt_key": "",
      "verification_token": "",
      "allow_from": []
    }
  }
}
```

| Field                 | Type   | Required | Description                                                        |
| --------------------- | ------ | -------- | ------------------------------------------------------------------ |
| enabled               | bool   | Yes      | Whether to enable the Feishu channel                               |
| app_id                | string | Yes      | App ID of the Feishu application (starts with `cli_`)              |
| app_secret            | string | Yes      | App Secret of the Feishu application                               |
| encrypt_key           | string | No       | Encryption key for event callbacks                                 |
| verification_token    | string | No       | Token used for Webhook event verification                          |
| allow_from            | array  | No       | Allowlist of user IDs; empty means all users are allowed           |
| random_reaction_emoji | array  | No       | List of random reaction emojis; empty uses the default "Pin"       |

## Setup

1. Go to the [Feishu Open Platform](https://open.feishu.cn/) and create an application
2. Enable the **Bot** capability in the application settings
3. Create a version and publish the application (configuration takes effect only after publishing)
4. Obtain the **App ID** (starts with `cli_`) and **App Secret**
5. Fill in the App ID and App Secret in the PicoClaw configuration file
6. Run `picoclaw gateway` to start the service
7. Search for the bot name in Feishu and start a conversation

> PicoClaw connects to Feishu using WebSocket/SDK mode — no public callback address or Webhook URL is required.
>
> `encrypt_key` and `verification_token` are optional; enabling event encryption is recommended for production environments.
>
> For custom emoji references, see: [Feishu Emoji List](https://open.larkoffice.com/document/server-docs/im-v1/message-reaction/emojis-introduce)

## Platform Limitations

> ⚠️ **Feishu channel does not support 32-bit devices.** The Feishu SDK only provides 64-bit builds. Devices running armv6, armv7, mipsle, or other 32-bit architectures cannot use the Feishu channel. For messaging on 32-bit devices, use Telegram, Discord, or OneBot instead.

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
