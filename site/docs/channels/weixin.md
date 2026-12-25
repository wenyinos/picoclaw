---
id: weixin
title: WeChat 
---


# 💬 Weixin (WeChat Personal) Channel

PicoClaw supports connecting to your personal WeChat account using the official Tencent iLink API.



## 🚀 Quick Onboarding

The easiest way to set up the Weixin channel is using the interactive onboarding command:

```bash
picoclaw auth weixin
```

## 🖥️ Web Management Interface (WebUI)

PicoClaw provides a modern Web Management Interface where you can obtain the QR code with one click.

![WebUI WeChat Connection Interface](/img/channels/webui_weixin.png)


This command will:
1. Request a QR code from the iLink API and display it in your terminal.
2. Wait for you to scan the QR code with your WeChat mobile app.
3. Upon approval, automatically save the generated access token to your `~/.picoclaw/config.json`.

After onboarding, you can start the gateway:

```bash
picoclaw gateway
```

---

## ⚙️ Configuration

You can also manually configure the filter rules in `config.json` under the `channels.weixin` section.

```json
{
  "channel_list": {
    "weixin": {
      "enabled": true,
      "type": "weixin",
      "allow_from": [
        "user_id_1",
        "user_id_2"
      ],
      "settings": {
        "token": "YOUR_WEIXIN_TOKEN",
        "proxy": ""
      }
    }
  }
}
```

### Configuration Fields

| Field | Description |
|---|---|
| `enabled` | Set to `true` to enable the channel at startup. |
| `token` | The authentication token obtained via QR login. Stored in `.security.yml`, not plain text in `config.json`. |
| `account_id` | Optional account identifier. |
| `base_url` | iLink API base URL (default `https://ilinkai.weixin.qq.com/`). |
| `cdn_base_url` | Media CDN base URL (default `https://novac2c.cdn.weixin.qq.com/c2c`). |
| `allow_from` | (Optional) List of WeChat User IDs permitted to interact with the bot. If empty, anyone who can send messages to the connected account can trigger the bot. |
| `proxy` | (Optional) HTTP proxy address (e.g. `http://localhost:7890`) for environments where connection to `ilinkai.weixin.qq.com` is restricted. |

## Session Persistence

PicoClaw automatically persists WeChat context tokens to disk, so conversation sessions survive across restarts. Each inbound message carries a `context_token` that links replies to the correct conversation; these tokens are saved to `~/.picoclaw/channels/weixin/context-tokens/` and restored when the gateway starts. This means you can restart PicoClaw without losing the ability to reply to ongoing conversations.

## Voice replies

Weixin (WeChat personal) is a voice-capable channel. Configure MiMo, Qwen-Audio-TTS or Voice Studio on the dashboard **Voice** page, enable **Allow voice replies** on the Weixin channel page, and let the model call `send_tts`.

iLink silently drops bot-direction `voice_item` messages (API returns 0, no client bubble), so Weixin does not support bot voice bubbles. Since 1.1.2, `send_tts` MP3 is sent as a complete file attachment the user can download and play; legacy `voice_silk_enabled` / `voice_max_seconds` settings are ignored.

## ⚠️ Important Notes

- **One Account Only**: The iLink token binds to a single session. Starting a new interaction generally invalidates older tokens if another device authorizes.
- **Message Rate Limits**: To avoid getting your account restricted by WeChat anti-spam systems, avoid loop triggers or high-frequency broadcasts.

## Quoted messages

When a user replies to a message, PicoClaw attaches a one-level quoted-message context to the current turn. Quoted text and author are passed to the model as untrusted reference data; quoted images are downloaded and processed through the normal image limits, while quoted files/audio/video are represented only by kind and filename. Quoted text never participates in command, approval, or question matching.
