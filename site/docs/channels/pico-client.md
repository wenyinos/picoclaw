---
id: pico-client
title: Pico client
---

# Pico client

`pico_client` makes PicoClaw connect to a remote Pico WebSocket endpoint as a client.
It is the counterpart of the `pico` server channel.

## Configuration

```json
{
  "channel_list": {
    "pico_client": {
      "enabled": true,
      "type": "pico_client",
      "settings": {
        "url": "ws://127.0.0.1:18790/pico/ws",
        "token": "YOUR_PICO_TOKEN",
        "session_id": "main",
        "ping_interval": 30,
        "read_timeout": 60
      }
    }
  }
}
```

## Settings

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `url` | string | — | Remote Pico WebSocket URL |
| `token` | string | `""` | Token expected by the remote endpoint |
| `session_id` | string | `""` | Session identifier for this client |
| `ping_interval` | int | `30` | Ping interval in seconds |
| `read_timeout` | int | `60` | Read timeout in seconds |

Environment variables use the `PICOCLAW_CHANNELS_PICO_CLIENT_` prefix.
