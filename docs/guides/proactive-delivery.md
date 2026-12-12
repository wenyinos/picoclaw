# Proactive Delivery

Proactive delivery lets an external caller send text to a stable
`bot_id + target_id` pair without knowing platform-specific chat IDs. It is
disabled by default.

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

- `enabled` creates the target registry and registers each running channel as a
  bot.
- `allow_http` exposes `POST /api/proactive/send` on the gateway HTTP server.
- `mirror_user_input` / `deliver_model_answers` enable optional session
  mirroring (see below).

Restart or reload the gateway after changing these switches.

## Targets

Open **Tools → Proactive Delivery** in the dashboard to add, delete and test
targets. A target stores:

| Field | Meaning |
| --- | --- |
| `bot_id` | Channel instance name (for example `telegram`) |
| `target_id` | Stable alias generated as `tgt_<hex>`; never changes |
| `channel` | Channel instance used for delivery |
| `chat_id` | Platform chat/user/group ID |
| `chat_type` | `direct`, `group` or `channel` |
| `thread_id` | Optional topic/thread |
| `sync_session` | Opt this target into session mirroring |

Targets are persisted at `<workspace>/proactive-targets.json` (0600).

## Send API

```bash
curl -sS http://127.0.0.1:18790/api/proactive/send \
  -H "Authorization: Bearer $PICOCLAW_GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bot_id":"telegram","target_id":"tgt_0123456789abcdef","text":"hello","format":"plain"}'
```

The gateway token is written to the PID file (`.picoclaw.pid`) for the running
gateway. `format` is `plain` or `markdown`; markdown is downgraded to text on
channels that do not support it. The response reports
`outcome=sent|failed|unknown`; `unknown` means the platform may have delivered
the message and callers must not blindly retry.

The dashboard also exposes `/api/proactive/targets` and
`/api/proactive/settings`; the dashboard proxies test sends to the live gateway.

## Session mirroring

Session mirroring is opt-in per target and per global switch:

1. Enable `mirror_user_input` and/or `deliver_model_answers`.
2. Mark the target with `sync_session` in the dashboard.
3. In the session you want to mirror, run:

```text
/delivery bind <bot_id> <target_id>
```

Remove it with `/delivery unbind`.

While bound, user text (except commands) and final answers are mirrored to the
target. Do not bind a session to a chat that is already replying to that session;
that would duplicate messages. Group targets are not supported for mirroring.

## Limitations

- Delivery is at-least-once in failure/restart scenarios; do not retry an
  `unknown` outcome automatically.
- Platform permissions and quotas still apply.
- The HTTP API is only available on the gateway process, not the launcher.
