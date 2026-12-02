---
id: pico-client
title: Pico client
---

# Pico client

`pico_client` 让 PicoClaw 作为客户端连接远程 Pico WebSocket 端点，与 `pico` 服务端通道对应。

## 配置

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

## 配置项

| 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `url` | string | — | 远程 Pico WebSocket 地址 |
| `token` | string | `""` | 远程端点要求的 token |
| `session_id` | string | `""` | 该客户端的会话标识 |
| `ping_interval` | int | `30` | ping 间隔（秒） |
| `read_timeout` | int | `60` | 读超时（秒） |

环境变量使用 `PICOCLAW_CHANNELS_PICO_CLIENT_` 前缀。
