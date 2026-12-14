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

The launcher dashboard uses a password. Initial setup additionally requires a local
one-time bootstrap token so an unclaimed dashboard cannot be taken over remotely:

- The launcher listens on loopback by default. Binding a LAN/public interface
  requires an explicit `-public` or `-host` flag or `PICOCLAW_LAUNCHER_HOST`; treat
  that as a deliberate exposure and put a TLS reverse proxy or access layer in front.
- On first launch, a random setup token is written to
  `$PICOCLAW_HOME/launcher-setup-token` (mode 0600), or taken from
  `PICOCLAW_LAUNCHER_SETUP_TOKEN` when that variable is set. The file is removed
  after the password is created.
- Open `/launcher-setup` and enter that token with the new password. API callers
  setting the initial password send `X-PicoClaw-Setup-Token` (or a
  `bootstrap_token` JSON field) to `POST /api/auth/setup`. A missing/invalid token
  is rejected; an empty token configuration fails closed. Once a password exists,
  changing it requires an authenticated session.
- Post-setup, sign in at `/launcher-login`. The form calls `POST /api/auth/login`;
  sign-out calls `POST /api/auth/logout`; `GET /api/auth/status` reports the current
  state. The password is stored as a bcrypt hash, never in plaintext. Initialization
  only succeeds when storage is empty, so concurrent first setups cannot overwrite
  each other; password-store errors fail closed instead of looking uninitialized.
- Sessions are independent random tokens kept server-side (only hashes in memory),
  expire after 31 days by the server clock, and are lost on process restart. The
  cookie is HttpOnly and `SameSite=Lax`. Logout revokes only the current session;
  changing the password revokes every existing dashboard session.
- Login attempts are rate-limited per resolved client IP using the same trusted-proxy
  rules as access control; untrusted forwarded headers are ignored.
- `PICOCLAW_LAUNCHER_TOKEN` and `?token=` dashboard login are no longer supported. A
  stored `launcher_token` is migration-only and is not an accepted credential.

The dashboard is intended for a trusted local or private network. Put it behind a
reverse proxy with TLS if you expose it beyond localhost.

## Related documentation

- [Pico WebSocket channel](../channels/pico.md)
- [Pico client channel](../channels/pico-client.md)
- [Security reference](./security-reference.md)
