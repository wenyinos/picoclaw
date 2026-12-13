---
id: weixin
title: 微信个人号渠道
---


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
## 🖥️ Web 管理界面(WebUI)
PicoClaw 提供了现代化的Web管理界面，可以一键获取二维码。

![WebUI 微信连接界面](/img/channels/webui_weixin.png)



---

## ⚙️ 配置说明

您也可以在 `config.json` 的 `channels.weixin` 段目下进行手动维护。

```json
{
  "channel_list": {
    "weixin": {
      "enabled": true,
      "type": "weixin",
      "allow_from": [
        "user_id_1",
        "user_id_2"
      ],
      "settings": {
        "token": "YOUR_WEIXIN_TOKEN",
        "proxy": ""
      }
    }
  }
}
```

### 字段解析

| 字段 | 说明 |
|---|---|
| `enabled` | 设置为 `true` 以在启动时激活该频道。 |
| `token` | 通过扫码获取的认证令牌，保存在 `.security.yml`，不会明文写入 `config.json`。 |
| `account_id` | 可选账号标识。 |
| `base_url` | iLink API 地址（默认 `https://ilinkai.weixin.qq.com/`）。 |
| `cdn_base_url` | 媒体 CDN 地址（默认 `https://novac2c.cdn.weixin.qq.com/c2c`）。 |
| `allow_from` | (可选) 允许与机器人交互的微信 User ID 列表。如果为空，任何能给此微信号发消息的人都可以触发机器人。 |
| `proxy` | (可选) HTTP 代理地址（例如 `http://localhost:7890`），适合网络访问受限环境。 |

## 会话持久化

PicoClaw 会自动将微信的 context token 持久化到磁盘，使对话会话在重启后得以恢复。每条收到的消息都携带一个 `context_token`，用于将回复关联到正确的对话；这些 token 保存在 `~/.picoclaw/channels/weixin/context-tokens/` 目录下，并在网关启动时自动恢复。这意味着你可以重启 PicoClaw 而不会丢失回复进行中对话的能力。

## 语音回复

微信个人号支持语音回复。先在后台「语音」页配置 MiMo、Qwen-Audio-TTS 或 Voice Studio，再在微信渠道页开启「允许语音回复」，由模型调用 `send_tts`。

iLink 的 `voice_item` 只接受 SILK 编码。1.1.0 起可开启 `settings.voice_silk_enabled`，由内置编码器把 24kHz 单声道 TTS 发送为 SILK 语音条；`settings.voice_max_seconds` 可设为 5/15/30/60。未开启或编码失败时，MP3 作为完整文件附件发送，用户仍可收到并播放。

## ⚠️ 注意事项

- **单端绑定**: iLink 令牌通常与单个会话绑定。在其他地方重新扫码激活可能会导致旧令牌失效。
- **频率控制**: 为避免触发微信的风控反垃圾机制，请避免设置死循环触发、高频广播等恶意行为。

> 1.1.1 修复：`send_tts` 的媒体类型是 `voice`，此前只有 `audio` 会进入 SILK 转换，导致 MP3 被当文件发送；现在 `voice` 同样转换，失败原因会写入日志。
