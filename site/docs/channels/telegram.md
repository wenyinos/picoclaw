---
id: telegram
title: Telegram
---

# Telegram

Telegram is the **recommended** channel. It's easy to set up and supports voice transcription.

## Setup

### 1. Create a Bot

- Open Telegram and search for `@BotFather`
- Send `/newbot`, follow the prompts
- Copy the bot token

### 2. Get Your User ID

- Message `@userinfobot` on Telegram
- Copy your User ID

### 3. Configure

```json
{
  "channel_list": {
    "telegram": {
      "enabled": true,
      "type": "telegram",
      "allow_from": [
        "YOUR_USER_ID"
      ],
      "settings": {
        "token": "YOUR_BOT_TOKEN",
        "use_rich_messages": false
      }
    }
  }
}
```

| Field | Type | Description |
| --- | --- | --- |
| `enabled` | bool | Enable/disable the channel |
| `token` | string | Bot token from @BotFather |
| `base_url` | string | Custom Telegram Bot API server URL (optional) |
| `proxy` | string | HTTP/SOCKS proxy URL (optional, also reads `HTTP_PROXY` env) |
| `allow_from` | array | List of allowed user IDs (empty = allow all) |
| `reasoning_channel_id` | string | Route reasoning output to a separate chat |
| `group_trigger` | object | Group chat trigger settings (`mention_only`, `prefixes`) |
| `use_markdown_v2` | bool | Use Telegram MarkdownV2 formatting |
| `use_rich_messages` | bool | Use Bot API rich messages for final replies when supported (default `false`) |
| `media_group_delay_ms` | int | Delay before sending an album (default `500`) |
| `streaming` | object | Stream partial replies (`enabled`) |

### 4. Run

```bash
picoclaw gateway
```

## Voice Transcription

Telegram voice messages can be transcribed by any model referenced through
`voice.model_name`. Groq Whisper remains the fallback when no voice model is set and a
Groq API key is available:

```json
{
  "model_list": [
    {
      "model_name": "whisper",
      "provider": "groq",
      "model": "whisper-large-v3",
      "api_keys": [
        "gsk_..."
      ]
    }
  ],
  "voice": {
    "model_name": "whisper"
  }
}
```

Get a free Groq API key at [console.groq.com](https://console.groq.com).

## Voice and rich messages

`send_tts` MP3 output is uploaded directly through Telegram's `SendVoice` method and
appears as a native voice note. No audio transcoding is performed. Ordinary audio
files remain audio attachments.

Enable **Rich Messages** on the channel page to use Telegram Bot API rich messages for
final replies. The channel sends the model's Markdown directly and falls back to a
standard `sendMessage` when the API or client rejects it. Streaming uses rich message
drafts with the same fallback.

## Troubleshooting

**"Conflict: terminated by other getUpdates"**: Only one `picoclaw gateway` can run at a time. Stop any other instances.

**Proxy**: If Telegram is blocked in your region, use the `proxy` field:

```json
{
  "channel_list": {
    "telegram": {
      "type": "telegram",
      "settings": {
        "proxy": "socks5://127.0.0.1:1080"
      }
    }
  }
}
```

## Bot Commands

The Telegram channel registers these built-in bot commands:

| Command | Description |
| --- | --- |
| `/start` | Greeting message |
| `/help` | Show help text |
| `/show [model\|channel]` | Show current configuration |
| `/list [models\|channels]` | List available options |

## Quoted Reply Support

When a user replies to a message in Telegram (using the built-in "Reply" feature), PicoClaw automatically includes the quoted message as context for the agent. This works for both user messages and the bot's own previous responses:

- **Text**: The quoted message text is prepended to the user's new message as `[quoted user/assistant message from author]: ...`
- **Media**: If the quoted message contains voice or audio, those files are also downloaded and included in the agent's input
- **Role detection**: The bot distinguishes whether the quoted message was from a user, the bot itself (assistant), or another bot

This allows the agent to understand conversational context even when messages are not sent consecutively.

## Media Support

The bot handles photos, audio files, documents, and voice messages. Voice messages are transcribed if a Whisper model is configured (see [Voice Transcription](#voice-transcription)).

## Access control in 1.1.0

`settings.dm_allow_from`, `settings.group_allow_from` and `settings.command_allow_from` scope direct messages, group messages and command execution separately. Empty values fall back to the channel-level `allow_from`; an empty command list adds no restriction. The bot menu and fixed command text follow `agents.defaults.bot_language`.

## Quoted messages

When a user replies to a message, PicoClaw attaches a one-level quoted-message context to the current turn. Quoted text and author are passed to the model as untrusted reference data; quoted images are downloaded and processed through the normal image limits, while quoted files/audio/video are represented only by kind and filename. Quoted text never participates in command, approval, or question matching.
