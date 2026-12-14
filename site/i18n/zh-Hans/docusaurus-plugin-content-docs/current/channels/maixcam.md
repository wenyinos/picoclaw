---
id: maixcam
title: MaixCam
---

# MaixCam

MaixCam 是专用于连接矽速科技 MaixCAM 与 MaixCAM2 AI 摄像设备的通道。它采用 TCP 套接字实现双向通信，支持边缘 AI 部署场景。

## 硬件

- [MaixCAM](https://www.aliexpress.com/item/1005008053333693.html) — 约 ¥350，带显示屏的 AI 摄像头
- [MaixCAM2](https://www.kickstarter.com/projects/zepan/maixcam2-build-your-next-gen-4k-ai-camera) — 4K AI 摄像头

## 配置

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

## 字段参考

| 字段 | 类型 | 必填 | 默认值 | 描述 |
| --- | --- | --- | --- | --- |
| `host` | string | 否 | `0.0.0.0` | TCP 服务器监听地址 |
| `port` | int | 否 | 18790 | TCP 服务器监听端口 |
| `devices` | array | 是 | `[]` | 每设备认证项：唯一 `device_id` 与用于 HMAC-SHA256 挑战认证的预共享 `secret`。未配置任何设备时拒绝所有连接。 |
| `allow_from` | array | 否 | [] | 认证通过后应用的设备 ID 白名单（空数组 = 允许所有已认证且已配置的设备） |
| `reasoning_channel_id` | string | 否 | — | 将推理过程输出到单独的频道 |

## 运行

```bash
picoclaw gateway
```

## TCP 协议

MaixCam 通过 TCP 使用基于 JSON 的协议通信。每条连接在接受任何消息前都必须完成 HMAC 挑战握手：

1. 服务端发送 `{"type":"auth_challenge","challenge":"<hex>"}`。
2. 设备回复 `{"type":"auth","device_id":"cam-01","mac":"<hex HMAC-SHA256(secret, challenge)>"}`。
3. 服务端校验 device_id/secret、常量时间比较 MAC 以及 `allow_from`，成功后发送 `{"type":"auth_ok","device_id":"cam-01"}`。未知设备、错误证明、不在白名单的设备以及同一设备 ID 的重复连接都会在发送消息或接收回复前被关闭。

发送者身份、会话身份与回复路由统一使用已认证的 device ID。`Send` 只写入目标设备 ID 对应的连接；连接缺失或匹配到多个连接时失败，不再广播。

### 消息类型

| 类型 | 方向 | 描述 |
| --- | --- | --- |
| `auth_challenge` | PicoClaw → 设备 | 握手随机挑战 |
| `auth` | 设备 → PicoClaw | `device_id` + HMAC-SHA256 证明 |
| `auth_ok` | PicoClaw → 设备 | 认证通过 |
| `person_detected` | 设备 → PicoClaw | 人员检测事件，附带图像数据 |
| `heartbeat` | 设备 → PicoClaw | 心跳保活信号 |
| `status` | 设备 → PicoClaw | 设备状态更新 |

### 设备配置

在 MaixCAM 设备上，将 TCP 连接指向 PicoClaw 服务器：

- **服务器地址**：运行 PicoClaw 的机器 IP 地址
- **端口**：配置中 `port` 的值（默认：18790）
- **Device ID / secret**：`settings.devices` 中配置的唯一 `device_id` 及匹配的预共享密钥；HMAC 输入为挑战字符串的原始字节

## 使用场景

MaixCam 通道使 PicoClaw 能够作为边缘设备的 AI 后端运行：

- **智能监控** — MaixCAM 发送图像帧，PicoClaw 通过视觉模型进行分析
- **物联网控制** — 设备发送传感器数据，PicoClaw 协调响应
- **离线 AI** — 在本地网络部署 PicoClaw 实现低延迟推理
