# 💬 微信个人号渠道 (Weixin)

PicoClaw 支持使用腾讯官方 iLink API 连接您的个人微信账号。

## 🚀 快速激活

最简单的方法是使用交互式 onboarding 命令进行一键激活：

```bash
picoclaw auth weixin
```

该命令将：
1. 从 iLink API 获取二维码并在终端中打印。
2. 等待您使用手机微信 App 扫码。
3. 扫码确认后，自动将生成的 Access Token 保存至您的 `~/.picoclaw/config.json` 中。

配置完成后，即可启动网关：

```bash
picoclaw gateway
```

---

## ⚙️ 配置说明

您也可以在 `config.json` 的 `channels.weixin` 段目下进行手动维护。

```json
{
  "channel_list": {
    "weixin": {
      "enabled": true,
      "type": "weixin",
      "token": "YOUR_WEIXIN_TOKEN",
      "allow_from": [
        "user_id_1",
        "user_id_2"
      ],
      "proxy": ""
    }
  }
}
```

### 字段解析

| 字段 | 说明 |
|---|---|
| `enabled` | 设置为 `true` 以在启动时激活该频道。 |
| `token` | 通过扫码获取的认证令牌。 |
| `allow_from` | (可选) 允许与机器人交互的微信 User ID 列表。如果为空，任何能给此微信号发消息的人都可以触发机器人。 |
| `proxy` | (可选) HTTP 代理地址（例如 `http://localhost:7890`），适合网络访问受限环境。 |

## 语音回复

微信个人号支持语音回复。先在后台「语音」页配置 MiMo、Qwen-Audio-TTS 或 Voice Studio，再在微信渠道页开启「允许语音回复」，由模型调用 `send_tts`。

iLink 的 `voice_item` 只接受 SILK 编码。1.1.0 起可开启渠道 `settings.voice_silk_enabled`，由内置编码器把 24kHz 单声道 TTS 转为 SILK 语音条；`settings.voice_max_seconds` 可设为 5/15/30/60（默认 60）。未开启、超过时长、非 24kHz 或编码失败时，TTS MP3 作为完整文件附件发送，确保用户能收到并播放。开启语音不会把每条助手回复自动转成音频。

## ⚠️ 注意事项

- **单端绑定**: iLink 令牌通常与单个会话绑定。在其他地方重新扫码激活可能会导致旧令牌失效。
- **频率控制**: 为避免触发微信的风控反垃圾机制，请避免设置死循环触发、高频广播等恶意行为。

> 1.1.1 修复：`send_tts` 的媒体类型是 `voice`，此前只有 `audio` 会进入 SILK 转换，导致 MP3 被当文件发送；现在 `voice` 同样转换，失败原因会写入日志。
