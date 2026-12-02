---
id: mqtt
title: MQTT
---

# MQTT

The `mqtt` channel connects PicoClaw to an MQTT broker and exchanges messages through
publish/subscribe topics.

## Configuration

```json
{
  "channel_list": {
    "mqtt": {
      "enabled": true,
      "type": "mqtt",
      "settings": {
        "broker": "tcp://127.0.0.1:1883",
        "agent_id": "picoclaw",
        "topic_prefix": "picoclaw",
        "username": "mqtt-user",
        "password": "mqtt-password",
        "qos": 1
      }
    }
  }
}
```

## Settings

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `broker` | string | — | Broker URL such as `tcp://host:1883` or `ssl://host:8883` |
| `agent_id` | string | — | Identifier used in topics and message metadata |
| `topic_prefix` | string | `picoclaw` | Prefix for request and response topics |
| `username` | string | `""` | Broker username |
| `password` | string | `""` | Broker password |
| `client_id` | string | generated | MQTT client identifier |
| `keep_alive` | int | broker default | Keep-alive interval in seconds |
| `qos` | int | `0` | Publish QoS level |

Environment variables use the `PICOCLAW_CHANNELS_MQTT_` prefix, for example
`PICOCLAW_CHANNELS_MQTT_BROKER`.
