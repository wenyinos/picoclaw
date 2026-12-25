---
id: wecom
title: WeCom (企业微信)
---

# WeCom

PicoClaw exposes WeCom as a single `channel_list.wecom` channel built on the official WeCom AI Bot WebSocket API. Channel-specific fields live under `settings`.
This replaces the legacy `wecom`, `wecom_app`, and `wecom_aibot` split with one unified configuration model.

:::info No Public URL Required
No public webhook callback URL is required. PicoClaw opens an outbound WebSocket connection to WeCom.
:::

## What This Channel Supports

- Direct chat and group chat delivery
- Channel-side streaming replies over WeCom's AI Bot protocol
- Incoming text, voice, image, file, video, and mixed messages
- Outbound text and media replies (`image`, `file`, `voice`, `video`)
- QR-based onboarding via Web UI or CLI
- Shared allowlist and `reasoning_channel_id` routing

---

## Quick Start

### Option 1: Web UI QR Binding (Recommended)

Open the Web UI, navigate to **Channels → WeCom**, and click the QR binding button. Scan the QR code with WeCom and confirm in the app — credentials are saved automatically.

### Option 2: CLI QR Login

Run:

```bash
picoclaw auth wecom
```

The command:
1. Requests a QR code from WeCom and prints it in the terminal
2. Also prints a **QR Code Link** you can open in a browser if the terminal QR is hard to scan
3. Polls for confirmation — after scanning, you must also **confirm the login inside the WeCom app**
4. On success, writes `bot_id` and `secret` into `channel_list.wecom.settings` and saves the config

The default timeout is **5 minutes**. Use `--timeout` to extend it:

```bash
picoclaw auth wecom --timeout 10m
```

:::warning
Scanning the QR code is not enough — you must also tap **Confirm** inside the WeCom app, otherwise the command will time out.
:::

### Option 3: Configure Manually

If you already have a `bot_id` and `secret` from the WeCom AI Bot platform, configure directly:

```json
{
  "channel_list": {
    "wecom": {
      "enabled": true,
      "type": "wecom",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "bot_id": "YOUR_BOT_ID",
        "secret": "YOUR_SECRET",
        "websocket_url": "wss://openws.work.weixin.qq.com",
        "send_thinking_message": true
      }
    }
  }
}
```

---

## Configuration

| Field | Type | Default | Description |
| ----- | ---- | ------- | ----------- |
| `enabled` | bool | `false` | Enable the WeCom channel. |
| `bot_id` | string | — | WeCom AI Bot identifier. Required when enabled. |
| `secret` | string | — | WeCom AI Bot secret. Stored encrypted in `.security.yml`. Required when enabled. |
| `websocket_url` | string | `wss://openws.work.weixin.qq.com` | WeCom WebSocket endpoint. |
| `send_thinking_message` | bool | `true` | Send a `Processing...` message before the streamed reply begins. |
| `allow_from` | array | `[]` | Sender allowlist. Empty means allow all senders. |
| `reasoning_channel_id` | string | `""` | Optional chat ID to route reasoning/thinking output to a separate conversation. |

### Environment Variables

The current WeCom settings read these environment variables. They are intentionally unprefixed because they are supplied by the WeCom runtime; `allow_from` and `reasoning_channel_id` have no environment override:

| Environment Variable | Corresponding Field |
| -------------------- | ------------------- |
| `BOT_ID` | `settings.bot_id` |
| `SECRET` | `settings.secret` |
| `WEBSOCKET_URL` | `settings.websocket_url` |
| `SEND_THINKING_MESSAGE` | `settings.send_thinking_message` |

---

## Runtime Behavior

- PicoClaw maintains an active WeCom turn so streaming replies can continue on the same stream when possible.
- Streaming replies have a maximum duration of **5.5 minutes** and a minimum send interval of **500ms**.
- If streaming is no longer available, replies fall back to active push delivery.
- Chat route associations expire after **30 minutes** of inactivity.
- Incoming media is downloaded into the local media store before being passed to the agent.
- Outbound media is uploaded to WeCom as a temporary file and then sent as a media message.
- WeCom voice messages accept AMR only (2 MB, 60 seconds). TTS MP3 output is sent as a file attachment; no transcoding is performed.
- Native images accept JPEG, PNG and GIF. Other image formats or files above the size limit fall back to a file.
- Duplicate messages are detected and suppressed (ring buffer of last 1000 message IDs).

---

## Migration from Legacy WeCom Config

The three legacy WeCom channel types (`wecom`, `wecom_app`, `wecom_aibot`) have been consolidated into a single `channel_list.wecom` channel. Use the table below to update your configuration:

| Previous config | Migration |
| --------------- | --------- |
| `channels.wecom` (webhook bot) | Replace with `channel_list.wecom` using `settings.bot_id` + `settings.secret`. |
| `channels.wecom_app` | Remove. Use `channel_list.wecom` instead. |
| `channels.wecom_aibot` | Move `bot_id` and `secret` to `channel_list.wecom.settings`. |
| `token`, `encoding_aes_key`, `webhook_url`, `webhook_path` | No longer used. Remove from config. |
| `corp_id`, `corp_secret`, `agent_id` | No longer used. Remove from config. |
| `welcome_message`, `processing_message`, `max_steps` | No longer part of the WeCom channel config. |

---

## Troubleshooting

### QR binding times out

- After scanning the QR code, you must also **confirm the login inside the WeCom app**. Scanning alone is not enough.
- Re-run with a larger `--timeout`: `picoclaw auth wecom --timeout 10m`
- If the QR code in the terminal is hard to scan, use the **QR Code Link** printed below it to open in a browser.

### QR code expired

- The QR code has a limited validity. Re-run `picoclaw auth wecom` to get a fresh one.

### WebSocket connection fails

- Verify `bot_id` and `secret` are correct.
- Confirm the host can reach `wss://openws.work.weixin.qq.com` (outbound WebSocket, no inbound port needed).

### Replies do not arrive

- Check whether `allow_from` is blocking the sender.
- Check that `channel_list.wecom.settings.bot_id` and `channel_list.wecom.settings.secret` are set and non-empty.

## Quoted messages

When a user replies to a message, PicoClaw attaches a one-level quoted-message context to the current turn. Quoted text and author are passed to the model as untrusted reference data; quoted images are downloaded and processed through the normal image limits, while quoted files/audio/video are represented only by kind and filename. Quoted text never participates in command, approval, or question matching.
