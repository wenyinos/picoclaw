> Back to [README](../../README.md)

# MaixCam

MaixCam is a dedicated channel for connecting to Sipeed MaixCAM and MaixCAM2 AI camera devices. It uses TCP sockets for bidirectional communication and supports edge AI deployment scenarios.

## Configuration

```json
{
  "channel_list": {
    "maixcam": {
      "enabled": true,
      "type": "maixcam",
      "host": "0.0.0.0",
      "port": 18790,
      "allow_from": ["cam-front-door"],
      "devices": [
        { "device_id": "cam-front-door", "secret": "pre-shared-hmac-secret" }
      ]
    }
  }
}
```

| Field      | Type   | Required | Description                                                      |
| ---------- | ------ | -------- | ---------------------------------------------------------------- |
| enabled    | bool   | Yes      | Whether to enable the MaixCam channel                            |
| host       | string | Yes      | TCP server listening address                                     |
| port       | int    | Yes      | TCP server listening port                                        |
| allow_from | array  | No       | Allowlist of authenticated device IDs; empty allows every configured device |
| devices    | array  | Yes      | Per-device `device_id` + pre-shared `secret` entries; duplicate IDs are rejected |

Every connection must complete an HMAC challenge before it can send messages or receive replies. PicoClaw sends `{"type":"auth_challenge","challenge":"<random hex>"}` within 10 seconds; the device replies with `{"type":"auth","device_id":"<id>","mac":"<hex HMAC-SHA256(challenge, secret)>"}`. The server checks the configured secret with a constant-time comparison and the same `device_id` against `allow_from`. Unknown, malformed, wrong-secret or disallowed devices are disconnected. An empty or missing `devices` list rejects every connection, so old host/port-only configurations must add device entries.

Replies are addressed to the target device only: the outbound `chat_id` must equal an authenticated `device_id`, and broadcast is no longer supported. A second concurrent connection for the same device is rejected to prevent session mixing; close the old connection before reconnecting.

## Use Cases

The MaixCam channel enables PicoClaw to act as an AI backend for edge devices:

- **Smart Surveillance**: MaixCAM sends image frames; PicoClaw analyzes them using vision models
- **IoT Control**: Devices send sensor data; PicoClaw coordinates responses
- **Offline AI**: Deploy PicoClaw on a local network for low-latency inference
