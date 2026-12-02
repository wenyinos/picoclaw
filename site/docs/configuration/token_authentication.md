---
id: token_authentication
title: Authentication
sidebar_label: Token and dashboard login
---

# Authentication

PicoClaw has two independent authentication mechanisms:

1. **Pico channel token** — authenticates clients that connect to the native Pico
   WebSocket channel.
2. **Launcher dashboard password** — authenticates human access to the launcher Web UI,
   including `/memory`.

A Pico channel token cannot be used to log in to the dashboard, and a dashboard session
does not grant Pico WebSocket access.

## Pico channel token

The `pico` channel requires a token. Configure it under `channel_list.pico.settings`:

```json
{
  "channel_list": {
    "pico": {
      "enabled": true,
      "type": "pico",
      "settings": {
        "token": "YOUR_PICO_TOKEN",
        "allow_token_query": false,
        "allow_origins": ["http://localhost:18800"]
      }
    }
  }
}
```

Environment variable: `PICOCLAW_CHANNELS_PICO_TOKEN`.

`.security.yml` keeps the same token out of `config.json`:

```yaml
channel_list:
  pico:
    token: "YOUR_PICO_TOKEN"
```

Flat secure fields are accepted in `.security.yml`; the nested `settings.token` form
also works.

### Client authentication methods

The Pico server accepts the token in three ways:

| Method | Example | Notes |
| --- | --- | --- |
| `Authorization` header | `Authorization: Bearer YOUR_PICO_TOKEN` | Preferred for native clients |
| WebSocket subprotocol | `Sec-WebSocket-Protocol: token.YOUR_PICO_TOKEN` | For browsers that cannot set headers |
| Query parameter | `?token=YOUR_PICO_TOKEN` | Only when `allow_token_query` is `true`; avoid it in logs and referrers |

The token is a shared secret. There is no per-client token or per-client permission
scope in this build.

### Pico settings

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `token` | string | — | Shared token; required |
| `allow_token_query` | bool | `false` | Allow `?token=` authentication |
| `allow_origins` | array | `[]` | Browser origins allowed to connect |
| `ping_interval` | int | `30` | Ping interval in seconds |
| `read_timeout` | int | `60` | Read timeout in seconds |
| `write_timeout` | int | `10` | Write timeout in seconds |
| `max_connections` | int | `100` | Maximum concurrent connections |
| `streaming` | object | enabled | Stream partial responses |

To rotate the token, change it in the config or `.security.yml`, restart the gateway,
and update every client. Existing WebSocket connections are closed on restart.

## Pico client

`pico_client` connects PicoClaw to a remote Pico endpoint:

```json
{
  "channel_list": {
    "pico_client": {
      "enabled": true,
      "type": "pico_client",
      "settings": {
        "url": "ws://127.0.0.1:18790/pico/ws",
        "token": "YOUR_PICO_TOKEN",
        "session_id": "main"
      }
    }
  }
}
```

## Launcher dashboard password

The launcher dashboard uses a password, not a token:

- On first launch, open `/launcher-setup` to create the dashboard password.
- Sign in at `/launcher-login`. The form calls `POST /api/auth/login`; sign-out calls
  `POST /api/auth/logout`; `GET /api/auth/status` reports the current state.
- The password is stored as a bcrypt hash, never in plaintext.
- The session cookie is HttpOnly, `SameSite=Lax`, and valid for 31 days.
- Login attempts are rate-limited per client IP.
- `PICOCLAW_LAUNCHER_TOKEN` and `?token=` dashboard login are no longer supported. A
  stored `launcher_token` is migration-only and is not an accepted credential.

The dashboard is intended for a trusted local or private network. Put it behind a
reverse proxy with TLS if you expose it beyond localhost.

## Related documentation

- [Pico WebSocket channel](../channels/pico.md)
- [Pico client channel](../channels/pico-client.md)
- [Security reference](./security-reference.md)
