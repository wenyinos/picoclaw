# 语音合成

PicoClaw 1.1.0 保留全局语音合成配置页和渠道级语音授权，并修正 Telegram 的语音投递：`send_tts` 生成的 MP3 作为原生语音气泡发送，不需要转码。语音仍是显式能力：开启渠道语音不会把所有回复自动转成音频，只有模型调用 `send_tts` 工具时才合成。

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

Qwen 返回音频 URL；PicoClaw 会立即下载、校验真实 MP3 内容、写入 MediaStore，然后再交给渠道发送。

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

Voice Studio 支持 `preset` 和 `style`。请求固定使用 `format=mp3`、`sample_rate=24000`，`volume=50`、`rate=1.0`、`pitch=1.0` 为固定默认值。API 返回音频 URL；PicoClaw 会立即下载、校验真实 MP3 内容、写入 MediaStore，然后再交给渠道发送。

### OpenAI TTS（`openai`）

`openai` 接入 OpenAI 兼容的 `/audio/speech` 接口，支持 `preset` 模式，默认输出 MP3（`response_format=mp3`）。

| 字段 | 必填 | 说明 |
|---|---|---|
| Base URL | 是 | 完整 OpenAI 兼容 API Base，例如 `https://api.openai.com/v1` |
| 模型 | 是 | 可编辑，默认 `tts-1` |
| 默认音色 | 是 | 可编辑，例如 `alloy` |
| API Key | 是 | 只写，保存在 `.security.yml` |

四个 Provider 都输出 MP3。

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
          "sample_rate": 24000,
          "private_host_whitelist": [],
          "allow_private_hosts": false
        },
        "voice-studio": {
          "base_url": "https://convai-platform.aliyuncs.com",
          "model": "cosyvoice-v3-flash",
          "default_mode": "preset",
          "default_voice": "",
          "default_instruction": "",
          "instruction_mode": "custom",
          "sample_rate": 24000,
          "private_host_whitelist": [],
          "allow_private_hosts": false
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

Qwen-Audio-TTS 与 Voice Studio 返回的音频 URL 通过共享网络目的地守卫下载：初始 URL、重定向（最多 5 次）与实际拨号 IP 都会校验，私网、回环、链路本地与元数据地址默认被拒绝。自建音频服务必须显式配置 `voice.tts.providers.<id>.private_host_whitelist`（IP/CIDR）或 `allow_private_hosts: true`。这两个字段位于 `config.json`，当前语音页不提供输入控件。


## 语音识别（ASR）

PicoClaw 支持两条入站语音转文字路径：

1. **旧版 `model_list` ASR**：把 `voice.model_name` 指向一个支持 ASR 的 `model_list` 条目（ElevenLabs、Whisper 兼容或音频对话模型）。该方式见 `pkg/audio/asr/README.md`，在 `transcribe_audio` 未启用时保持不变。
2. **显式语音 Provider**：在后台「工具」启用 `transcribe_audio` 工具卡片，再到「语音 → 语音识别」卡片配置 Provider。启用后，`tools.transcribe_audio.providers.<id>` 优先于 `voice.model_name`。

默认预置三个 Provider，通过 `active_provider` 切换：

- `teleai` — TeleAI 短语音识别（2202011）：`short_path`（默认 `/aipaas/voice/v1/asr/short`）、`model`（`短语音识别(2202011)`）、可选 `device_uuid`；Base64 PCM 按 60 秒切片提交。
- `mimo` — MiMo ASR（`mimo-v2.5-asr`）：`base_url` 为 `https://api.xiaomimimo.com/v1`，`model`、`language`（`auto`/`zh`/`en`）；wav/mp3 以 data URL 提交（Base64 上限 10 MB）。
- `whisper` — OpenAI 兼容 Whisper（`/audio/transcriptions`）：可编辑 `base_url`、`model`（默认 `whisper-1`）与可选 `language`，支持 OpenAI 或兼容的自建 Whisper 接口。

公共字段：`timeout_seconds`（默认 600）。凭据（`api_key`、可选 `app_id`）保存在 `.security.yml`（0600），不写入 `config.json`。`transcribe_audio` 工具**默认关闭**且默认仅私聊可用；当前活动 Provider 未配置 API Key 时，后台卡片显示 `blocked` / `requires_asr_provider`。

### 入站自动转写

启用 `transcribe_audio` 后，只有 `tools.transcribe_audio.auto_transcribe_inbound` 为 true 且工具聊天范围允许当前会话类型（默认私聊，群聊/公开关闭）时，入站音频才会自动转写。转写结果会把 `[voice]` / `[audio]` 占位替换为 `[voice: 文本]`。设置 `voice.echo_transcription=true` 可额外发送一条 `Transcript: ...` 回执。

### 本地音频解码

短语音接口直接接受 Base64 PCM，不需要公网文件 URL。PicoClaw 用 `ffmpeg` 将本地音频解码为 16 kHz/16 bit/单声道 PCM，按 60 秒切片提交并合并文本。本地文件与入站转写要求网关主机安装 `ffmpeg`。短语音接口单次请求限制 1 分钟、Base64 后 4 MiB；更长音频会自动切片。

### 边界

- 流式 ASR **暂未接线**；短语音接口按 60 秒切片同步识别。
- `transcribe_audio` 工具默认只把文本返回给模型，不发送聊天消息。
- `file_path`、`query_path`、`stream_path`、`public_base_url`、`poll_interval_seconds` 仅为兼容 1.2.6 旧配置保留，短语音 Provider 会忽略。
- 关闭工具卡片即可停止全部语音外发请求；凭据会保留直到在后台清除。

## 输出与缓存

- 四个 Provider 均使用非流式 MP3。
- 每个合成 MP3 在入库或发送前都会做结构校验：检查 ID3v2/ID3v1 标签边界、MPEG Layer III 帧头、CBR/VBR 连续完整帧，以及 Xing/Info/VBRI 头不被截断。无效音频不会入库或投递。
- Provider HTTP 失败只返回 Provider、状态码、分类（`auth`、`rate_limit`、`transient`、`request`）与可选请求 ID，不会在错误、日志或检测接口中回显上游响应正文与密钥。
- Telegram 直接上传 MP3 并调用 `SendVoice`，不经过音频转码。
- 企业微信只把 AMR 识别为语音；MP3 和其他格式降级为文件。
- QQ 适配器解析 MP3 CBR/VBR 时长。
- 不超过 60 秒的 QQ 音频发送为语音条；超长或无法解析时降级为文件。
- 生成音频复用统一媒体清理策略；过期且未注册的 `tts-*.mp3` 也会被清理，不会删除其他媒体。
- TTS 音频保存在 `<workspace>/media`，不再写入系统临时目录。
- 语音页提供「清理音频缓存」按钮，手动删除超过 1 分钟的普通 `tts-*.mp3` 文件。手动清理与后台孤儿清理都只匹配 `tts-*.mp3` 普通文件；目录、符号链接、其他扩展名和 `.silk` 文件均保留不动。

## 1.1.0 边界

1.1.2 起已删除 SILK 出站：QQ 直接把 MP3 作为 `file_type=3` 语音发送，微信把 MP3 作为文件附件发送；仍不支持在 PicoClaw 内上传参考音频做音色克隆（Voice Studio 的克隆音色需在平台控制台创建后填音色 ID）、Qwen3-TTS、Qwen 内联音色设计、每条回复自动转语音，也不会自动把超长音频拆成多条语音。Telegram 直接发送 MP3 语音气泡；企业微信原生语音条所需的 MP3 → AMR 转码不在本次范围内。明确的语音请求（例如“讲个笑话”“唱个歌”）会触发 `send_tts`，但这不等同于全量自动语音。
