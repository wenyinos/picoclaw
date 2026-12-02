---
id: token_authentication
title: 认证
sidebar_label: Token 与控制台登录
---

# 认证

PicoClaw 有两套相互独立的认证机制：

1. **Pico 通道 token** —— 认证连接原生 Pico WebSocket 通道的客户端。
2. **Launcher 控制台密码** —— 认证人对 launcher Web UI（包括 `/memory`）的访问。

Pico 通道 token 不能用于登录控制台，控制台会话也不会授予 Pico WebSocket 访问权限。

## Pico 通道 token

`pico` 通道必须配置 token，位置在 `channel_list.pico.settings`：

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

环境变量：`PICOCLAW_CHANNELS_PICO_TOKEN`。

`.security.yml` 可以把 token 从 `config.json` 中移出：

```yaml
channel_list:
  pico:
    token: "YOUR_PICO_TOKEN"
```

`.security.yml` 接受平铺安全字段，也接受嵌套的 `settings.token`。

### 客户端认证方式

Pico 服务端支持三种 token 传入方式：

| 方式 | 示例 | 说明 |
| --- | --- | --- |
| `Authorization` 头 | `Authorization: Bearer YOUR_PICO_TOKEN` | 原生客户端首选 |
| WebSocket 子协议 | `Sec-WebSocket-Protocol: token.YOUR_PICO_TOKEN` | 适用于无法设置 header 的浏览器 |
| Query 参数 | `?token=YOUR_PICO_TOKEN` | 仅当 `allow_token_query` 为 `true`；避免出现在日志与 Referer 中 |

token 是共享密钥。当前版本没有按客户端区分的 token 或权限范围。

### Pico 配置项

| 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `token` | string | — | 共享 token，必填 |
| `allow_token_query` | bool | `false` | 是否允许 `?token=` |
| `allow_origins` | array | `[]` | 允许连接的浏览器来源 |
| `ping_interval` | int | `30` | ping 间隔（秒） |
| `read_timeout` | int | `60` | 读超时（秒） |
| `write_timeout` | int | `10` | 写超时（秒） |
| `max_connections` | int | `100` | 最大并发连接数 |
| `streaming` | object | 启用 | 是否流式返回 |

轮换 token：修改配置或 `.security.yml`，重启 gateway，再更新所有客户端。重启会关闭现有 WebSocket 连接。

## Pico client

`pico_client` 让 PicoClaw 连接远程 Pico 端点：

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

## Launcher 控制台密码

Launcher 控制台使用密码，而不是 token：

- 首次启动打开 `/launcher-setup` 创建控制台密码。
- 在 `/launcher-login` 登录。表单调用 `POST /api/auth/login`，退出调用 `POST /api/auth/logout`，`GET /api/auth/status` 返回当前状态。
- 密码以 bcrypt 哈希保存，不保存明文。
- 会话 Cookie 为 HttpOnly、`SameSite=Lax`，有效期 31 天。
- 登录尝试按客户端 IP 限流。
- `PICOCLAW_LAUNCHER_TOKEN` 与 `?token=` 控制台登录已不再支持。已保存的 `launcher_token` 仅用于迁移，不能作为登录凭证。

控制台面向可信的本地或私有网络。若需暴露到 localhost 之外，请放在带 TLS 的反向代理之后。

## 相关文档

- [Pico WebSocket 通道](../channels/pico.md)
- [Pico client 通道](../channels/pico-client.md)
- [安全参考](./security-reference.md)
