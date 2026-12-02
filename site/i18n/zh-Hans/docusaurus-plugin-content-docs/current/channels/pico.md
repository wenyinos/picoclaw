---
id: pico
title: Pico WebSocket
---

# Pico WebSocket

`pico` 是 PicoClaw 原生 WebSocket 服务端通道。Launcher、Pico UI 与自定义客户端直接连接它。

## 配置

```json
{
  "channel_list": {
    "pico": {
      "enabled": true,
      "type": "pico",
      "settings": {
        "token": "YOUR_PICO_TOKEN",
        "allow_token_query": false,
        "allow_origins": ["http://localhost:18800"],
        "ping_interval": 30,
        "read_timeout": 60,
        "write_timeout": 10,
        "max_connections": 100,
        "streaming": { "enabled": true }
      }
    }
  }
}
```

## 配置项

| 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `token` | string | `""` | 客户端需要提供的共享 token |
| `allow_token_query` | bool | `false` | 是否允许 `?token=` 查询参数 |
| `allow_origins` | array | `[]` | 允许连接的浏览器来源 |
| `ping_interval` | int | `30` | WebSocket ping 间隔（秒） |
| `read_timeout` | int | `60` | 读超时（秒） |
| `write_timeout` | int | `10` | 写超时（秒） |
| `max_connections` | int | `100` | 最大并发连接数 |
| `streaming` | object | 启用 | 是否流式返回 |

token 是共享密钥，不是 owner 身份。Dashboard 访问请使用 launcher 密码登录，而不是 Pico 通道 token。
