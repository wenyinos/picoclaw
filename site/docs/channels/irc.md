---
id: irc
title: IRC
---

# IRC

The `irc` channel connects to an IRC server, optionally over TLS, and joins the
configured channels.

## Configuration

```json
{
  "channel_list": {
    "irc": {
      "enabled": true,
      "type": "irc",
      "group_trigger": { "mention_only": true },
      "settings": {
        "server": "irc.libera.chat:6697",
        "tls": true,
        "nick": "picoclaw",
        "channels": ["#picoclaw"],
        "sasl_user": "picoclaw",
        "sasl_password": "YOUR_SASL_PASSWORD"
      }
    }
  }
}
```

## Settings

| Field | Type | Description |
| --- | --- | --- |
| `server` | string | `host:port` of the IRC server |
| `tls` | bool | Use TLS; enable for port 6697 |
| `nick` | string | Bot nickname |
| `user` | string | IRC user name; defaults to the nickname |
| `real_name` | string | IRC real name |
| `password` | string | Server password, if required |
| `nickserv_password` | string | NickServ identify password |
| `sasl_user` | string | SASL account name |
| `sasl_password` | string | SASL password |
| `channels` | array | Channels to join, for example `["#picoclaw"]` |
| `request_caps` | array | Additional IRCv3 capabilities to request |

Set `group_trigger.mention_only` to `true` if the bot should answer only when mentioned
in a channel.
