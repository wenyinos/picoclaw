# WeCom App (企业微信自建应用)

The WeCom App channel connects a WeCom self-built application to PicoClaw over
an HTTP callback. It supports text, Markdown fallback, inbound images/files and
outbound media.

## Requirements

- A WeCom self-built application with `corp_id`, `agent_id` and `secret`.
- The callback `Token` and `EncodingAESKey` configured in the WeCom console.
- A public (or reverse-proxied) URL pointing at the gateway HTTP server.

## Configuration

```json
{
  "channel_list": {
    "wecom_app": {
      "enabled": true,
      "type": "wecom_app",
      "allow_from": [],
      "settings": {
        "corp_id": "ww...",
        "agent_id": "1000002",
        "secret": "app-secret",
        "token": "callback-token",
        "encoding_aes_key": "43-character-encoding-aes-key",
        "webhook_path": "/webhook/wecom-app",
        "api_base_url": "https://qyapi.weixin.qq.com",
        "streaming": { "enabled": true },
        "send_thinking_message": true
      }
    }
  }
}
```

Callback URL: `https://<your-host>/webhook/wecom-app`.

## Behavior

- GET verification validates `msg_signature`, decrypts `echostr`, checks the
  decrypted `corp_id` and echoes the plaintext.
- POST callbacks must be encrypted. A plaintext `<Encrypt>`-less body is
  rejected before any dispatch; the server verifies `msg_signature`, rejects
  timestamps outside a 5-minute window, caches nonces/MsgIds to reject replays,
  decrypts with AES-256-CBC, and checks `corp_id`, envelope `ToUserName` and
  `AgentID` against configuration. Only then is the message acknowledged and
  processed; failures return 400/403/409 without side effects.
- Inbound media is downloaded with the app `access_token` and stored in the
  shared media store.
- Long replies are split at 2048 characters. Markdown is attempted first and
  falls back to plain text.
- `send_thinking_message` sends a one-time “thinking” notice; the app API has no
  message-edit endpoint, so streaming is best-effort chunk delivery.

Secrets can also be placed in `.security.yml`; the dashboard never returns them.
