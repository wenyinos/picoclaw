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

Launcher 控制台使用密码；首次设置还需要本机交付的一次性引导令牌，避免未认领的控制台被远程抢占：

- Launcher 默认只监听回环地址。绑定局域网/公网接口必须显式使用 `-public`、`-host` 或 `PICOCLAW_LAUNCHER_HOST`；这属于主动暴露，请在前面加 TLS 反向代理或访问层。
- 首次启动时生成随机设置令牌并写入 `$PICOCLAW_HOME/launcher-setup-token`（权限 0600）；若设置了 `PICOCLAW_LAUNCHER_SETUP_TOKEN` 则改用该值。密码创建成功后令牌文件会被删除。
- 打开 `/launcher-setup`，随新密码一起输入该令牌。通过 API 首次设置密码时请求 `POST /api/auth/setup`，并带 `X-PicoClaw-Setup-Token` 头（或 JSON 字段 `bootstrap_token`）。缺失或错误令牌会被拒绝；未配置令牌时设置流程故障关闭。已有密码后，修改密码必须持有已认证会话。
- 设置完成后在 `/launcher-login` 登录。表单调用 `POST /api/auth/login`，退出调用 `POST /api/auth/logout`，`GET /api/auth/status` 返回当前状态。密码以 bcrypt 哈希保存，不保存明文。初始化只允许在存储为空时成功，并发首设不会互相覆盖；密码存储读取错误按故障关闭处理，不会当作未初始化。
- 会话是服务端保存的独立随机令牌（内存中只存哈希），按服务端时钟 31 天过期，进程重启后全部失效。Cookie 为 HttpOnly、`SameSite=Lax`。退出只吊销当前会话；修改密码会吊销所有现有控制台会话。
- 登录尝试按解析后的客户端 IP 限流，使用与访问控制相同的可信代理规则；非可信来源的转发头会被忽略。
- `PICOCLAW_LAUNCHER_TOKEN` 与 `?token=` 控制台登录已不再支持。已保存的 `launcher_token` 仅用于迁移，不能作为登录凭证。

控制台面向可信的本地或私有网络。若需暴露到 localhost 之外，请放在带 TLS 的反向代理之后。

## 相关文档

- [Pico WebSocket 通道](../channels/pico.md)
- [Pico client 通道](../channels/pico-client.md)
- [安全参考](./security-reference.md)
