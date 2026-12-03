# 语音合成

PicoClaw 0.8.0 增加全局语音合成配置页和渠道级语音授权。语音是显式能力：开启渠道语音不会把所有回复自动转成音频，只有模型调用 `send_tts` 工具时才合成。

## 配置服务渠道

在后台打开“语音”。MiMo 与 Qwen-Audio-TTS 保存独立配置档案，但同时只有一个活动渠道。

### MiMo

| 字段 | 必填 | 说明 |
|---|---|---|
| Base URL | 是 | 完整 API Base，例如 `https://api.xiaomimimo.com/v1`；适配器固定追加 `/chat/completions` |
| 模型 | 是 | 可编辑，例如 `mimo-v2.5-tts` |
| 设计模型 | 音色设计需要 | 可编辑，例如 `mimo-v2.5-tts-voicedesign` |
| 默认音色 | 是 | 可编辑，建议从 `mimo_default` 开始 |
| API Key | 是 | 只写，保存在 `.security.yml` |

MiMo 支持三种模式：

- `preset`：预置音色。
- `style`：在 `user` 消息中传入自然语言风格指令。
- `design`：通过文本描述设计音色，使用独立设计模型，不传音色 ID。

目标文本始终放在 `assistant` 消息。设计模式开启文本优化时可以省略目标文本；Provider 返回 `final_text_preview` 时，该文本会随音频一起发送。

### Qwen-Audio-TTS

| 字段 | 必填 | 说明 |
|---|---|---|
| Base URL | 是 | 必须是完整的公共 Base，并以 `/compatible-mode/v1` 结尾，例如 `https://dashscope.aliyuncs.com/compatible-mode/v1` |
| 模型 | 是 | 可编辑，例如 `qwen-audio-3.1-tts-flash` |
| 默认音色 | 是 | 可编辑，例如 `longanhuan_v3.1` |
| API Key | 是 | 只写，保存在 `.security.yml` |

Qwen-Audio-TTS 使用独立原生非流式协议。适配器只把配置的 `/compatible-mode/v1` 映射为唯一原生 Endpoint `/api/v1/services/audio/tts/SpeechSynthesizer`；不会调用 `/chat/completions` 或 `/audio/speech`，不会生成 Workspace 专属主机，也不会尝试备用 Endpoint。

Qwen 支持 `preset` 和 `style`。它不支持 MiMo 的内联音色设计；Qwen 音色设计是独立的音色资源 API。

两个 Provider 都输出 MP3。Qwen 返回音频 URL；PicoClaw 会立即下载、校验真实 MP3 内容、写入 MediaStore，然后再交给渠道发送。

## 开启渠道

所有渠道语音默认关闭，QQ 也不例外。

1. 在“语音”页面完成配置并启用语音合成。
2. 打开具体渠道设置页。
3. 开启“允许语音回复”。

不能发送音频的渠道仍展示开关，但会置灰。前端能力提示不是安全边界：每次 `send_tts` 都会重新检查全局开关、渠道 `voice_enabled` 和运行中渠道是否真的具备媒体发送能力，全部通过后才访问 Provider。

手动开启 QQ 后的典型配置：

```json
{
  "channel_list": {
    "qq": {
      "enabled": true,
      "type": "qq",
      "voice_enabled": true,
      "settings": {
        "app_id": "YOUR_APP_ID"
      }
    }
  }
}
```

## 配置

```json
{
  "voice": {
    "tts": {
      "active_provider": "mimo",
      "providers": {
        "mimo": {
          "base_url": "https://api.xiaomimimo.com/v1",
          "model": "mimo-v2.5-tts",
          "design_model": "mimo-v2.5-tts-voicedesign",
          "default_mode": "preset",
          "default_voice": "mimo_default",
          "default_style": "",
          "voice_design": "",
          "optimize_text_preview": false
        },
        "qwen-audio-tts": {
          "base_url": "https://dashscope.aliyuncs.com/compatible-mode/v1",
          "model": "qwen-audio-3.1-tts-flash",
          "default_mode": "preset",
          "default_voice": "longanhuan_v3.1",
          "default_instruction": "",
          "sample_rate": 24000
        }
      }
    }
  },
  "tools": {
    "send_tts": {
      "enabled": true
    },
    "media_cleanup": {
      "enabled": true,
      "max_age_minutes": 30,
      "interval_minutes": 5
    }
  }
}
```

API Key 不进入 `config.json`。后台通过现有安全机制写入权限受限的 `.security.yml`，读取接口只返回“是否已配置”。

没有保存 `voice.tts.active_provider` 时，旧的 `voice.tts_model_name` 与 `model_list` 路径继续可用；PicoClaw 不会自动迁移旧配置。

## 输出与缓存

- 两个 Provider 均使用非流式 MP3。
- QQ 适配器解析 MP3 CBR/VBR 时长。
- 不超过 60 秒的 QQ 音频发送为语音条；超长或无法解析时降级为文件。
- 生成音频复用统一媒体清理策略；过期且未注册的 `tts-*.mp3` 也会被清理，不会删除其他媒体。

## 0.8.0 边界

0.8.0 不支持音色克隆、Qwen3-TTS、Qwen 内联音色设计、每条回复自动转语音，也不会自动把超长音频拆成多条语音。
