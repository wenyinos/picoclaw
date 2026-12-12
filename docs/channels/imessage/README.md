# iMessage

The iMessage channel is compiled and configurable on every platform. On macOS
it talks to Messages.app through AppleScript and reads `chat.db`; elsewhere it
can use an external bridge command. Without either it reports unavailable
without blocking the gateway.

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

Non-macOS example:

```json
{
  "settings": {
    "bridge_command": "/usr/local/bin/my-imessage-bridge",
    "poll_interval_secs": 5
  }
}
```

## Bridge protocol

The bridge is a long-running process using JSON Lines over stdin/stdout.

Send request:

```json
{"action":"send","to":"+15551234567","text":"hello","service":"iMessage"}
{"action":"send_file","to":"+15551234567","file":"/tmp/photo.jpg","service":"iMessage"}
```

Response:

```json
{"ok":true}
```

Incoming event:

```json
{"event":"message","id":"abc","from":"+15551234567","text":"hi","date":"2026-12-12T10:00:00Z","service":"iMessage"}
```

## Behavior

- Direct chats; text and image/file attachments are supported. Long text is split at 4000 characters.
- On macOS, `DatabasePath` overrides `~/Library/Messages/chat.db`.
- The first run records the current maximum ROWID and does not replay history.
- State is stored at `<workspace>/imessage-state.json` (0600).
- If the database is unreadable, sending still works and a warning is logged.
- Images and files are sent through Messages.app or the bridge `send_file` action.
- Voice messages are not implemented.
