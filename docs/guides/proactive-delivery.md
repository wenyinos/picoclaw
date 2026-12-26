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

Reload applies these switches atomically: the running service, its HTTP gate and
session-sync gate are updated together, and a disabled service rejects new
sends without waiting for a restart.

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

Targets are persisted at `<workspace>/proactive-targets.json` (0600). The file
carries a monotonic generation and writes take a cross-process lock. Every read
refreshes from disk, so a target added, changed or deleted by the dashboard or
another process takes effect immediately; a concurrent writer cannot resurrect a
deleted target. A newer unsupported registry version is rejected rather than
silently downgraded.

## Send API

```bash
curl -sS http://127.0.0.1:18790/api/proactive/send \
  -H "Authorization: Bearer $PICOCLAW_GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bot_id":"telegram","target_id":"tgt_0123456789abcdef","text":"hello","format":"plain"}'
```

The gateway token is written to the PID file (`.picoclaw.pid`) for the running
gateway. `format` is `plain` or `markdown`; markdown is downgraded to text on
channels that do not support it. A successful response is HTTP 200 with
`outcome=sent`. Delivery is reported as `sent`, `partial`, `failed` or
`unknown`; only `sent` returns 200/`ok:true`, while any other outcome returns
HTTP 502 with the actual `outcome`. `unknown` means the platform may have
delivered the message and callers must not blindly retry.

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
Disabling the global switch or the target removes the effective binding
immediately; a mirror send that is no longer authorized is not retried.

## Heartbeat guardrails

Heartbeat delivery is private/direct only. PicoClaw takes the last channel,
chat ID and chat type from one state snapshot; an empty or unknown chat type, a
group/channel destination, or an internal channel is skipped before any model
turn or proactive candidate is created. A heartbeat turn does not write back the
"last inbound" channel/chat, so it cannot turn a historical group into a private
delivery target. Failed or unknown recall deliveries are retried at most three
times with a 10-minute backoff (`retry:1` … `retry:3`); only a reply whose text
is exactly `HEARTBEAT_OK` (after trimming whitespace) is treated as silent.
Normal heartbeat replies use the same confirmed delivery path as other sends, so
`partial`, `failed` and `unknown` are not reported as sent.

### Quiet hours (`heartbeat.quiet_hours`)

Suppress proactive heartbeat checks and outreach during a daily local-time window:

```json
{
  "heartbeat": {
    "quiet_hours": {
      "enabled": true,
      "start": "23:00",
      "end": "07:30",
      "timezone": "Asia/Shanghai"
    }
  }
}
```

`start` and `end` use `HH:MM` (`00:00`-`23:59`, overnight ranges allowed).
`timezone` is an optional IANA timezone name; when empty it defaults to the
host's local timezone.

### Multi-target private outreach and anniversary scans (1.3.5)

- **Multi-target private proactive recall**: proactive recall evaluates eligible
  private/direct targets instead of only a single last channel. Group, channel,
  empty/unknown chat type and internal channels are always excluded.
- **Annual birthday/anniversary scans**: recurring birthday and anniversary
  entries are scanned annually, with optional advance reminders controlled by
  `memory.proactive_anniversary_advance_days`.

## Limitations

- Delivery is at-least-once in failure/restart scenarios; do not retry an
  `unknown` outcome automatically.
- Platform permissions and quotas still apply.
- The HTTP API is only available on the gateway process, not the launcher.
- Evolution model calls are independent of proactive delivery and are disabled
  unless `evolution.llm_enabled` and `evolution.llm_allowed_receivers` are set;
  see the Configuration Guide.
