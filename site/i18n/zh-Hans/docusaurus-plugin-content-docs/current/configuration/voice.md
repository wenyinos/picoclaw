# 语音合成

PicoClaw 保留全局语音合成配置页和渠道级语音授权，并修正 Telegram 的语音投递：`send_tts` 生成的 MP3 作为原生语音气泡发送，不需要转码。语音仍是显式能力：开启渠道语音不会把所有回复自动转成音频，只有模型调用 `send_tts` 工具时才合成。

## 1.3.5 新增提供商

1.3.5 在现有 MiMo、Qwen-Audio-TTS 与 Voice Studio 档案之外，新增 **Whisper** 与 **OpenAI TTS** 提供商支持。严禁 SILK 出站编码；QQ 继续发送 MP3（`file_type=3`），微信继续将 MP3 作为文件附件发送。

## 配置服务渠道

在后台打开“语音”。MiMo、Qwen-Audio-TTS 与 Voice Studio 保存独立配置档案，但同时只有一个活动渠道。

“检测配置”会使用当前表单值发起一次最小非流式合成，不保存配置，也不返回音频；它用于确认
Provider、凭据和 MP3 响应是否有效。保存后如果界面提示需要重启，可点击右上角
“重启 Gateway”。

### MiMo

| 字段 | 必填 | 说明 |
|---|---|---|
| Base URL | 是 | 完整 API Base，例如 `https://api.xiaomimimo.com/v1`；适配器固定追加 `/chat/completions` |
| 模型 | 是 | 可编辑，例如 `mimo-v2.5-tts` |
| 设计模型 | 音色设计需要 | 可编辑，例如 `mimo-v2.5-tts-voicedesign` |
| 描述来源 | 音色设计需要 | `custom`（自定义预设）或 `auto`（自动生成预设） |
| 默认音色 | 是 | 可编辑，建议从 `mimo_default` 开始 |
| API Key | 是 | 只写，保存在 `.security.yml` |

MiMo 支持三种模式：

- `preset`：预置音色。
- `style`：在 `user` 消息中传入自然语言风格指令。
- `design`：通过文本描述设计音色，使用独立设计模型，不传音色 ID。

设计模式支持两种描述来源：

- `custom`（自定义预设）：使用下方“音色设计描述”，所有设计请求固定使用该描述；自定义预设为空时保存或配置检测会失败。
- `auto`（自动生成预设）：忽略后台预设；模型调用 `send_tts` 时传入简短的 `voice_request`，由当前文本模型生成一句话音色描述。

目标文本始终放在 `assistant` 消息。设计模式开启文本优化时可以省略目标文本；Provider 返回 `final_text_preview` 时，该文本会随音频一起发送。

自动生成模式下，PicoClaw 会请求当前文本模型用一句话生成音色描述（短超时、不调用工具），失败时直接使用原始 `voice_request`，避免额外的多轮思考。

### Qwen-Audio-TTS

| 字段 | 必填 | 说明 |
|---|---|---|
| Base URL | 是 | 必须是完整的公共 Base，并以 `/compatible-mode/v1` 结尾，例如 `https://dashscope.aliyuncs.com/compatible-mode/v1` |
| 模型 | 是 | 可编辑，例如 `qwen-audio-3.1-tts-flash` |
| 默认音色 | 是 | 可编辑，例如 `longanhuan_v3.1` |
| 指令来源 | 风格模式需要 | `custom`（自定义预设）或 `auto`（自动生成预设） |
| API Key | 是 | 只写，保存在 `.security.yml` |

Qwen-Audio-TTS 使用独立原生非流式协议。适配器只把配置的 `/compatible-mode/v1` 映射为唯一原生 Endpoint `/api/v1/services/audio/tts/SpeechSynthesizer`；不会调用 `/chat/completions` 或 `/audio/speech`，不会生成 Workspace 专属主机，也不会尝试备用 Endpoint。

Qwen 支持 `preset` 和 `style`。它不支持 MiMo 的内联音色设计；Qwen 音色设计是独立的音色资源 API。

风格模式支持两种指令来源：

- `custom`（自定义预设）：使用「默认风格指令」，所有风格模式请求固定使用该指令；为空时保存或配置检测会失败。
- `auto`（自动生成预设）：忽略后台预设；模型调用 `send_tts` 时传入简短的 `voice_request`，由文本模型生成一句话风格指令。

Qwen 返回音频 URL；PicoClaw 会通过受守卫的下载路径立即下载、校验真实 MP3 结构（不只是文件头前缀）、写入 MediaStore，然后再交给渠道发送。

### Voice Studio

Voice Studio 是阿里云伶鹊平台。适配器把配置的平台原点映射为唯一原生 Endpoint `/v1/tts/synthesize`，并使用 `Authorization: Bearer <API Key>` 认证。

| 字段 | 必填 | 说明 |
|---|---|---|
| Base URL | 是 | 只填平台原点，例如 `https://convai-platform.aliyuncs.com`；带路径的 Base URL 会被拒绝 |
| 模型 | 是 | 可编辑，例如 `cosyvoice-v3-flash` |
| 默认音色 | 是 | Voice Studio 控制台中的平台音色 ID（UUID），系统音色或克隆音色均可 |
| 指令来源 | 风格模式需要 | `custom`（自定义预设）或 `auto`（自动生成预设） |
| API Key | 是 | 只写，保存在 `.security.yml` |

PicoClaw 不执行音色克隆，也不内置音色列表，因为可用的 Voice Studio 音色 ID 取决于平台与账号。请先在 Voice Studio 控制台选择系统音色或克隆音色，再把音色 ID（UUID）填入「默认音色」。

Voice Studio 支持 `preset` 和 `style`。请求固定使用 `format=mp3`、`sample_rate=24000`，`volume=50`、`rate=1.0`、`pitch=1.0` 为固定默认值。API 返回音频 URL；PicoClaw 会通过受守卫的下载路径立即下载、校验真实 MP3 结构、写入 MediaStore，然后再交给渠道发送。

三个 Provider 都输出 MP3。

## MP3 校验、下载安全与错误处理

- **真实 MP3 结构校验**：三个 Provider 在缓存或投递前都会解析完整音频：ID3v2 synchsafe 头/尾边界与 ID3v1、合法的 MPEG Layer III 帧头（版本、码率、采样率、声道模式、padding）、连续完整帧且流参数一致、至少两个连续帧，以及 Xing/Info/VBRI VBR 头边界。只有前缀、截断或损坏的音频会被拒绝，不会进入 MediaStore 或渠道；不进行隐式转码或 SILK 转换。
- **TTS 音频 URL 下载守卫**：Qwen-Audio-TTS 与 Voice Studio 的音频 URL 使用共享网络目的地守卫下载（大小上限、60 秒超时、最多 5 次重定向、禁止 userinfo、不携带 Provider 认证头）。初始 URL、每次重定向以及实际拨号的 IP 都会校验；默认拒绝私有、回环、链路本地和元数据地址。自托管音频端点可在对应 Provider 配置 `private_host_whitelist`（IP/CIDR）或 `allow_private_hosts: true`；默认分别为空和 false。
- **错误脱敏**：Provider HTTP 错误以类型化错误返回，仅包含 Provider、状态码、分类（`auth`、`rate_limit`、`transient`、`request`）和可选的上游 request ID；上游响应正文不会出现在错误、Dashboard 响应或日志中（日志只记录状态、分类、request ID、正文长度与 SHA-256 摘要前缀）。语音检测接口把鉴权失败映射为 401/403，限流为 429，暂时性/5xx 故障为 502，请求错误为 400。

## 开启渠道

所有渠道语音默认关闭，QQ 也不例外。

1. 在“语音”页面完成配置并启用语音合成。
2. 在后台“工具”页确认 `send_tts` 已启用；如果没有可用 Provider，会显示 `requires_tts_provider`。
3. 打开具体渠道设置页。
4. 开启“允许语音回复”。

不能发送音频的渠道仍展示开关，但会置灰。前端能力提示不是安全边界：每次 `send_tts` 都会重新检查全局开关、渠道 `voice_enabled` 和运行中渠道是否真的具备媒体发送能力，全部通过后才访问 Provider。

### 渠道投递格式

| 渠道 | TTS MP3 投递 |
|---|---|
| Telegram | 原生语音气泡（`SendVoice`）；MP3、OGG/OPUS、M4A 均可，不做转码 |
| 企业微信 | 原生语音消息仅接受 AMR；MP3 自动降级为文件附件 |
| QQ | 不超过 60 秒的 MP3 发送为语音条；超长或无法解析降级文件 |
| 微信个人号 | iLink 会静默丢弃 bot 方向 `voice_item`；TTS MP3 作为文件附件发送 |

只有 `send_tts` 生成的音频会被标记为语音；普通音乐或转发音频仍按音频附件发送。

### 语音回复触发

当渠道允许语音且 `send_tts` 可用时，PicoClaw 会识别明确的语音请求，例如“用语音回复”“说给我听”“讲个笑话”“唱个歌”，以及 `tell me a joke`、`sing a song` 等表达，并指示模型用 `send_tts` 完成整条回复。

语音回复不会再附带同内容的文字消息，避免文字与语音重复。若渠道未开启语音或工具报告不可用，模型会回退为文字回复。否定表达（例如“不要语音”“用文字回复”）不会触发语音。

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
          "voice_design_mode": "custom",
          "optimize_text_preview": false
        },
        "qwen-audio-tts": {
          "base_url": "https://dashscope.aliyuncs.com/compatible-mode/v1",
          "model": "qwen-audio-3.1-tts-flash",
          "default_mode": "preset",
          "default_voice": "longanhuan_v3.1",
          "default_instruction": "",
          "instruction_mode": "custom",
          "sample_rate": 24000
        },
        "voice-studio": {
          "base_url": "https://convai-platform.aliyuncs.com",
          "model": "cosyvoice-v3-flash",
          "default_mode": "preset",
          "default_voice": "",
          "default_instruction": "",
          "instruction_mode": "custom",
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

每个 Provider 配置还支持两个用于 Qwen-Audio-TTS 与 Voice Studio 音频 URL 下载守卫的私有目的地字段：

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `private_host_whitelist` | `[]` | 允许 Provider 返回的私有/回环音频 URL 的 IP/CIDR 白名单 |
| `allow_private_hosts` | `false` | 显式允许自托管 TTS 音频 URL 使用任意私有目的地 |

没有保存 `voice.tts.active_provider` 时，旧的 `voice.tts_model_name` 与 `model_list` 路径继续可用；PicoClaw 不会自动迁移旧配置。

## 输出与缓存

- 三个 Provider 均使用非流式 MP3。
- Telegram 直接上传 MP3 并调用 `SendVoice`，不经过音频转码。
- 企业微信只把 AMR 识别为语音；MP3 和其他格式降级为文件。
- QQ 适配器解析 MP3 CBR/VBR 时长。
- 不超过 60 秒的 QQ 音频发送为语音条；超长或无法解析时降级为文件。
- 生成音频复用统一媒体清理策略；过期且未注册的 `tts-*.mp3` 也会被清理，不会删除其他媒体。
- TTS 音频保存在 `<workspace>/media`，不再写入系统临时目录。
- 语音页提供「清理音频缓存」按钮，手动删除超过 1 分钟的 `tts-*.mp3` 普通文件。手动清理与后台孤儿清理都只匹配 `tts-*.mp3` 普通文件：`.silk` 文件（已不再生成）、目录、符号链接和其他媒体都不会被删除或计入结果。


## 语音识别

除旧版 `voice.model_name` ASR 路径外，可启用 `transcribe_audio` 工具卡片（默认关闭、默认仅私聊），并在「语音 → 语音识别」卡片配置 TeleAI 短语音识别（2202011）。启用的 Provider 优先于 `voice.model_name`。

- `auto_transcribe_inbound`（默认 true）仅在工具启用且工具聊天范围允许当前会话类型时生效。
- 「语音 → 语音识别」卡片提供两个 Provider：TeleAI 短语音（2202011，Base64 PCM 按 60 秒切片）与 MiMo ASR（`mimo-v2.5-asr`，wav/mp3 data URL）。网关主机需安装 `ffmpeg` 以解码或转换本地音频。
- 凭据保存在 `.security.yml`；流式 ASR 暂未接线。

## 边界

1.1.2 起已删除 SILK 出站：QQ 直接把 MP3 作为 `file_type=3` 语音发送，微信把 MP3 作为文件附件发送；仍不支持在 PicoClaw 内上传参考音频做音色克隆（Voice Studio 的克隆音色需在平台控制台创建后填音色 ID）、Qwen3-TTS、Qwen 内联音色设计、每条回复自动转语音，也不会自动把超长音频拆成多条语音。Telegram 直接发送 MP3 语音气泡；企业微信原生语音条所需的 MP3 → AMR 转码不在本次范围内。明确的语音请求（例如“讲个笑话”“唱个歌”）会触发 `send_tts`，但这不等同于全量自动语音。
