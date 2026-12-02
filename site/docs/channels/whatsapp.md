---
id: whatsapp
title: WhatsApp bridge
---

# WhatsApp bridge

The `whatsapp` channel type connects PicoClaw to an external WebSocket bridge process
that speaks the WhatsApp protocol. PicoClaw treats the bridge as an opaque transport.

Native WhatsApp support is a separate channel type, `whatsapp_native`, and requires a
build with the `whatsapp_native` tag. See [WhatsApp native](./whatsapp-native.md).

## Configure the bridge

```json
{
  "channel_list": {
    "whatsapp": {
      "enabled": true,
      "type": "whatsapp",
      "allow_from": [],
      "settings": {
        "bridge_url": "ws://localhost:3001"
      }
    }
  }
}
```

PicoClaw dials `bridge_url` over plain WebSocket and exchanges messages with the
bridge. The bridge is responsible for the actual WhatsApp connection.

## Configuration reference

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `enabled` | bool | `false` | Enable the channel |
| `bridge_url` | string | `ws://localhost:3001` | WebSocket URL of the bridge |
| `allow_from` | array | `[]` | Phone numbers allowed to interact with the bot; empty allows all contacts |
| `reasoning_channel_id` | string | `""` | Route reasoning output to a separate chat |

Environment variable: `PICOCLAW_CHANNELS_WHATSAPP_BRIDGE_URL`.

## Access control

Use phone numbers in international format without a `+` prefix:

```json
{
  "allow_from": ["5511999998888", "5521888887777"]
}
```

## Media

Incoming media is downloaded and included as conversation context. If
`voice.model_name` points to a transcription-capable model, audio messages are
transcribed before they reach the agent.
