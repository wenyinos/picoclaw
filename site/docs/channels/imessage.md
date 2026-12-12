---
id: imessage
title: iMessage
sidebar_label: iMessage
---

# iMessage

The channel is compiled and configurable on every platform. On macOS it uses
Messages.app and `chat.db`; elsewhere it can use an external bridge command.
When neither is available it reports unavailable without blocking the gateway.

## Configuration

```json
{
  "channel_list": {
    "imessage": {
      "enabled": true,
      "type": "imessage",
      "settings": {
        "service": "iMessage",
        "poll_interval_secs": 5
      }
    }
  }
}
```

Non-macOS bridge:

```json
{ "settings": { "bridge_command": "/usr/local/bin/my-imessage-bridge" } }
```

## Bridge protocol

JSON Lines over stdin/stdout:

```json
{"action":"send","to":"+15551234567","text":"hello","service":"iMessage"}
{"action":"send_file","to":"+15551234567","file":"/tmp/photo.jpg","service":"iMessage"}
{"ok":true}
{"event":"message","id":"abc","from":"+15551234567","text":"hi","date":"2026-12-12T10:00:00Z"}
```

## Behavior

- Text private chats only; replies split at 4000 characters.
- The first run records the current maximum ROWID and does not replay history.
- State lives at `<workspace>/imessage-state.json` (0600).
