---
id: whatsapp
title: WhatsApp bridge
---

# WhatsApp bridge

`whatsapp` 通道连接外部 WebSocket bridge 进程，由 bridge 负责实际的 WhatsApp 协议。PicoClaw 把 bridge 当作不透明传输层。

原生 WhatsApp 支持是独立通道类型 `whatsapp_native`，需要使用 `whatsapp_native` 构建标签。见 [WhatsApp 原生](./whatsapp-native.md)。

## 配置 bridge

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

## 配置项

| 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `enabled` | bool | `false` | 是否启用 |
| `bridge_url` | string | `ws://localhost:3001` | bridge 的 WebSocket 地址 |
| `allow_from` | array | `[]` | 允许交互的手机号；空数组允许所有联系人 |
| `reasoning_channel_id` | string | `""` | 把思考过程输出到单独会话 |

环境变量：`PICOCLAW_CHANNELS_WHATSAPP_BRIDGE_URL`。

## 访问控制

手机号使用国际格式，不带 `+`：

```json
{
  "allow_from": ["5511999998888", "5521888887777"]
}
```

## 媒体

收到的媒体会下载并作为上下文。若 `voice.model_name` 指向支持转写的模型，音频会先转写再交给 agent。
