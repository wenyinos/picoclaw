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
| `tls_ca_file` | string | `""` | Optional custom CA trust roots for TLS brokers; system roots are used when empty |
| `tls_client_cert_file` | string | `""` | Optional client certificate for mutual TLS |
| `tls_client_key_file` | string | `""` | Client private key paired with `tls_client_cert_file` |

## TLS

For TLS broker schemes (`ssl://`, `tls://`, `tcps://`, `mqtts://`, `wss://`), the
client always verifies the certificate chain and broker hostname (`ServerName`).
Verification is never disabled or downgraded; an untrusted, expired or
hostname-mismatched certificate fails the connection. Use `tls_ca_file` to trust a
private CA and `tls_client_cert_file`/`tls_client_key_file` for client-certificate
authentication.

Environment variables use the `PICOCLAW_CHANNELS_MQTT_` prefix, for example
`PICOCLAW_CHANNELS_MQTT_BROKER`.
