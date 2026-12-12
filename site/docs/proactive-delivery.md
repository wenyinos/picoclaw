---
id: proactive-delivery
title: Proactive Delivery
sidebar_label: Proactive Delivery
---

# Proactive Delivery

Send text to a stable `bot_id + target_id` pair without platform-specific chat
IDs. Disabled by default.

## Enable

```json
{
  "proactive_delivery": {
    "enabled": true,
    "allow_http": true,
    "mirror_user_input": false,
    "deliver_model_answers": false
  }
}
```

Restart or reload the gateway after changing these switches.

## Targets

Manage targets under **Tools → Proactive Delivery**. A target stores `bot_id`,
a generated `target_id`, `channel`, `chat_id`, optional `chat_type` /
`thread_id`, and `sync_session`. The registry is saved at
`<workspace>/proactive-targets.json` (0600).

## Send API

```bash
curl http://127.0.0.1:18790/api/proactive/send \
  -H "Authorization: Bearer $PICOCLAW_GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bot_id":"telegram","target_id":"tgt_0123456789abcdef","text":"hello"}'
```

`outcome` is `sent`, `failed` or `unknown`. Do not retry `unknown`
automatically.

## Session mirroring

1. Enable `mirror_user_input` / `deliver_model_answers`.
2. Mark the target with `sync_session`.
3. In the session run `/delivery bind <bot_id> <target_id>`.

Use `/delivery unbind` to remove it. Do not bind a session to the same chat that
is already replying to it.
