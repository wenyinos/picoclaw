---
id: proactive-delivery
title: Proactive Delivery
sidebar_label: Proactive Delivery
---

# Proactive Delivery

Send text to a stable `bot_id + target_id` pair without platform-specific chat
IDs. Disabled by default.

## 1.3.5 Proactive Care

- **Quiet hours** — configure quiet hours so proactive messages are deferred outside active windows.
- **Commitment proposals & anniversary scans** — detect pending commitments as proposals and scan birthdays/anniversaries for timely outreach.
- **Multi-target private proactive recall** — proactive recall can deliver to multiple configured private targets instead of a single chat.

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

Settings are refreshed when the gateway reloads (and on restart): disabling delivery
rejects new sends with `not-enabled`, `allow_http: false` rejects HTTP requests, and
session mirroring stops without waiting for a restart.

## Targets

Manage targets under **Tools → Proactive Delivery**. A target stores `bot_id`,
a generated `target_id`, `channel`, `chat_id`, optional `chat_type` /
`thread_id`, and `sync_session`. The registry is saved at
`<workspace>/proactive-targets.json` (0600) with a persisted monotonic `generation`
and is mutated under a cross-process lock.

Every lookup, send and list refreshes the registry from disk, so a revocation or
edit committed by the dashboard immediately applies to a running gateway. A stale
instance cannot overwrite newer edits or resurrect a deleted target; missing or
revoked targets fail closed (`unknown-target`).

## Send API

```bash
curl http://127.0.0.1:18790/api/proactive/send \
  -H "Authorization: Bearer $PICOCLAW_GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bot_id":"telegram","target_id":"tgt_0123456789abcdef","text":"hello"}'
```

`outcome` is `sent`, `partial`, `unknown` or `failed`. The API returns HTTP 200
with `ok: true` only for a confirmed `sent`; `partial`/`unknown`/`failed` return
HTTP 502 with the outcome and never report success. Stable error codes include
`not-enabled`, `unknown-bot`, `unknown-target`, `target-not-connected` and
`invalid-request`. Do not retry `unknown` automatically.

## Audience and retries

Heartbeat-driven proactive candidates are evaluated only for an explicitly private
(`direct`/`private`) destination snapshot; group, channel, unknown or empty
destinations fail closed before any model turn or candidate is created. A draft
reaches `sent` only on confirmed delivery; exact `HEARTBEAT_OK` marks it cancelled.
Failed or `unknown` proactive recalls receive at most three retries with a 10-minute
backoff, after which they stop rather than looping forever.

## Session mirroring

1. Enable `mirror_user_input` / `deliver_model_answers`.
2. Mark the target with `sync_session`.
3. In the session run `/delivery bind <bot_id> <target_id>`.

Use `/delivery unbind` to remove it. Do not bind a session to the same chat that
is already replying to it.
