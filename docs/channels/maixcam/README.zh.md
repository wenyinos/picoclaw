> 返回 [README](../../project/README.zh.md)

# MaixCam

MaixCam 是专用于连接矽速科技 MaixCAM 与 MaixCAM2 AI 摄像设备的通道。它采用 TCP 套接字实现双向通信，支持边缘 AI 部署场景。

## 配置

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
        { "device_id": "cam-front-door", "secret": "预共享 HMAC 密钥" }
      ]
    }
  }
}
```

| 字段       | 类型   | 必填 | 描述                             |
| ---------- | ------ | ---- | -------------------------------- |
| enabled    | bool   | 是   | 是否启用 MaixCam 频道            |
| host       | string | 是   | TCP 服务器监听地址               |
| port       | int    | 是   | TCP 服务器监听端口               |
| allow_from | array  | 否   | 已认证设备 ID 白名单；留空允许所有已配置设备 |
| devices    | array  | 是   | 每个设备的 `device_id` + 预共享 `secret`；重复 ID 会被拒绝 |

每个连接都必须先完成 HMAC 挑战，之后才能收发消息。PicoClaw 会在 10 秒内发送 `{"type":"auth_challenge","challenge":"<随机 hex>"}`；设备回复 `{"type":"auth","device_id":"<id>","mac":"<hex HMAC-SHA256(challenge, secret)>"}`。服务端用常量时间比较校验预共享密钥，并用同一 `device_id` 检查 `allow_from`。未知设备、格式错误、密钥错误或不在白名单的连接会被立即断开。`devices` 为空或缺失时会拒绝所有连接，因此只有 host/port 的旧配置必须补充设备条目。

回复只定向到目标设备：出站 `chat_id` 必须等于已认证的 `device_id`，不再广播。同一设备建立第二个并发连接会被拒绝，避免会话混用；重连前请先关闭旧连接。

## 使用场景

MaixCam 通道使 PicoClaw 能够作为边缘设备的 AI 后端运行：

- **智能监控** ：MaixCAM 发送图像帧，PicoClaw 通过视觉模型进行分析
- **物联网控制** ：设备发送传感器数据，PicoClaw 协调响应
- **离线AI** ：在本地网络部署 PicoClaw 实现低延迟推理
