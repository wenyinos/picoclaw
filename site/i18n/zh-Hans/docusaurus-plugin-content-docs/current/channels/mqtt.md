---
id: mqtt
title: MQTT
---

# MQTT

`mqtt` 通道连接 MQTT broker，通过发布/订阅主题收发消息。

## 配置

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

## 配置项

| 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `broker` | string | — | broker 地址，如 `tcp://host:1883` 或 `ssl://host:8883` |
| `agent_id` | string | — | 主题与消息元数据中的标识 |
| `topic_prefix` | string | `picoclaw` | 请求/响应主题前缀 |
| `username` | string | `""` | broker 用户名 |
| `password` | string | `""` | broker 密码 |
| `client_id` | string | 自动生成 | MQTT client ID |
| `keep_alive` | int | broker 默认 | keep-alive 秒数 |
| `qos` | int | `0` | 发布 QoS |
| `tls_ca_file` | string | `""` | TLS broker 的可选自定义 CA 信任根；为空时使用系统根证书 |
| `tls_client_cert_file` | string | `""` | 双向 TLS 的可选客户端证书 |
| `tls_client_key_file` | string | `""` | 与 `tls_client_cert_file` 配对的客户端私钥 |

## TLS

使用 TLS broker 协议（`ssl://`、`tls://`、`tcps://`、`mqtts://`、`wss://`）时，客户端始终校验证书链与 broker 主机名（`ServerName`），不会关闭或降级校验；不受信任、过期或主机名不匹配的证书会导致连接失败。可用 `tls_ca_file` 信任私有 CA，用 `tls_client_cert_file`/`tls_client_key_file` 配置客户端证书认证。

环境变量使用 `PICOCLAW_CHANNELS_MQTT_` 前缀，例如 `PICOCLAW_CHANNELS_MQTT_BROKER`。
