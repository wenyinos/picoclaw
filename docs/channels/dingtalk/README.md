> Back to [README](../../README.md)

# DingTalk

DingTalk is Alibaba's enterprise communication platform, widely used in Chinese workplaces. It uses a streaming SDK to maintain persistent connections.

## Configuration

```json
{
  "channel_list": {
    "dingtalk": {
      "enabled": true,
      "type": "dingtalk",
      "client_id": "YOUR_CLIENT_ID",
      "client_secret": "YOUR_CLIENT_SECRET",
      "allow_from": []
    }
  }
}
```

| Field         | Type   | Required | Description                                              |
| ------------- | ------ | -------- | -------------------------------------------------------- |
| enabled       | bool   | Yes      | Whether to enable the DingTalk channel                   |
| client_id     | string | Yes      | Client ID of the DingTalk application                    |
| client_secret | string | Yes      | Client Secret of the DingTalk application                |
| allow_from    | array  | No       | User ID whitelist; empty means all users are allowed     |

## Setup

1. Go to the [DingTalk Open Platform](https://open.dingtalk.com/)
2. Create an internal enterprise application
3. Obtain the Client ID and Client Secret from the application settings
4. Configure OAuth and event subscriptions (if needed)
5. Fill in the Client ID and Client Secret in the configuration file

## 1.1.0 reply format and menu

- `reply_format`: `card` (default, Markdown) or `text` (plain text only).
- `card_menu`: renders `/menu` as an AI Card when `card_template_id` and `robot_code` are configured; failures fall back to the text menu.

## Quoted messages

Quoted-message context is not yet forwarded to the model for this channel. The current turn contains only the user's reply text; the skipped channel is tracked in `docs/design/im-reply-reference-followup.zh.md`.
