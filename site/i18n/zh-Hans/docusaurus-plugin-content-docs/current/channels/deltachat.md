---
id: deltachat
title: Delta Chat
---

# Delta Chat

Delta Chat 是基于邮件、端到端加密的即时通讯。PicoClaw 通过 stdio 上的 JSON-RPC 与本地 `deltachat-rpc-server` 通信；邮箱凭据保存在 Delta Chat 账号库中。

## 前置条件

- 主机上有可用的 `deltachat-rpc-server`。
- 已有 Delta Chat 账号，或可使用首次运行创建的 chatmail 地址。

## 配置

```json
{
  "channel_list": {
    "deltachat": {
      "enabled": true,
      "type": "deltachat",
      "group_trigger": { "mention_only": true },
      "settings": {
        "email": "@nine.testrun.org",
        "display_name": "PicoClaw Bot",
        "rpc_server_path": "/usr/local/bin/deltachat-rpc-server",
        "data_dir": "~/.picoclaw/workspace/deltachat"
      }
    }
  }
}
```

完整邮箱地址会选择已配置账号；`@nine.testrun.org` 这类首次运行标记会创建 chatmail 账号并提示保存完整地址。

## 配置项

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `email` | string | 账号邮箱或 chatmail 首次运行标记 |
| `display_name` | string | 资料显示名 |
| `avatar_image` | string | 资料头像路径 |
| `data_dir` | string | Delta Chat 账号数据目录 |
| `rpc_server_path` | string | `deltachat-rpc-server` 路径 |
| `invite_link` | string | 可选邀请链接 |
| `allow_crosspost` | bool | 是否允许跨帖消息 |
| `password` | string | 旧版 PicoClaw 托管邮箱密码 |

`imap_server`、`imap_port`、`smtp_server`、`smtp_port` 是 PicoClaw 托管邮箱的遗留字段。
