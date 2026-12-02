---
id: slack-webhook
title: Slack webhook
---

# Slack webhook

`slack_webhook` is an **output-only** channel. It posts messages to one or more Slack
Incoming Webhooks and does not receive replies. Use the `slack` channel when you need
two-way Socket Mode conversations.

## Configuration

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

## Settings

| Field | Type | Description |
| --- | --- | --- |
| `webhooks` | map | Named webhook targets |
| `webhooks.<name>.webhook_url` | string | Slack Incoming Webhook URL |
| `webhooks.<name>.username` | string | Optional display name override |
| `webhooks.<name>.icon_emoji` | string | Optional emoji avatar |

The target name is used as the `ChatID` when sending. Because this channel cannot
receive messages, it does not participate in memory extraction or review.
