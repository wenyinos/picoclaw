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

- GET verification validates the signature, decrypts `echostr` and checks `corp_id`.
- POST only accepts encrypted callbacks: plaintext envelopes are rejected with 400. Every callback must have `msg_signature`, `timestamp` and `nonce`; the timestamp must be within 5 minutes, nonce and `MsgId` replay are rejected (409), the signature is verified, the payload is decrypted with AES-256-CBC, and `CorpID`/`AgentID` (envelope and decrypted message) are checked before acknowledging `success` and dispatching. Failed verification never triggers thinking, media download or agent dispatch.
- Long replies split at 2048 characters; Markdown falls back to text.
- Media is downloaded/uploaded through the WeCom media API.
- The app API has no message-edit endpoint, so “streaming” is best-effort chunk
  delivery.
