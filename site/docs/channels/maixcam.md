---
id: maixcam
title: MaixCam
---

# MaixCam

MaixCam is a channel for connecting Sipeed's MaixCAM and MaixCAM2 AI camera devices. It uses TCP sockets for bidirectional communication, supporting edge AI deployment scenarios.

## Hardware

- [MaixCAM](https://www.aliexpress.com/item/1005008053333693.html) — ~$50, AI camera with display
- [MaixCAM2](https://www.kickstarter.com/projects/zepan/maixcam2-build-your-next-gen-4k-ai-camera) — 4K AI camera

## Configuration

```json
{
  "channel_list": {
    "maixcam": {
      "enabled": true,
      "type": "maixcam",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "host": "0.0.0.0",
        "port": 18790,
        "devices": [
          { "device_id": "cam-01", "secret": "CHANGE_ME_PRESHARED_SECRET" }
        ]
      }
    }
  }
}
```

## Field Reference

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `host` | string | No | `0.0.0.0` | TCP server listen address |
| `port` | int | No | 18790 | TCP server listen port |
| `devices` | array | Yes | `[]` | Per-device authentication entries: unique `device_id` plus pre-shared `secret` used for HMAC-SHA256 challenge authentication. With no devices configured, every connection is rejected. |
| `allow_from` | array | No | [] | Device ID whitelist applied after authentication (empty = allow every authenticated configured device) |
| `reasoning_channel_id` | string | No | — | Route reasoning output to a separate channel |

## Run

```bash
picoclaw gateway
```

## TCP Protocol

MaixCam communicates using a JSON-based protocol over TCP. Every connection must
complete an HMAC challenge handshake before any message is accepted:

1. The server sends `{"type":"auth_challenge","challenge":"<hex>"}`.
2. The device replies `{"type":"auth","device_id":"cam-01","mac":"<hex HMAC-SHA256(secret, challenge)>"}`.
3. The server verifies the device ID/secret, constant-time MAC comparison and
   `allow_from`, then sends `{"type":"auth_ok","device_id":"cam-01"}`. Unknown
   devices, bad proofs, unlisted devices and duplicate connections for the same
   device ID are closed before they can send messages or receive replies.

Sender identity, chat/session identity and reply routing all use the authenticated
device ID. `Send` writes only to the connection mapped to the target device ID;
missing or multiple matching connections fail instead of broadcasting.

### Message Types

| Type | Direction | Description |
| --- | --- | --- |
| `auth_challenge` | PicoClaw → Device | Random challenge for the handshake |
| `auth` | Device → PicoClaw | `device_id` + HMAC-SHA256 proof |
| `auth_ok` | PicoClaw → Device | Authentication accepted |
| `person_detected` | Device → PicoClaw | Person detection event with image data |
| `heartbeat` | Device → PicoClaw | Keep-alive signal |
| `status` | Device → PicoClaw | Device status update |

### Device Configuration

On the MaixCAM device, configure the TCP connection to point to your PicoClaw server:

- **Server address**: The IP address of the machine running PicoClaw
- **Port**: The port configured in `port` (default: 18790)
- **Device ID / secret**: A unique `device_id` and matching pre-shared secret configured under `settings.devices`; compute the HMAC over the exact challenge string bytes

## Use Cases

The MaixCam channel enables PicoClaw to run as an AI backend for edge devices:

- **Smart Surveillance** — MaixCAM sends image frames, PicoClaw analyzes them via vision models
- **IoT Control** — Devices send sensor data, PicoClaw coordinates responses
- **Offline AI** — Deploy PicoClaw on a local network for low-latency inference
