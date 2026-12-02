---
id: irc
title: IRC
---

# IRC

`irc` 通道连接 IRC 服务器（可选 TLS），并加入配置的频道。

## 配置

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

## 配置项

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `server` | string | `host:port` |
| `tls` | bool | 是否使用 TLS；6697 端口建议开启 |
| `nick` | string | 机器人昵称 |
| `user` | string | IRC 用户名，默认与昵称相同 |
| `real_name` | string | IRC real name |
| `password` | string | 服务器密码（如需要） |
| `nickserv_password` | string | NickServ 认证密码 |
| `sasl_user` | string | SASL 账号 |
| `sasl_password` | string | SASL 密码 |
| `channels` | array | 要加入的频道，如 `["#picoclaw"]` |
| `request_caps` | array | 额外请求的 IRCv3 capability |

若只希望在频道中被 @ 时回复，设置 `group_trigger.mention_only: true`。
