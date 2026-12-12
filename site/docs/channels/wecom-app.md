---
id: wecom-app
title: WeCom App
sidebar_label: WeCom App
---

# WeCom App (企业微信自建应用)

Connect a WeCom self-built application over an HTTP callback. The channel
supports text, Markdown fallback, inbound images/files and outbound media.

## Configuration

```json
{
  "channel_list": {
    "wecom_app": {
      "enabled": true,
      "type": "wecom_app",
      "settings": {
        "corp_id": "ww...",
        "agent_id": "1000002",
        "secret": "app-secret",
        "token": "callback-token",
        "encoding_aes_key": "43-character-key",
        "webhook_path": "/webhook/wecom-app",
        "api_base_url": "https://qyapi.weixin.qq.com",
        "send_thinking_message": true
      }
    }
  }
}
```

Callback URL: `https://<your-host>/webhook/wecom-app`.

## Behavior

- GET verification validates the signature and decrypts `echostr`.
- POST payloads are decrypted with AES-256-CBC, checked against `corp_id`, and
  acknowledged with `success` before processing.
- Long replies split at 2048 characters; Markdown falls back to text.
- Media is downloaded/uploaded through the WeCom media API.
- The app API has no message-edit endpoint, so “streaming” is best-effort chunk
  delivery.
