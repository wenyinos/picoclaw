---
id: imessage
title: iMessage
sidebar_label: iMessage
---

# iMessage

该渠道在所有平台都会编译并保留配置入口。macOS 上使用 Messages.app 与 `chat.db`；
其他平台可使用外部桥命令。两者都不可用时明确报告不可用，不阻塞 gateway。

## 配置

```json
{
  "channel_list": {
    "imessage": {
      "enabled": true,
      "type": "imessage",
      "settings": {
        "service": "iMessage",
        "poll_interval_secs": 5
      }
    }
  }
}
```

非 macOS 桥：

```json
{ "settings": { "bridge_command": "/usr/local/bin/my-imessage-bridge" } }
```

## 桥协议

stdin/stdout 上的 JSON Lines：

```json
{"action":"send","to":"+15551234567","text":"hello","service":"iMessage"}
{"action":"send_file","to":"+15551234567","file":"/tmp/photo.jpg","service":"iMessage"}
{"ok":true}
{"event":"message","id":"abc","from":"+15551234567","text":"hi","date":"2026-12-12T10:00:00Z"}
```

## 行为说明

- 仅文本私聊，回复按 4000 字符分段。
- 首次运行记录当前最大 ROWID，不回放历史。
- 状态文件位于 `<workspace>/imessage-state.json`（0600）。
