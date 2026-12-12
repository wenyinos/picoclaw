# iMessage

iMessage 渠道在所有平台都会编译并保留配置入口。macOS 上通过 AppleScript 调用
Messages.app 并读取 `chat.db`；其他平台可使用外部桥命令。两者都没有时只报告不可用，
不会阻塞 gateway 启动。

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

非 macOS 示例：

```json
{
  "settings": {
    "bridge_command": "/usr/local/bin/my-imessage-bridge",
    "poll_interval_secs": 5
  }
}
```

## 外部桥协议

桥是一个长期运行的进程，通过 stdin/stdout 交换 JSON Lines。

发送请求：

```json
{"action":"send","to":"+15551234567","text":"hello","service":"iMessage"}
{"action":"send_file","to":"+15551234567","file":"/tmp/photo.jpg","service":"iMessage"}
```

响应：

```json
{"ok":true}
```

入站事件：

```json
{"event":"message","id":"abc","from":"+15551234567","text":"hi","date":"2026-12-12T10:00:00Z","service":"iMessage"}
```

## 行为说明

- 支持私聊文本与图片/文件附件；长文本按 4000 字符分段。
- macOS 上可用 `DatabasePath` 覆盖 `~/Library/Messages/chat.db`。
- 首次运行记录当前最大 ROWID，不回放历史。
- 状态文件位于 `<workspace>/imessage-state.json`（0600）。
- 数据库不可读时仍可发送，只记录警告。
- 图片和文件通过 Messages.app 或桥的 `send_file` 动作发送。
- 未实现语音消息。
