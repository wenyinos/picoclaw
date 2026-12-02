---
id: slack-webhook
title: Slack webhook
---

# Slack webhook

`slack_webhook` 是**只输出**通道：把消息发送到一个或多个 Slack Incoming Webhook，不接收回复。需要双向 Socket Mode 对话时请使用 `slack` 通道。

## 配置

```json
{
  "channel_list": {
    "slack_webhook": {
      "enabled": true,
      "type": "slack_webhook",
      "settings": {
        "webhooks": {
          "alerts": {
            "webhook_url": "https://hooks.slack.com/services/XXX/YYY/ZZZ",
            "username": "PicoClaw",
            "icon_emoji": ":robot_face:"
          }
        }
      }
    }
  }
}
```

## 配置项

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `webhooks` | map | 命名 webhook 目标 |
| `webhooks.<name>.webhook_url` | string | Slack Incoming Webhook URL |
| `webhooks.<name>.username` | string | 可选显示名 |
| `webhooks.<name>.icon_emoji` | string | 可选 emoji 头像 |

发送时目标名作为 `ChatID`。该通道不能接收消息，因此不参与记忆抽取或复核。
