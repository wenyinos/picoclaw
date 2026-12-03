# 多渠道语音合成（MiMo / Qwen-Audio-TTS）实施方案

- 文档状态：已定稿（grilling 推荐项已填入），待实施审批
- 日期：2026-12-03
- 代码基线：`main@e3ab24c8`（工作区当时无未提交修改）
- 实施状态：**已在 0.8.0 实施**；发布说明见 `docs/releases/v0.8.0.md`
- 需求边界：后台独立语音页面、所有渠道统一语音开关、QQ 首批启用与验收、MiMo 三种模式、Qwen-Audio-TTS 独立协议、MP3 输出、缓存自动清理

## 1. 目的与证据分级

本方案为 PicoClaw 增加统一语音合成能力。后台可配置 Provider、完整 Base URL、模型和 API Key；消息渠道通过各自设置页显式开启语音。默认不启用任何渠道，首批只手动开启 QQ。

文档区分三类信息：

1. **当前事实**：已由当前源码或测试确认。
2. **外部实测**：2026-12-03 使用真实 Qwen-Audio-TTS 参数完成的最小调用。
3. **拟实施设计**：需要后续编码、测试和人工验收，不得提前写成已实现。

外部协议依据：

- MiMo v2.5：<https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/audio/speech-synthesis-v2.5>
- Qwen 非实时语音合成：<https://help.aliyun.com/zh/model-studio/non-realtime-tts-user-guide>
- Qwen-Audio-TTS HTTP API：<https://help.aliyun.com/zh/model-studio/qwen-audio-tts-http-api>
- QQ 富媒体消息：<https://bot.q.qq.com/wiki/develop/api-v2/server-inter/message/rich-media.html>

## 2. 已确认的产品决策

1. Provider 预设包含：
   - `mimo`
   - `qwen-audio-tts`
2. 两个 Provider 使用独立 HTTP 适配器，不共用原始请求体、鉴权或响应解析。
3. 不使用 Qwen3-TTS，不把它与 Qwen-Audio-TTS 混为同一协议。
4. 不接入音色克隆。
5. MiMo 支持三种调用模式：
   - 预置音色 `preset`
   - 风格指令 `style`
   - 音色设计 `design`
6. Qwen-Audio-TTS 本期预留并实现预置音色、风格指令所需的独立协议；不套用 MiMo 的内联音色设计。
7. 输出统一为 MP3，不使用 WAV 中转，不增加 FFmpeg 或其他转码依赖。
8. Base URL、模型名、API Key 均由后台配置；运行时不固定模型名。
9. Qwen 使用公共地址，不生成带 Workspace ID 的主机。
10. 不做多 Endpoint 猜测或失败后的备用协议重试。
11. 后台新增独立“语音”页面。
12. 每个渠道设置页展示语音开关；全部默认关闭，QQ 由用户手动开启。
13. 不支持媒体发送的渠道显示开关但置灰，并说明原因。
14. 前端置灰不是安全边界，运行时仍必须检查渠道开关和实际发送能力。
15. 缓存复用统一 MediaStore TTL，并补齐 TTS 孤儿 MP3 清理。

## 3. 当前实现与差距

### 3.1 当前已有基础

- `pkg/audio/tts/tts.go`：TTS Provider 选择、音频落盘和 MediaStore 注册。
- `pkg/audio/tts/mimo_tts.go`：MiMo Chat Completions 请求和 Base64 音频解析。
- `pkg/audio/tts/openai_tts.go`：现有 OpenAI 兼容路径；本方案不删除。
- `pkg/tools/integration/tts_send.go`：`send_tts` 工具。
- `pkg/agent/agent_init.go`：工具注册。
- `pkg/agent/pipeline_execute.go`：工具结果转换为出站媒体。
- `pkg/channels/qq/qq.go`：QQ `/files` 上传和 `msg_type=7` 发送。
- `pkg/media/store.go`：媒体引用、引用计数、TTL 清理。
- `pkg/config/config_channel.go`：所有渠道共享的公共配置结构。
- `web/frontend/src/components/channels/channel-config-page.tsx`：所有渠道共享的设置页外壳。

### 3.2 当前差距

1. MiMo 默认模型仍为旧值，且只有单条 `assistant` 消息，没有风格指令和音色设计。
2. 没有独立的 Qwen-Audio-TTS Provider。
3. 没有语音专用后台配置结构和页面。
4. `send_tts` 只有文本与文件名参数。
5. 没有渠道级语音授权。
6. QQ 只解析 WAV/OGG 时长，MP3 会降级为 `file_type=4` 文件卡片。
7. MediaStore 已清理已注册媒体，但进程异常退出后留下的未注册 TTS 文件没有孤儿清理。
8. Launcher 工具目录没有承担全局语音设置；本方案由独立语音页负责，不重复添加另一套全局开关。

## 4. 范围与非目标

### 4.1 本期范围

- 双 Provider 配置与工厂。
- MiMo 三种模式。
- Qwen-Audio-TTS 原生非流式协议。
- 全局语音设置 API 与 React 页面。
- 渠道公共 `voice_enabled` 与共享开关。
- `send_tts` 请求级授权门禁。
- 所有实现媒体发送能力的渠道复用统一出站链路。
- QQ MP3 原生语音条。
- TTS 缓存自动清理。
- 自动化契约测试、后台构建、QQ 真人机器人验收。
- 仓库文档和文档站同步。

### 4.2 非目标

- 音色克隆。
- Qwen3-TTS。
- Qwen 独立音色设计资源管理 API。
- 所有回复自动转语音。
- Provider 故障时自动切换另一个 Provider。
- MP3 之外的输出格式。
- 流式播放、实时语音通话。
- ASR 行为改造。
- 数据库结构变更。
- 为 IRC、MQTT、接收专用 Webhook 等没有媒体发送能力的渠道虚构语音能力。
- 本期不新增后台“测试调用”按钮；真实调用由受控验收执行，页面保存不触发外部合成。

## 5. 总体架构

```text
后台语音页
├─ 全局 send_tts 开关
├─ active_provider
├─ MiMo 配置档案
├─ Qwen-Audio-TTS 配置档案
└─ 媒体缓存策略
          ↓
渠道设置页
├─ voice_enabled（默认 false）
└─ voice_capable（能力提示，不支持则置灰）
          ↓
send_tts
├─ 从可信工具上下文取得 channel/chat
├─ 检查全局开关
├─ 检查渠道 voice_enabled
├─ 检查渠道实际 MediaSender 能力
└─ 合并页面默认值与单次工具参数
          ↓
Provider Factory
├─ MiMo Adapter
│  ├─ preset/style/design
│  ├─ /chat/completions
│  └─ Base64 MP3
└─ Qwen-Audio-TTS Adapter
   ├─ preset/style
   ├─ /services/audio/tts/SpeechSynthesizer
   └─ audio.url 下载 MP3
          ↓
统一 SynthesisResult
├─ io.ReadCloser
├─ .mp3 / audio/mpeg
└─ 可选 final_text_preview
          ↓
MediaStore
          ↓
渠道 SendMedia
├─ QQ：MP3 时长解析 → file_type=3 → msg_type=7
└─ 其他渠道：现有原生语音或音频附件语义
```

安全原则：任一授权或配置检查失败时，不调用外部 Provider、不生成音频、不写临时文件。

## 6. 配置设计

### 6.1 保留旧配置

保留现有 `voice.model_name`、`voice.tts_model_name`、`voice.echo_transcription` 等字段，不删除任何已发布 JSON 字段。

新直接配置只有 `active_provider` 非空且对应档案完整时才激活；缺省 `active_provider=""`，继续使用旧 `voice.tts_model_name + model_list` 路径。页面可以在 GET 响应中提供预设建议值，但这些建议值不得作为运行时隐藏默认值。保存语音页时不自动删除旧字段，也不自动改写旧模型条目。

必须增加上一版本 `config.json` 仍能加载、默认语音关闭的回归测试。

### 6.2 新配置结构

建议在 `VoiceConfig` 下新增 `tts` 配置，两个 Provider 档案分别保存，切换活动 Provider 不丢失另一套设置：

```json
{
  "voice": {
    "tts_model_name": "",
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
      "enabled": false
    },
    "media_cleanup": {
      "enabled": true,
      "max_age_minutes": 30,
      "interval_minutes": 5
    }
  }
}
```

以上模型和音色是**可编辑预设值**，不是运行时隐藏默认值。运行时必须从已保存配置取得非空值；缺少 Base URL、模型或密钥时明确报配置错误。

`sample_rate` 本期固定展示为 24000，不开放任意值编辑；后续如需扩展必须单独增加校验。

### 6.3 密钥存储

API Key 使用 `SecureString`，由现有配置机制写入 `.security.yml`，权限沿用 0600：

```yaml
voice:
  tts:
    providers:
      mimo:
        api_key: "由用户填写"
      qwen-audio-tts:
        api_key: "由用户填写"
```

约束：

- `config.json` 不保存明文密钥。
- GET API 只返回 `api_key_set`。
- PUT 省略 `api_key` 表示保留原值。
- 非空 `api_key` 表示替换。
- 只有显式 `clear_api_key=true` 才清除。
- 日志、错误、测试输出不得包含密钥。
- 不把密钥放进 Base URL、查询参数或 Qwen 音频下载请求。

### 6.4 渠道公共字段

在 `config.Channel` 增加：

```go
VoiceEnabled bool `json:"voice_enabled,omitempty" yaml:"-"`
```

所有旧配置缺省为 `false`。QQ 也只有用户保存 `voice_enabled=true` 后才可用：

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

该示例表示手动开启后的用户配置，不是仓库默认值。

## 7. Provider 配置与 Base URL 契约

### 7.1 通用约束

- 只接受绝对 `http/https` URL。
- 不允许 userinfo、query 或 fragment。
- 保存时去除首尾空白和一个末尾 `/`，随后按严格规则校验。
- 不自动补 `/v1`。
- 不猜测 Origin 后尝试其他路径。
- 不在 Provider 之间自动故障切换。
- 外部 API 返回 4xx/5xx 时向用户返回明确错误，不静默换协议。

### 7.2 MiMo

用户填写完整 Base URL，例如：

```text
https://api.xiaomimimo.com/v1
```

Base URL 必须带非空版本或 API 路径；空 path、`/` 或已经以 `/chat/completions` 结尾都直接报错，避免猜测版本或重复拼接。

唯一合成 Endpoint：

```text
<Base URL>/chat/completions
```

请求头：

```text
api-key: <configured api key>
Content-Type: application/json
```

不会尝试 `/audio/speech`，也不会自动追加其他版本路径。

### 7.3 Qwen-Audio-TTS

后台预置完整 Base URL：

```text
https://dashscope.aliyuncs.com/compatible-mode/v1
```

允许用户编辑主机，但 URL path 必须严格为 `/compatible-mode/v1`；不生成 Workspace 主机。

该 Provider 的唯一协议映射是：

```text
配置 Base URL：
https://dashscope.aliyuncs.com/compatible-mode/v1

实际唯一 Endpoint：
https://dashscope.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer
```

实现方式：仅在 Base URL path 精确等于 `/compatible-mode/v1` 时，将其替换为固定 `/api/v1/services/audio/tts/SpeechSynthesizer`，保留配置的 scheme 和 host。

这是一步确定性协议转换，不是请求失败后的兜底。每次合成只发一个合成请求：

- 不请求 `/audio/speech`。
- 不请求 `/chat/completions`。
- 不请求带 Workspace ID 的地址。
- 不尝试多个路径。
- Base URL 不符合上述形式时直接拒绝保存或启动合成。

请求头：

```text
Authorization: Bearer <configured api key>
Content-Type: application/json
```

## 8. Provider 内部接口

保留现有 `TTSProvider`，避免破坏旧 OpenAI 兼容路径。以增加方式引入请求级接口：

```go
type SynthesisRequest struct {
    Mode                string
    Text                string
    Voice               string
    Style               string
    VoiceDescription    string
    OptimizeTextPreview *bool
}

type SynthesisResult struct {
    Stream          io.ReadCloser
    FileExt         string
    ContentType     string
    FinalTextPreview string
}
```

`OptimizeTextPreview=nil` 表示未指定并继承页面默认值；非 nil 表示单次显式覆盖，包括显式 `false`。Provider 收到的是合并后的确定值，不能再用布尔零值把显式 `false` 误判为未传。

MiMo 和 Qwen-Audio-TTS 分别实现自己的请求级合成方法；旧 `Synthesize(ctx, text)` 作为兼容入口，使用已保存的 Provider 默认值。

约束：

- 请求对象每次调用独立创建。
- 不把单次 mode/style/text 写回 Provider 字段。
- 不共享可变的“上次请求”状态。
- 原始 HTTP 请求和响应类型放在各自 Provider 文件，不抽象成统一 `map[string]any` 协议。
- 公共层只处理标准 MP3 结果。
- MiMo Base64 解码后与 Qwen 下载后都校验真实 MPEG Layer III 内容，不相信扩展名或响应头声明。
- JSON 响应上限为 10 MiB，解码或下载后的音频上限为 20 MiB；超限即失败并清理。
- MiMo 与 Qwen 合成超时均为 120 秒，Qwen 音频下载超时为 60 秒；超时后不切换路径、格式或 Provider。
- 错误响应体只保留有界、脱敏的诊断信息，不能回显密钥或完整签名 URL。
- 不支持的模式返回明确 `ErrUnsupportedMode`。

## 9. MiMo 三种模式

### 9.1 预置音色 `preset`

模型使用 `providers.mimo.model`：

```json
{
  "model": "<configured model>",
  "messages": [
    {"role": "assistant", "content": "<text>"}
  ],
  "audio": {
    "voice": "<configured or per-call voice>",
    "format": "mp3"
  },
  "stream": false
}
```

### 9.2 风格指令 `style`

模型仍使用 `providers.mimo.model`：

```json
{
  "model": "<configured model>",
  "messages": [
    {"role": "user", "content": "<style>"},
    {"role": "assistant", "content": "<text>"}
  ],
  "audio": {
    "voice": "<configured or per-call voice>",
    "format": "mp3"
  },
  "stream": false
}
```

风格指令放在 `user`；目标文本放在 `assistant`。文本中的官方音频标签原样保留。

### 9.3 音色设计 `design`

模型使用独立的 `providers.mimo.design_model`：

```json
{
  "model": "<configured design model>",
  "messages": [
    {"role": "user", "content": "<voice description>"},
    {"role": "assistant", "content": "<text>"}
  ],
  "audio": {
    "format": "mp3",
    "optimize_text_preview": true
  },
  "stream": false
}
```

规则：

- `voice_description` 必填。
- 不发送 `audio.voice`。
- `optimize_text_preview=true` 时允许省略 `assistant` 文本。
- `final_text_preview` 作为可选响应处理，缺失不影响音频发送。
- 不把音色设计模型回退为预置模型。

### 9.4 音色与模型可编辑

页面提供官方音色建议，但输入框可编辑，不使用硬编码白名单阻止兼容代理或新增音色。只校验非空和长度边界，服务端不接受的模型/音色由 Provider 返回明确错误。

## 10. Qwen-Audio-TTS 协议

### 10.1 请求

```json
{
  "model": "<configured model>",
  "input": {
    "text": "<text>",
    "voice": "<configured or per-call voice>",
    "format": "mp3",
    "sample_rate": 24000,
    "instruction": "<optional style>"
  }
}
```

- 不发送 `messages`。
- 不发送 MiMo 的 `audio` 请求对象。
- `instruction` 为空时省略。
- 不使用 SSE，非流式请求不发送 `X-DashScope-SSE: enable`。
- Qwen 音色设计是独立资源 API，本期不把 `design` 模式映射到 `instruction`。

### 10.2 响应与下载

非流式官方响应以 `output.audio.url` 为主，`output.audio.data` 通常为空。

处理顺序：

1. 检查 HTTP 状态和结构化错误。
2. 读取 `request_id`、`finish_reason` 和 `output.audio.url`。
3. URL 缺失时返回错误，不访问其他 Endpoint。
4. 立即下载音频，不把 24 小时临时 URL 直接交给 QQ。
5. 下载请求不携带 Provider API Key。
6. 只允许 `http/https`，限制重定向次数、下载超时和响应大小。
7. 使用 `io.LimitedReader` 等方式限制读取，拒绝超限和截断文件。
8. 校验实际内容为 MPEG Layer III，不仅相信扩展名或 Content-Type。
9. 写入 MediaStore 临时文件并注册为 `.mp3 / audio/mpeg`。
10. 任一步失败都删除部分文件。

## 11. `send_tts` 工具设计

### 11.1 参数

| 参数 | 规则 |
|---|---|
| `text` | 预置/风格必填；MiMo 设计开启文本优化时可省略 |
| `mode` | `preset/style/design`，缺省使用活动 Provider 的页面默认值 |
| `voice` | 单次覆盖默认 Voice ID |
| `style` | 风格指令；单次覆盖页面默认值 |
| `voice_description` | MiMo 设计模式使用 |
| `optimize_text_preview` | 仅 MiMo 设计模式 |
| `filename` | 保留现有可选参数，最终扩展名强制规范为 `.mp3` |

合并顺序：单次工具参数 > 活动 Provider 页面默认值 > 严格内置安全默认值。安全默认值只包含 `mode=preset` 和输出 MP3，不包含隐藏 Base URL、模型、密钥或 Voice ID。

Qwen 收到 `design` 时返回不支持，不自动改用 MiMo。

### 11.2 调用语义

本期保持显式 `send_tts` 工具调用：

- 渠道语音开关表示“允许使用语音”，不是“每条回复必须语音”。
- 不增加 `auto_tts`。
- 保留当前文本与音频都发送的行为，避免语音失败或不可播放时丢失文本。
- MiMo 自动文本优化且有 `final_text_preview` 时，文本消息使用预览；有原文但没有预览时使用原文。
- 自动优化省略原文且响应没有预览时，不发送空文本，音频仍正常发送。
- 长文本不在本期自动拆成多条语音。

### 11.3 硬门禁

工具执行前依次检查：

1. 工具上下文存在可信 channel/chat。
2. `tools.send_tts.enabled=true`。
3. 活动 Provider 配置完整且能创建。
4. `channel_list[channel].voice_enabled=true`。
5. 当前渠道实例实际实现 `MediaSender`。

任一失败均在合成前返回明确错误。模型参数不能指定可信渠道、覆盖开关或传入 `force`。

保留通用 Tool 接口，不为了门禁新增全局服务层。由宿主向 `SendTTSTool` 注入读取当前配置和渠道能力的回调。

## 12. 渠道能力与默认状态

### 12.1 UI 能力提示

渠道目录响应增加 `voice_capable`：

- `true`：页面允许切换语音开关。
- `false`：仍展示开关，但置灰并显示原因。

能力清单以当前适配器是否实现媒体发送为基础。QQ 为 `true`；IRC、MQTT 等没有媒体发送能力的渠道为 `false`。

### 12.2 运行时事实源

UI 清单只用于提示。运行时通过实际渠道实例的 `MediaSender` 断言再次确认，因此即使用户手工修改 JSON，也不能让不支持的渠道获得语音能力。

### 12.3 默认与热加载

- 所有渠道 `voice_enabled=false`。
- 全局 `tools.send_tts.enabled=false`。
- QQ 只能由用户显式开启。
- 配置重载不得把旧缺省值解释为开启。
- 语音页和渠道页保存后沿用现有 restart-required 提示，不宣称运行中 Gateway 已自动应用。

## 13. QQ MP3 语音发送

### 13.1 当前问题

MiMo/Qwen 输出 `audio/mpeg`，而 `qqAudioDurationFormat` 当前只识别 WAV/OGG，导致 `outboundMediaType` 返回 `file`，最终上传为 `file_type=4`。

### 13.2 纯 Go 解析器

修改 `pkg/channels/qq/audio_duration.go`：

- 识别 `audio/mpeg`、`audio/mp3` 和 `.mp3`。
- 跳过 ID3v2。
- 流式顺序解析 MPEG 1/2/2.5 Layer III 帧。
- 按帧采样数累计时长，支持 CBR 与 VBR。
- 不整文件读入内存。
- 对非法帧、截断和无法确认时长返回 `ok=false`。
- 不调用 FFmpeg，不新增第三方依赖。

### 13.3 上传与降级

```text
本地 MP3 且时长 <= 60 秒
→ file_type=3
→ 二进制上传带 file_name
→ msg_type=7
→ QQ 语音条

无法解析或时长 > 60 秒
→ file_type=4
→ 文件卡片
```

本期超过 60 秒保持文件降级，不自动分段。上传和发送失败必须反馈给工具结果，不能把文件降级当作平台已接受 MP3 的证据。

Qwen 音频必须先下载到本地 MediaStore，不能直接走 QQ 远程 URL 分支；否则既有时长不可知，又会受临时 URL 有效期影响。

## 14. 缓存与自动清理

### 14.1 复用现有机制

现有默认：

```text
tools.media_cleanup.enabled=true
max_age_minutes=30
interval_minutes=5
```

TTS 文件显式使用 `CleanupPolicyDeleteOnCleanup`。成功注册后由 MediaStore 管理；合成、下载、写盘或注册失败时立即删除临时文件。

### 14.2 孤儿文件清理

在现有 MediaStore cleaner 中增加受限扫描，不新建第二个后台调度器：

- 仅扫描 `media.TempDir()` 中 `tts-*.mp3`。
- 仅处理普通文件，不跟随符号链接。
- 仅处理未注册且超过 MaxAge 的文件。
- 已注册文件继续走引用计数与 TTL。
- 不删除其他前缀，不整目录 `RemoveAll`。
- 启动和周期扫描共用同一实现。
- 日志只记录数量与错误原因。

## 15. 后台 API

新增：

```text
GET /api/voice/config
PUT /api/voice/config
```

### 15.1 GET

返回：

- 全局开关。
- 活动 Provider。
- 两个 Provider 的非敏感配置。
- 每个 Provider 的 `api_key_set`。
- 各自支持的模式。
- 缓存设置。
- 活动 Provider 的本地 `ready/reason` 状态。

GET 不发起外部合成，不返回密钥，不声称外部服务在线。

### 15.2 PUT

校验：

- Provider 必须是受支持 ID。
- Base URL 符合该 Provider 的唯一规则。
- 活动 Provider 的模型、Voice ID 和密钥在启用时必填。
- MiMo `design` 作为默认模式时，`design_model` 与音色设计描述必填。
- MiMo `style` 作为默认模式时，默认风格指令必填。
- Qwen 默认模式只允许 `preset/style`；默认 `style` 时要求默认指令非空，默认或单次 `design` 都直接拒绝。
- 清理开启时 MaxAge 和 Interval 必须大于零。
- 非活动档案允许保留为草稿，但已填写 URL 仍须语法合法。

保存使用现有 `LoadConfig/SaveConfig` 与安全文件机制，保证配置和安全文件中的其他字段不丢失。

## 16. 前端页面

### 16.1 独立语音页

新增路由、API 客户端和页面组件，导航增加“语音”。页面包含：

1. 全局启用开关。
2. Provider 预设选择。
3. 当前 Provider 的 Base URL、模型、API Key。
4. MiMo 的独立设计模型和三种默认模式。
5. Qwen 的 Voice ID、默认风格指令和固定 24000 Hz/MP3 展示。
6. 可编辑 Voice 输入，附官方建议值。
7. 缓存清理设置。
8. 本地配置就绪状态与模型/密钥缺失提示。
9. 保存、错误和 restart-required 反馈。

API Key 使用密码输入框；已配置时占位提示“留空保持不变”，不回显旧值。

不新增前端依赖，不改 `package.json` 或锁文件。

### 16.2 渠道共享开关

修改 `channel-config-page.tsx`：

- 在共享页面外壳增加“允许语音”开关。
- `voice_enabled` 加入公共配置键集合。
- `addChannelCommonConfig` 始终返回布尔值。
- 所有具体表单和 GenericForm 自动获得相同行为。
- 不支持渠道置灰并链接到说明。
- 全局未配置时提供跳转语音页的提示，但允许先保存渠道偏好。

## 17. 安全与隐私

- API Key 只写入 `.security.yml`，不进入仓库、日志、响应或音频 URL。
- 文本只在全局与渠道均授权后发送给活动 Provider。
- Provider 失败不自动切换，避免把内容发送到用户未选择的另一服务。
- Qwen 下载 URL 来自 Provider 响应，不接受模型提供的任意下载地址。
- 下载不带 Authorization，不转发 Cookie。
- 限制响应大小、读取时间、重定向和文件类型。
- 不在日志记录合成文本、音色描述、音频正文或完整签名 URL。
- 配置 API 不执行外部测试调用。
- 记忆内容的读取权限不自动等于 TTS 外发授权；工具只合成当前明确请求的文本，不主动读取长期记忆用于语音。

## 18. 测试计划

### 18.1 配置与安全

- 上一版本无新字段的 `config.json` 可加载。
- 所有渠道和全局语音默认关闭。
- 双 Provider 档案切换不丢失配置。
- API Key 写入 `.security.yml`，不出现在 `config.json` 和 GET 响应。
- 留空保留、替换、显式清除密钥。
- 非法 Base URL、缺模型、缺密钥有明确错误。
- 保存后重载字段一致。

### 18.2 Provider 契约

使用 `httptest.Server`，不访问真实服务：

- MiMo 三种模式的模型、消息角色和音频参数。
- Qwen 只请求固定原生 Endpoint。
- 公共 Base URL 精确映射，不生成 Workspace 主机。
- Qwen 请求没有 `messages`，MiMo 请求没有 Qwen `input`。
- Qwen `instruction` 和 24000 Hz。
- Base64、音频 URL、缺失字段、非 200、超时、超限、错误内容类型。
- 并发不同模式不串用请求状态。
- 活动 Provider 失败不会调用另一个 Provider。

### 18.3 工具与渠道门禁

- 全局关闭时 Provider 零调用。
- 渠道默认关闭时 Provider 零调用。
- 仅 QQ 开启时其他渠道仍零调用。
- 手工把不支持渠道设为 true 仍被运行时拒绝。
- 单次参数覆盖默认值，Qwen design 返回不支持。
- 保留文本与媒体结果。

### 18.4 QQ MP3

合成可控 fixture：

- CBR、VBR、ID3v2。
- 60 秒整与超过 60 秒。
- 非法头、截断、未知时长。
- `file_type=3/4`、`file_name`、Base64 和 `msg_type=7`。
- 群聊与 C2C 使用各自上传 Endpoint。

### 18.5 缓存

- 新文件保留，过期文件删除。
- 未注册孤儿与已注册文件分别处理。
- 非 TTS 文件、目录、符号链接不误删。
- 下载和写盘失败无残留。
- Start/Stop 幂等，扫描间隔可控。

### 18.6 后台与前端

- API GET/PUT、校验、密钥语义和配置保存测试。
- `pnpm run lint`、`pnpm run build`。
- 必要时 `pnpm run format`，不运行会写文件的 `check` 代替只读检查。
- 人工检查语音页、所有渠道页、置灰状态、保存重载和重启提示。

## 19. 真实验收记录与后续验收

### 19.1 已完成外部实测

2026-12-03 使用用户提供的 Qwen-Audio-TTS 参数完成最小真实调用，未在文档记录密钥：

- Workspace 兼容主机上的 `/audio/speech`：404。
- Workspace 兼容主机上的 `/chat/completions`：400。
- 公共 `https://dashscope.aliyuncs.com/compatible-mode/v1/audio/speech`：404。
- 公共 `https://dashscope.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer`：200。
- 返回 `finish_reason=stop` 和音频 URL。
- 下载后经 `file` 与 `ffprobe` 验证：MP3、MPEG Layer III、24000 Hz、单声道、约 160 kbps、2.616 秒、52411 字节。

同一日使用另一组用户提供的 MiMo 参数完成四次真实非流式调用，未在文档记录密钥：

| 模式 | Model ID | 结果 | 音频验证 |
|---|---|---|---|
| 预置音色 | `mimo-v2.5-tts` | HTTP 200，Base64 解码成功 | MP3，24 kHz 单声道，2.24 秒，16872 字节 |
| 风格指令 | `mimo-v2.5-tts` | HTTP 200，接受 `user` 风格与 `assistant` 文本 | MP3，24 kHz 单声道，3.68 秒，26208 字节 |
| 音色设计 | `mimo-v2.5-tts-voicedesign` | HTTP 200，不传 `voice` | MP3，24 kHz 单声道，5.44 秒，27936 字节 |
| 设计并优化文本 | `mimo-v2.5-tts-voicedesign` | HTTP 200，省略 `assistant`，真实返回 97 字符 `final_text_preview` | MP3，24 kHz 单声道，30.88 秒，190488 字节 |

四次 MiMo 音频均为 MPEG Layer III，标称约 64 kbps。测试证明请求和音频契约可用；风格是否符合指令、设计音色是否符合描述仍需人工试听，未测试音色克隆。

这些结果只证明指定参数下的真实 Provider 协议可用，不代表 PicoClaw 已接入，也不代表 QQ 已验收。

### 19.2 实施后人工验收

- MiMo 三种模式分别生成可播放 MP3。
- Qwen 预置音色与风格指令分别生成可播放 MP3。
- 只开启 QQ 时，其他渠道无法触发合成。
- QQ 群聊与 C2C 均显示可播放语音条，而非文件卡片。
- 全局关闭时 QQ 开关打开也不能合成。
- 长音频按设计降级文件。
- 缩短测试 TTL 后验证缓存清理，不操作真实用户数据库。

## 20. 实施拆分

每个阶段独立提交，一次一件事；超过变更预算时先提交范围、依赖、风险、回滚与验证点。

1. **配置基础**：新 Voice/Provider 结构、SecureString、渠道公共字段、旧配置兼容测试。
2. **Provider 请求抽象**：增加请求级接口，保持旧 TTSProvider 可用。
3. **MiMo v2.5**：三种模式、可编辑模型与音色、契约测试。
4. **Qwen-Audio-TTS**：公共 Base URL 固定映射、原生请求、URL 下载与测试。
5. **工具门禁**：默认值合并、全局与渠道授权、能力检查。
6. **QQ MP3**：纯 Go 时长解析、上传文件名、群/C2C 契约测试。
7. **缓存**：TTS 生命周期与孤儿清理。
8. **后台 API**：语音 GET/PUT 与测试。
9. **前端**：独立语音页、导航、i18n、渠道共享开关。
10. **文档**：配置示例、用户指南、QQ 文档、仓库与站点同步。

## 21. 验证命令

Go：

```sh
go test -tags 'goolm stdjson' \
  ./pkg/config ./pkg/audio/tts ./pkg/tools/integration \
  ./pkg/channels ./pkg/channels/qq ./pkg/media ./pkg/agent \
  ./web/backend/api -count=1 -timeout=120s

go build -tags 'goolm stdjson' ./...
```

如涉及并发请求状态，再使用兼容环境：

```sh
CGO_ENABLED=1 go test -race -tags 'goolm stdjson' \
  ./pkg/audio/tts ./pkg/tools/integration -count=1 -timeout=5m
```

前端（工作目录 `web/frontend`）：

```sh
pnpm run lint
pnpm run build
pnpm run format
```

文档：

```sh
git --no-pager diff --check
make lint-docs
cd site && npm run build
```

## 22. 回滚与兼容

- 在当前支持新字段的代码版本内，优先通过 `tools.send_tts.enabled=false` 和各渠道 `voice_enabled=false` 停止功能。
- Provider 配置互不影响旧模型调用和旧 `voice.tts_model_name`。
- 代码按阶段提交，可逐阶段 revert。
- 回滚到不认识新字段的旧二进制前，必须恢复变更前配置备份；只把新开关设为 false 不足以避免旧版严格未知字段校验失败。
- 不涉及数据库迁移、记忆 Schema、支付或认证逻辑。
- 不提交、不推送、不打 tag、不触发 Release，除非用户另行明确授权。

## 23. Grilling 审查记录

用户授权审查时直接采用推荐方案，因此未重复弹出已经由用户委托回答的选择题。

### 第 1 轮：调用与配置边界

| 问题 | 已采用的推荐决策 |
|---|---|
| 渠道开关是否强制所有回复自动语音 | 否；只授权 `send_tts`，不新增 `auto_tts` |
| Provider 是否互相容灾 | 否；双档案、单活动 Provider，失败即报错 |
| 模型与音色是否锁死白名单 | 否；提供建议值但允许编辑 |
| 是否保留文本 | 是；文本与音频都发送 |
| QQ 长音频是否自动分段 | 本期不分段，超过 60 秒降级文件 |
| 旧配置是否自动迁移 | 否；`active_provider` 缺省为空，显式保存后才使用新配置 |

### 第 2 轮：响应、错误和页面决策

| 问题 | 已采用的推荐决策 |
|---|---|
| 如何区分优化参数未传与显式 false | 使用可空布尔，合并后再交给 Provider |
| 自动优化无原文时发送什么文本 | 优先 `final_text_preview`，无原文和预览则不发送空文本 |
| Qwen 默认模式如何约束 | 显式 `preset/style`；默认 style 要求指令，design 拒绝 |
| 非 MP3、超限或超时是否换协议 | 否；清理并报错，不换格式、Provider 或 Endpoint |
| 是否新建缓存调度器 | 否；复用 MediaStore cleaner |
| 保存页面是否自动测试外部 API | 否；只保存配置，真实调用需要显式授权 |
| 是否同时改造 ASR | 否；本期只管理 TTS 与缓存 |

审查后追加的硬性修正：

- Qwen 档案补充 `default_mode`。
- 请求层使用 `*bool` 表达文本优化覆盖语义。
- 明确 `final_text_preview` 与文本消息的关系。
- 补充响应大小、音频大小、超时和真实 MP3 校验。
- 明确 MiMo 空 path 与完整 Endpoint 输入均不自动兜底。
- 将 MiMo 四次真实调用证据与主观试听验收分开记录。

**Frontier 结论：本方案没有遗留的静默假设或未决设计分支。文档可以进入实施审批；这不构成修改业务代码、真实配置或触发外部服务的授权。**
