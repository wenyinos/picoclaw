# 🔧 工具配置

> 返回 [README](../project/README.zh.md)

PicoClaw 的工具配置位于 `config.json` 的 `tools` 字段中。

## 目录结构

```json
{
  "tools": {
    "web": {
      ...
    },
    "mcp": {
      ...
    },
    "exec": {
      ...
    },
    "cron": {
      ...
    },
    "skills": {
      ...
    }
  }
}
```

## 工具聊天范围

每个工具卡片现在有**私聊**和**群聊**两个独立开关；`enabled` 由两者推导（任一开启即启用）。群聊开关同时覆盖 group/public/channel 类会话。

```json
"write_file": {
  "enabled": true,
  "chat_scope": { "private": true, "group": false }
}
```

- 默认：除硬件工具（`i2c`、`spi`、`serial`）、可选 CLI 集成（`bilibili`、`xiaohongshu`）以及可选的图片生成与语音识别工具（`generate_image`、`transcribe_audio`）默认关闭外，其余工具默认开启。
- 强制仅私聊（群聊开关锁定不可开）：`exec`、`run_program`、`find_skills`、`install_skill`、`mcp` 及其 discovery 工具、`zhihu_knowledge`、`zhihu_tools`。
- 文件、媒体、消息、搜索、定时任务等其余工具默认私聊 + 群聊可用；仍需满足渠道能力、密钥和工具自身门禁。
- `memory` 工具不在工具卡片中，仍按记忆受众规则在群聊/公开渠道只返回共享内容。

## 敏感数据过滤

在将工具结果发送给 LLM 之前，PicoClaw 可以从输出中过滤敏感值（API 密钥、令牌、密码）。这可以防止 LLM 看到自己的凭据。

详细说明请参阅[敏感数据过滤](../security/sensitive_data_filtering.zh.md)。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `filter_sensitive_data` | bool | `true` | 启用/禁用过滤 |
| `filter_min_length` | int | `8` | 触发过滤的最小内容长度 |

## Web 工具

Web 工具用于网页搜索和抓取。

### Web Fetcher
用于抓取和处理网页内容的通用设置。

| 配置项              | 类型   | 默认值        | 描述                                                                                   |
|---------------------|--------|---------------|----------------------------------------------------------------------------------------|
| `enabled`           | bool   | true          | 启用网页抓取功能。                                                                     |
| `fetch_limit_bytes` | int    | 10485760      | 抓取网页负载的最大大小，单位为字节（默认 10MB）。                                      |
| `format`            | string | "plaintext"   | 抓取内容的输出格式。选项：`plaintext` 或 `markdown`（推荐）。                          |

在配置 Schema `3` 中，`tavily` 使用 `api_keys`（数组）；单数 `api_key` 属于未知字段，会被严格配置校验拒绝。`deepseek_search` 使用单数 `api_key`；`zhihu_search` 使用 `access_secret`。

### DeepSeek 搜索

使用 [DeepSeek 搜索 API](https://api-docs.deepseek.com/zh-cn/guides/search/)，以 Bearer Token 认证；`count` 范围为 1–50。它支持文本搜索以及图片搜索（`text_to_image` 以文搜图、`image_to_image` 以图搜图）；同一份 `tools.web.deepseek_search` 配置同时供 `web_search` 与 `send_image` 使用。

| 配置项        | 类型   | 默认值                                      | 描述                     |
|---------------|--------|---------------------------------------------|--------------------------|
| `enabled`     | bool   | false                                       | 启用 DeepSeek 搜索       |
| `api_key`     | string | -                                           | DeepSeek API 密钥        |
| `base_url`    | string | `https://api.deepseek.com/v1/tools/search`  | DeepSeek 搜索 API 地址   |
| `max_results` | int    | 10                                          | 最大结果数               |

```json
{
  "tools": {
    "web": {
      "deepseek_search": {
        "enabled": true,
        "api_key": "YOUR_DEEPSEEK_API_KEY",
        "max_results": 10
      }
    }
  }
}
```

### 知乎全网搜索

知乎全网搜索调用[知乎全网搜索 API](https://developer.zhihu.com/docs?key=global_search)，使用 Access Secret 作为 Bearer Token，并携带 `X-Request-Timestamp` 请求头。`range` 参数会转换为 `publish_time` 过滤条件；上游接口单次最多返回 20 条，`web_search` 工具统一限制为 10 条。

| 配置项          | 类型   | 默认值                                                     | 描述                         |
|-----------------|--------|------------------------------------------------------------|------------------------------|
| `enabled`       | bool   | false                                                      | 启用知乎全网搜索             |
| `access_secret` | string | -                                                          | 知乎开放平台生成的 Access Secret |
| `base_url`      | string | `https://developer.zhihu.com/api/v1/content/global_search`  | 知乎全网搜索 API 地址        |
| `max_results`   | int    | 10                                                         | 最大结果数                   |

```json
{
  "tools": {
    "web": {
      "zhihu_search": {
        "enabled": true,
        "access_secret": "YOUR_ZHIHU_ACCESS_SECRET",
        "max_results": 10
      }
    }
  }
}
```

### Tavily

| 配置项        | 类型   | 默认值 | 描述                              |
|---------------|--------|--------|-----------------------------------|
| `enabled`     | bool   | false  | 启用 Tavily 搜索                  |
| `api_keys`    | string[] | -    | 一个或多个 Tavily API Key，用于轮换 |
| `base_url`    | string | -      | 自定义 Tavily API 基础 URL        |
| `max_results` | int    | 5      | 最大结果数                        |

### SerpAPI

SerpAPI 同时支持网页搜索（Google 引擎）和图片搜索（Google Images）。配置 API Key 前默认关闭。SerpAPI 仅用于文本图片搜索；以图搜图由 DeepSeek 搜索提供。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `enabled` | bool | false | 为 `web_search` 和 `send_image` 启用 SerpAPI |
| `api_key` | string | - | SerpAPI API Key |
| `base_url` | string | `https://serpapi.com/search.json` | SerpAPI 搜索 Endpoint |
| `max_results` | int | 10 | 单次最大结果数 |

```json
{
  "tools": {
    "web": {
      "serpapi": {
        "enabled": true,
        "api_key": "YOUR_SERPAPI_KEY",
        "max_results": 10
      }
    }
  }
}
```

生产环境建议把 Key 放到 `.security.yml`：

```yaml
web:
  serpapi:
    api_key: "YOUR_SERPAPI_KEY"
```

### 其他 Web 设置

| 配置项                   | 类型     | 默认值 | 描述                                           |
|--------------------------|----------|--------|-------------------------------------------------|
| `prefer_native`          | bool     | true   | 优先使用 provider 原生搜索而非配置的搜索引擎    |
| `private_host_whitelist` | string[] | `[]`   | 允许 Web 抓取的私有/内部主机白名单              |

## 媒体工具

### 入站图片限制

入站图片在完整解码前会先读取头部尺寸，并执行单图 4000 万像素、每轮累计 8000 万像素的预算。任一超限都会直接拒绝，不会退回原图。未知或不在白名单的格式同样拒绝；原有的源文件字节、单条数量与模型副本预算继续生效。

### `send_image`

`send_image` 处理明确的图片请求，例如“发个图片”“来张猫图”“发个表情包”，也支持以图搜图。它在 auto 模式下搜索 Tavily、SerpAPI 和/或 DeepSeek 搜索的图片结果，把第一张可用位图下载到 `<workspace>/media/`，登记到媒体存储，并作为当前会话的回复发送。配置多个 Provider 时，每次请求随机决定先试哪个；先试的失败或没有可下载图片时，再回退到另一个。工具默认启用。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.send_image.enabled` | bool | `true` | 启用图片搜索/发送工具 |

- 查询模式与 `web_search` 共用 `tools.web.tavily`、`tools.web.serpapi` 和 `tools.web.deepseek_search`，不要再配置图片专用 Key；至少启用其中一个 Provider 并填写凭证。直接传入 `url` 时不需要搜索。
- 以图搜图使用 `image` 参数，且仅支持 DeepSeek 搜索（`image_to_image`）。`image` 接受公网 `http(s)` 图片 URL、`media://` 引用或 workspace 内本地图片路径；本地图片以标准 Base64（不带 `data:` 前缀）提交，路径权限沿用 `load_image` 的 `restrict_to_workspace` / `allow_read_paths`（包含入站媒体临时目录）。DeepSeek 接受 JPEG、PNG、GIF、WebP，单张最大 32 MiB（同时受 agent `max_media_size` 限制），单边 10–8192 px；可选 `query` 作为辅助检索文本。`url` 与 `image` 互斥，`kind="sticker"` 不能与 `image` 同时使用。
- `kind="sticker"` 会给查询追加表情包提示；GIF/WebP 候选排在前面，但最终以最先成功下载的图片为准。表情包仍然是普通图片文件；当前没有原生表情消息 API 或内置表情包库。
- 最多同时下载 5 张候选图片；单张超时 10 秒，整体调用上限仍为 60 秒。
- 只接受 JPEG、PNG、GIF、静态 WebP、BMP，拒绝 SVG 与动画 WebP（搜索下载时自动回退其他候选）。静态 WebP/BMP 解码基于 `golang.org/x/image`；BMP 送入模型前强制转码为 JPEG；默认上限为 agent 的 `max_media_size`（20 MB）。
- 生成图片使用 `generate-image-*` 缓存前缀，可在「工具 → 图片生成 → 图片缓存 → 清理图片缓存」手动清理（`POST /api/tools/image-cache/clean`），仅删除超过一分钟的普通 `generate-image-*` 图片文件，不影响 `send-image-*` 与 `tts-*.mp3` 缓存。
- 下载文件使用 `send-image-*` 缓存前缀。现有的 `tools.media_cleanup` 定时任务会删除过期注册文件和残留的 `send-image-*` 孤儿文件；默认最大保留 30 分钟，每 5 分钟扫描一次。
- 当前渠道必须实现媒体发送。LINE 不声明真实出站媒体能力；工具会在下载图片前返回明确错误，而不是发送文本占位。

### `generate_image`

`generate_image` 根据文本提示词通过已配置的图片生成 Provider 生成图片，经媒体存储登记后作为当前会话回复发送。**默认关闭**，默认仅私聊可用（`chat_scope.private=true`、`chat_scope.group=false`）。启用的 Provider 必须配置凭据。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `tools.generate_image.enabled` | bool | `false` | 启用图片生成工具 |
| `tools.generate_image.chat_scope.private` | bool | `true` | 允许私聊使用 |
| `tools.generate_image.chat_scope.group` | bool | `false` | 允许群聊/公开渠道使用 |
| `tools.generate_image.active_provider` | string | `teleai` | 使用的 Provider 配置（`teleai` 或 `agnes`） |

工具参数（`additionalProperties: false`）：

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `prompt` | string | 是 | 描述待生成图片的文本提示词 |
| `aspect_ratio` | string | 否 | `1:1`、`9:16`、`16:9`、`4:3`、`3:4`、`2:3`、`3:2` 之一，默认 `1:1` |
| `count` | integer | 否 | 生成张数 1–4，默认 `1` |
| `quality` | string | 否 | `normal`、`highres`、`midres`、`lowres` 之一，默认 `normal` |

Provider 配置字段（`tools.generate_image.providers.<id>`）：

| 字段 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `base_url` | string | `https://api-maas.teleai.com.cn` | Provider API 地址 |
| `submit_path` | string | `/aipaas/mllm/v1/aiGeneratedImage/multimodal` | 提交接口路径 |
| `query_path` | string | `/aipaas/lm/v1/asyncResult/query` | 异步结果查询路径 |
| `file_base_url` | string | `https://api-maas.teleai.com.cn/aipaas-file/lm` | 相对结果路径的前缀地址 |
| `model` | string | `Xing-Image2.0` | 模型标识 |
| `task_id` | int | `10001` | TeleAI Provider 任务编号 |
| `size` | string | `2K` | Agnes 输出尺寸档位（`1K`、`2K`、`3K`、`4K`） |
| `timeout_seconds` | int | `600` | 从提交开始的总轮询超时（秒，范围 60–1800） |
| `poll_interval_seconds` | int | `3` | 轮询间隔（秒，范围 1–10） |
| `download_timeout_seconds` | int | `120` | 单张图片下载超时（秒） |

默认预置两个 Provider：`teleai`（异步 Xing-Image2.0，提交 + 轮询 + 文件前缀）与 `agnes`（`agnes-image-2.5-flash`，同步 `POST https://apihub.agnes-ai.cn/v1/images/generations`，使用 `size` + `ratio` 与 `extra_body.response_format`），通过 `active_provider` 切换。

调用图片 Provider 前，Agent 运行时会先用当前 Agent 文本模型执行一次快速、无工具的提示词润色：识别简短需求中提到的实体（例如鹈鹕、秦始皇）并展开为具体的外形特征、场景、构图、光线与风格，同时保留用户原始意图。该调用限定 20 秒 / 600 tokens，结果会归一化并截断至 2000 字符，失败时自动回退原始提示词；在发起生图请求前，运行时会先把最终提示词回复到原渠道（10 秒超时，发送失败仅记录警告，不阻断生图）。无需额外配置。

凭据（`api_key`、可选 `app_id`）不会写入 `config.json`，而是保存到 `.security.yml`（0600）。由于 `tools` 在配置结构中是 YAML inline，安全文件使用顶层工具键而非嵌套的 `tools:`：

```yaml
generate_image:
  providers:
    teleai:
      api_key: "YOUR_TELEAI_API_KEY"
      app_id: "YOUR_TELEAI_APP_ID"
    agnes:
      api_key: "YOUR_AGNES_API_KEY"
```

```json
{
  "tools": {
    "generate_image": {
      "enabled": false,
      "chat_scope": { "private": true, "group": false },
      "active_provider": "teleai",
      "providers": {
        "teleai": {
          "base_url": "https://api-maas.teleai.com.cn",
          "submit_path": "/aipaas/mllm/v1/aiGeneratedImage/multimodal",
          "query_path": "/aipaas/lm/v1/asyncResult/query",
          "file_base_url": "https://api-maas.teleai.com.cn/aipaas-file/lm",
          "model": "Xing-Image2.0",
          "task_id": 10001,
          "timeout_seconds": 600,
          "poll_interval_seconds": 3,
          "download_timeout_seconds": 120
        },
        "agnes": {
          "base_url": "https://apihub.agnes-ai.cn",
          "submit_path": "/v1/images/generations",
          "model": "agnes-image-2.5-flash",
          "size": "2K",
          "timeout_seconds": 360,
          "download_timeout_seconds": 120
        }
      }
    }
  }
}
```

### `transcribe_audio`

`transcribe_audio` 使用已配置的语音 Provider 转写公网音频 URL 或 workspace 内音频文件，并将文本返回给模型；默认不发送聊天消息。工具**默认关闭**且默认仅私聊可用（`chat_scope.private=true`、`chat_scope.group=false`）。

默认预置两个可选 Provider，通过 `active_provider` 切换：

- **teleai** — TeleAI 短语音识别（2202011）：直接接受 Base64 PCM，不需要公网文件 URL。PicoClaw 用 `ffmpeg` 将本地音频解码为 16 kHz/16 bit/单声道 PCM，按 60 秒切片提交并合并文本。
- **mimo** — MiMo ASR（`mimo-v2.5-asr`）：OpenAI 兼容 `/chat/completions`，以 `input_audio` data URL 提交（wav/mp3，Base64 上限 10 MB）。非 wav/mp3 音频用 `ffmpeg` 转为 wav；`asr_options.language` 支持 `auto`/`zh`/`en`。

本地文件与入站自动转写要求网关主机安装 `ffmpeg`。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `tools.transcribe_audio.enabled` | bool | `false` | 启用语音转文字工具 |
| `tools.transcribe_audio.chat_scope.private` | bool | `true` | 允许私聊使用 |
| `tools.transcribe_audio.chat_scope.group` | bool | `false` | 允许群聊/公开渠道使用 |
| `tools.transcribe_audio.auto_transcribe_inbound` | bool | `true` | 工具启用时自动转写入站音频 |
| `tools.transcribe_audio.active_provider` | string | `teleai` | 使用的 Provider 配置 |

工具参数（`additionalProperties: false`；`url` 与 `path` 二选一）：

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `url` | string | 否 | 公网 HTTP(S) 音频地址；下载到本地后再解码 |
| `path` | string | 否 | workspace 内音频文件 |
| `hotwords` | string[] | 否 | 热词列表（最多 500） |
| `enable_punctuation` | boolean | 否 | 标点开关；Provider 默认开启 |
| `enable_itn` | boolean | 否 | 逆文本归一化开关；Provider 默认开启 |
| `enable_s2t` | boolean | 否 | 繁体中文输出开关 |

Provider 配置字段（`tools.transcribe_audio.providers.<id>`）：

| 字段 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `base_url` | string | `https://api-maas.teleai.com.cn` | Provider API 地址 |
| `short_path` | string | `/aipaas/voice/v1/asr/short` | 短语音识别接口路径 |
| `model` | string | `短语音识别(2202011)` | 展示用模型名称 |
| `timeout_seconds` | int | `600` | 总操作超时（秒，60–1800） |
| `device_uuid` | string | `""` | 可选 `Device-UUID` 请求头值 |

- 短语音接口仅支持单轨 PCM，单次请求音频不超过 1 分钟、Base64 后不超过 4 MiB；PicoClaw 将解码后的 PCM 按 60 秒切片并拼接结果。
- `file_path`、`query_path`、`stream_path`、`public_base_url`、`poll_interval_seconds` 仅为兼容 1.2.6 旧配置保留，短语音 Provider 会忽略它们。
- 凭据保存在 `.security.yml`（0600）的顶层 `transcribe_audio` 下（由于 `tools` 是 YAML inline）：

```yaml
transcribe_audio:
  providers:
    teleai:
      api_key: "YOUR_TELEAI_API_KEY"
      app_id: "YOUR_TELEAI_APP_ID"
```

```json
{
  "tools": {
    "transcribe_audio": {
      "enabled": false,
      "chat_scope": { "private": true, "group": false },
      "auto_transcribe_inbound": true,
      "active_provider": "teleai",
      "providers": {
        "teleai": {
          "base_url": "https://api-maas.teleai.com.cn",
          "short_path": "/aipaas/voice/v1/asr/short",
          "model": "短语音识别(2202011)",
          "timeout_seconds": 600,
          "device_uuid": ""
        },
        "mimo": {
          "base_url": "https://api.xiaomimimo.com/v1",
          "model": "mimo-v2.5-asr",
          "language": "auto",
          "timeout_seconds": 600
        }
      }
    }
  }
}
```

## 知乎内容、知识库与小工具

所有知乎工具共用 `tools.web.zhihu_search.access_secret`。`tools.zhihu_site_search`/`zhihu_hotlist`/`zhihu_zhida` 只返回公共内容，可用于私聊、群聊与公开渠道；`zhihu_knowledge`/`zhihu_tools` 涉及账号私有资料或本地上传，仅私聊可用。`tools.zhihu_api.base_url` 是 **scheme + host origin**（默认 `https://developer.zhihu.com`），不是 `tools.web.zhihu_search.base_url` 的完整 endpoint；后者默认是 `.../api/v1/content/global_search`。即使把完整 URL 填入 `zhihu_api.base_url`，代码也只取 origin 再追加各 API 路径。

### `zhihu_site_search`

知乎站内搜索，返回问题、回答和文章。**默认开启（需配置 Access Secret）；私聊、群聊与公开渠道可用**（仅返回知乎公共内容）。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.zhihu_site_search.enabled` | bool | `false` | 启用知乎站内搜索 |

- 参数：`query`（必填）、`count`（1–10，默认 10）、`sort_by`（知乎 SortBy 语法，如 `VoteUpCount:desc`）。
- 与 `web_search` 的“全网搜索”不同：这里只搜索知乎站内内容；两者共用同一个 Access Secret。

### `zhihu_hotlist`

获取当前知乎热榜。**默认开启（需配置 Access Secret）；私聊、群聊与公开渠道可用**（仅返回知乎公共内容）。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.zhihu_hotlist.enabled` | bool | `false` | 启用知乎热榜 |

- 参数：`limit`（1–30，默认 30）；结果保留标题、摘要与原始链接。

### `zhihu_zhida`

调用知乎直答（非流式）。**默认开启（需配置 Access Secret）；私聊、群聊与公开渠道可用**，但会消耗 owner 账号的开放平台额度。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.zhihu_zhida.enabled` | bool | `false` | 启用知乎直答 |

- 参数：`query`（必填）、`model`（`zhida-fast-1p5`/`zhida-thinking-1p5`/`zhida-agent`，默认 `zhida-fast-1p5`）、可选 `system`。
- 接口为 `/v1/chat/completions`，固定 `stream=false`；只返回正文，不返回推理内容；提示词内最多 12000 字符。
- 受知乎租户授权与配额限制；错误按 OpenAI 风格 `error.message/code` 返回。

### `zhihu_knowledge`

读取/检索当前 Access Secret 所属账号的知乎知识库，并上传用户明确指定的单个文件。**默认开启（需配置 Access Secret）；仅私聊可用**。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.zhihu_knowledge.enabled` | bool | `false` | 启用知识库工具 |
| `tools.zhihu_api.base_url` | string | `https://developer.zhihu.com` | 知乎开放平台 Base URL |

- 动作：`list`（知识库列表）、`items`（内容分页）、`search`（RAG 检索）、`upload`（上传单个文件）。
- 复用 `tools.web.zhihu_search.access_secret`，不需要新增密钥字段；Access Secret 只放 `.security.yml`（0600），不写 `config.json`。
- 只允许查询凭证所属账号；不应自动遍历全部知识库。上传要求用户明确指定文件，只接受工作区相对路径，绝对路径、`..` 与符号链接逃逸均拒绝；单文件上限 100 MB，扩展名按知乎文档白名单。
- 列表/分页/检索结果保留标题、摘要与原始链接；检索由知乎 RAG 返回片段，不保证等于完整原文。

### `zhihu_tools`

调用知乎小工具的异步能力：PDF 解析与 PPT 生成。**默认开启（需配置 Access Secret）；仅私聊可用**。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.zhihu_tools.enabled` | bool | `false` | 启用 PDF/PPT 小工具 |

- `pdf_parse`：上传工作区内 PDF（≤100 MB）到 `/resources/v1/files`，创建解析任务并轮询；成功后下载 JSON 结果，提示词内最多 4 万字符，并把最多 20 万字符的提取文本保存到 `<workspace>/media/zhihu-pdf-*.txt`。
- `ppt_generate`：提交知乎回答/文章链接与 6–21 页页数，成功后下载 PPTX 到 `<workspace>/media/`；渠道支持文件投递时登记为媒体回复，否则返回本地路径。
- `task_status`：按 `task_kind=pdf|ppt` 与 `task_id` 查询并完成未结束任务。轮询超时不会自动重试创建任务；返回的 `task_id` 可直接恢复。
- 创建任务使用 `Idempotency-Key`，同一参数重复调用返回同一任务。小工具 PDF/PPT 共享每日额度（普通 10 次/天、低额度 2 次/天，任务成功才计费）；`30001`/`30002`/`40003` 等错误码原样返回，不静默重试。
- 不支持任意主机路径上传、知识库创建/删除、PPT/PDF 自动语音或图片触发。

## Bilibili 与小红书 CLI 工具

这两个可选工具封装本机安装的命令行程序（PicoClaw 不分发 Python 代码）。两者**默认禁用**，在工具页中若未在 `PATH` 找到对应命令则显示为阻塞（`requires_bili_cli` / `requires_xhs_cli`）。

| 配置项 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `tools.bilibili.enabled` | bool | `false` | 启用 `bilibili` 工具 |
| `tools.xiaohongshu.enabled` | bool | `false` | 启用 `xiaohongshu` 工具 |

- 命令行需单独安装：`uv tool install bilibili-cli` 提供 `bili`；`uv tool install xiaohongshu-cli` 提供 `xhs`。工具先在 `PATH` 查找，再按当前进程用户 home 回退到用户级 uv 目录（`$XDG_BIN_HOME`、`~/.local/bin`、`~/.local/share/uv/tools/bin`），因此 systemd user 服务使用最小 `PATH` 时也可直接工作，无需写入机器相关绝对路径；这些目录也会追加到子进程 `PATH`。使用 `bilibili audio` 的默认切分模式时，还需选装 PyAV：`uv tool install 'bilibili-cli[audio]'`（`no_split=true` 不需要 `av`）。不需要浏览器、Camoufox、Xvfb、ffmpeg 或其他系统软件包。
- 若安装后仍提示找不到 CLI（例如服务运行账号的 home 与安装用户不同），请按实际路径在 `/usr/local/bin` 创建系统级链接：`sudo ln -s ~/.local/bin/bili /usr/local/bin/bili`、`sudo ln -s ~/.local/bin/xhs /usr/local/bin/xhs`。
- 登录凭证由 CLI 自行保存（`~/.bilibili-cli/credential.json` 与 `~/.xiaohongshu-cli/cookies.json`，目录 0700、文件 0600）。PicoClaw 仅在用户选择 `login` 且 `method=cookies`、传入粘贴的 Cookie 时写入这些文件。
- `login` 的 `method=qrcode` 会把二维码 PNG 发到当前聊天，并让 CLI 在后台继续轮询（最长约 4 分钟）；结束后只在该聊天发固定通知，不唤醒模型。同一时间只允许一个登录/扫码进程。
- 聊天范围：只读动作（`status`、`whoami`、搜索/内容/信息流/资料等读取动作）在私聊和群聊均可用；`login`、`logout` 及所有写动作（点赞/投币/三连/取消关注/发动态/删动态/音频，以及小红书互动与发布动作）在群聊中被拒绝。
- 删除/取消关注类动作（`unfollow`、`dynamic-delete`、`delete`、`delete-comment`）需要 `confirm=true`，之后以非交互方式调用 CLI。
- 本地文件参数只接受 workspace 相对路径；绝对路径、`~`、`..` 和符号链接逃逸都会被拒绝。`bilibili` 的 `audio` 输出固定写在 `<workspace>/media/bilibili-audio-*`。
- Cookie 值、二维码 URL 和已保存凭证不会出现在工具结果或日志中。粘贴 Cookie 会经过模型工具参数，仅在可接受会话历史保存该值时使用 `method=cookies`。

## Workspace 工具

### `search_files`

`search_files` 不经过 shell 搜索 workspace 的路径或文件内容。`mode="glob"` 支持 `**/*.go` 等路径模式；`mode="grep"` 使用 Go/RE2 正则，并可用 `include` 限定文件。它遵守读取限制，跳过二进制文件、符号链接和常见依赖/构建目录。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.search_files.enabled` | bool | `true` | 启用 workspace 文件搜索 |

### `download_file`

`download_file` 把公开 http(s) URL 下载到 workspace。它启用 SSRF 防护、重定向限制和 agent `max_media_size` 上限；目标文件已存在时默认拒绝，只有 `overwrite=true` 才覆盖。`overwrite=false` 使用原子 no-replace 创建：并发写入只能有一个成功，权限或 I/O 错误不会被误报为“文件已存在”。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.download_file.enabled` | bool | `true` | 启用 URL 下载到 workspace |

### `question`

`question` 向用户提出多选问题，并等待同一会话的下一条匹配回复。所有渠道都发送编号纯文本，用户回复编号（也接受自由文本）。待回答问题绑定同一 session、channel、chat，15 分钟后过期。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.question.enabled` | bool | `true` | 启用编号多选追问 |

### `todo`

`todo` 创建或替换会话级任务清单，状态为 `pending`、`in_progress`、`completed`、`cancelled`。最多一个 `in_progress`。任务清单对模型可见，但不是长期记忆，重启后清空。

| 配置项 | 类型 | 默认值 | 描述 |
|--------|------|--------|------|
| `tools.todo.enabled` | bool | `true` | 启用会话任务清单 |

## Exec 工具

Exec 工具用于执行 shell 命令。

| 配置项 | 类型 | 默认值 | 描述 |
|---|---|---|---|
| `enabled` | bool | true | 启用 exec 工具 |
| `allow_remote` | bool | true | 是否允许非 internal 渠道（private/group/public）进入工具；仍受 `allowed_chat_kinds` 限制 |
| `allowed_chat_kinds` | array | `["private"]` | 只接受 `private`；`group`/`public` 永久禁用 |
| `allow_network` | bool | true | 是否允许隔离后的 exec 进程访问网络；设为 `false` 才启用网络隔离 |
| `isolation` | string | `preferred` | `preferred`、`required` 或 `off` |
| `maintenance_paths` | array | [] | 私聊维护脚本可写的绝对路径（例如外部 memory DB 目录） |
| `enable_deny_patterns` | bool | true | 启用默认危险命令拦截 |
| `custom_deny_patterns` | array | [] | 自定义拒绝模式（正则表达式） |

### 禁用 Exec 工具

要完全禁用 `exec` 工具，请将 `enabled` 设置为 `false`：

**通过配置文件：**
```json
{
  "tools": {
    "exec": {
      "enabled": false
    }
  }
}
```

**通过环境变量：**
```bash
PICOCLAW_TOOLS_EXEC_ENABLED=false
```

> **注意：** 禁用后，代理将无法执行 shell 命令。这也会影响 Cron 工具运行计划 shell 命令的能力。

### 功能说明

- **`enable_deny_patterns`**：设为 `false` 可完全禁用默认的危险命令拦截模式
- **`custom_deny_patterns`**：添加自定义拒绝正则模式；匹配的命令将被拦截

### 默认拦截的命令模式

默认情况下，PicoClaw 会拦截以下危险命令：

- 根目录删除：`rm -rf /`、`rm -rf /*`（workspace 内的递归删除允许）
- Windows 删除：`del /f/q`、`rmdir /s`
- 磁盘操作：`format`、`mkfs`、`diskpart`、`dd if=`、写入 `/dev/sd*`
- 系统操作：`shutdown`、`reboot`、`poweroff`
- 命令替换：`$()`、`${}`、反引号
- 管道到 shell：`| sh`、`| bash`
- 权限提升：`sudo`、`chown`
- 进程控制：`pkill`、`killall`、`kill -9`
- 远程操作：`curl | sh`、`wget | sh`、`ssh`
- 包管理：`apt`、`yum`、`dnf`、`npm install -g`、`pip install --user`
- 容器：`docker run`、`docker exec`
- Git：`git push`、`git force`
- 其他：`eval`、`source *.sh`

### workspace 权限与 memory 保护

workspace 内部允许常规文件管理：`rm -rf`、`chmod` 以及链式删除不再被全局拒绝。守卫仍会拒绝离开 workspace：先展开 `~`、`$HOME`、`$PWD`，拒绝裸 `/` 与裸 `..`，并校验 `cd`/`pushd`/`popd` 以及 `git -C`、`make -C`、`tar -C`、`env -C` 等目录参数。符号链接会先解析再做边界判断。

`<workspace>/memory`（以及自定义 `memory.db_path` 所在目录）受保护。脚本可以用 `sqlite3` 修改数据，但通过 `rm`/`rmdir`/`unlink`/`shred`/`truncate`、`mv`、覆盖写（`cp`、`install`、`tee`、重定向、`sed -i`）、`find -delete`、`rsync` 写入该目录、内嵌 `sh -c` 或 Python `rmtree` 直接删除或替换文件会被拒绝。父目录（包括 workspace 根）同样视为受保护，因此 workspace 根下的 `rm -rf .` 与 `rm -rf *` 都会被拒绝。这是命令级防护，不是内核沙箱。

### 已知架构限制

exec 守卫仅验证发送给 PicoClaw 的顶层命令。它**不会**递归检查该命令启动后由构建工具或脚本生成的子进程。

以下工作流在初始命令被允许后可以绕过直接命令守卫：

- `make run`
- `go run ./cmd/...`
- `cargo run`
- `npm run build`

这意味着守卫对于拦截明显危险的直接命令很有用，但它**不是**未审查构建管道的完整沙箱。如果你的威胁模型包括工作区中的不受信任代码，请使用更强的隔离措施，如容器、虚拟机或围绕构建和运行命令的审批流程。

### 私聊脚本策略与隔离

deny list 是尽力而为的误操作保护，**不是沙箱**。引号、变量展开、脚本、构建工具和子进程都可以绕过它。真正的边界是 chat kind 策略和子进程隔离 profile。

- `private` 私聊默认允许：Pico Web、Telegram 私聊、QQ C2C 等直接会话。
- `group` 与 `public` 永久拒绝；不存在重新开启群聊脚本的配置开关。
- 外部渠道缺失 chat kind 时按 `public` 处理并拒绝。
- `tools.exec.isolation=preferred` 在 bwrap 可用时使用严格 profile；bubblewrap 缺失时记录醒目告警并回退，`required` 则失败关闭。
- Linux 严格 profile 将 `PICOCLAW_HOME` 设为只读，workspace（含 `memory/memory.db`）可写，并默认允许网络；设为 `allow_network=false` 才关闭网络。
- `maintenance_paths` 仅用于私聊维护脚本必须写的绝对路径；不要添加 `/`、`$HOME` 或整个 `PICOCLAW_HOME`。

默认 `memory.db_path=memory/memory.db` 位于 workspace 内，因此私聊可以直接维护：

```sh
sqlite3 memory/memory.db "PRAGMA integrity_check;"
```

如果 `memory.db_path` 指向 workspace 外，需要把其目录加入 `maintenance_paths`，否则 exec 会拒绝。修改前使用 `.backup` 或 `VACUUM INTO`，修改后运行 `picoclaw memory audit`/`recovery-status`。

### 配置示例

```json
{
  "tools": {
    "exec": {
      "allow_remote": true,
      "allowed_chat_kinds": ["private"],
      "allow_network": true,
      "isolation": "preferred",
      "maintenance_paths": [],
      "enable_deny_patterns": true,
      "custom_deny_patterns": [
        "\\brm\\s+-r\\b",
        "\\bkillall\\s+python"
      ]
    }
  }
}
```

## Run Program 工具

`run_program` 使用结构化 argv 执行 allowlist 中的程序，绝不经过 shell。默认开启，但仅允许私聊（`allowed_chat_kinds` 固定为 private，group/public 永久拒绝）。它适合 `git status`、`sqlite3` 等日常操作，但它仍是同 UID 进程，必须使用严格隔离 profile。

| 配置项 | 类型 | 默认值 | 描述 |
|---|---|---|---|
| `enabled` | bool | false | 启用工具 |
| `allow_remote` | bool | true | 是否允许非 internal 渠道；仍受 `allowed_chat_kinds` 限制 |
| `allowed_chat_kinds` | array | `["private"]` | 只接受 `private`；group/public 永久禁用 |
| `allow_network` | bool | true | 是否允许程序访问网络 |
| `isolation` | string | `preferred` | `preferred`、`required` 或 `off` |
| `timeout_seconds` | int | 60 | 单次执行超时 |
| `allowed_programs` | object | {} | 程序名到允许的首个参数的映射；`"*"` 允许任意参数，`[]` 只允许无参数 |

示例：

```json
{
  "tools": {
    "run_program": {
      "enabled": true,
      "allow_remote": true,
      "allowed_chat_kinds": ["private"],
      "allow_network": true,
      "isolation": "preferred",
      "timeout_seconds": 60,
      "allowed_programs": {
        "git": ["status", "diff", "log"],
        "sqlite3": ["*"]
      }
    }
  }
}
```

`run_program` 的参数直接传给程序，`|`、`;`、`$()` 只是普通参数，不会被 shell 解释。allowlist 只限制入口，不代表程序本身安全。需要 shell 脚本时使用 `exec`，两者都保持 private-only。

### MCP 与 workspace 边界

MCP 与 discovery 工具默认开启，但**仅私聊可用**（群聊/公开渠道拒绝）；`restrict_to_workspace` 不会检查任意 MCP 参数。请把 MCP 服务器视为宿主机代码：尽量让 stdio server 运行在隔离 profile 中，限制 server allowlist，不要把可访问宿主机的 MCP server 暴露给群聊/公开频道。MCP 不能替代文件系统沙箱。`edit_file` 与 `append_file` 是主进程内工具：`isolation` 不会包住它们，它们依赖 `restrict_to_workspace` 与 allow paths。

## Cron 工具

Cron 工具用于调度周期性任务。

| 配置项                    | 类型     | 默认值 | 描述                                                         |
|---------------------------|----------|--------|--------------------------------------------------------------|
| `enabled`                 | bool     | true   | 注册面向 Agent 的 cron 工具                                  |
| `allow_command`           | bool     | true   | 允许无需额外确认的 shell 命令任务（不是硬禁用开关）          |
| `command_allowed_remotes` | string[] | []     | 允许创建命令任务的远程渠道或 `channel:chat_id`；`*` 允许所有渠道，除非全部可信否则危险 |
| `exec_timeout_minutes`    | int      | 5      | 执行超时时间（分钟），0 表示无限制                           |

`allow_command: false` 不是硬禁用：调用方显式传递 `command_confirm: true` 时仍可创建命令任务；命令任务还需要内部渠道或命中 `command_allowed_remotes` 的远程渠道，且受 `tools.exec.enabled` 与命令渠道门禁约束。

<a id="mcp-tool"></a>
## MCP 工具

MCP 工具支持与外部 Model Context Protocol 服务器集成。

### 工具发现（延迟加载）

连接多个 MCP 服务器时，同时暴露数百个工具可能会耗尽 LLM 的上下文窗口并增加 API 成本。**Discovery** 功能通过默认*隐藏* MCP 工具来解决此问题。

LLM 不会加载所有工具，而是获得一个轻量级搜索工具（使用 BM25 关键词匹配或正则表达式）。LLM 需要特定功能时，它会搜索隐藏的工具库。匹配的工具随后被临时"解锁"并注入上下文中，持续配置的轮数（`ttl`）。

### 全局配置

| 配置项      | 类型   | 默认值 | 描述                                 |
|-------------|--------|--------|--------------------------------------|
| `enabled`   | bool   | false  | 全局启用 MCP 集成                    |
| `discovery` | object | `{}`   | 工具发现配置（见下文）               |
| `servers`   | object | `{}`   | 服务器名称到服务器配置的映射         |

### Discovery 配置（`discovery`）

| 配置项               | 类型 | 默认值 | 描述                                                                                                          |
|----------------------|------|--------|---------------------------------------------------------------------------------------------------------------|
| `enabled`            | bool | true   | 如果为 true，MCP 工具将被隐藏并按需通过搜索加载。如果为 false，所有工具都会被加载                             |
| `ttl`                | int  | 5      | 已发现工具保持解锁状态的对话轮数                                                                              |
| `max_search_results` | int  | 5      | 每次搜索查询返回的最大工具数                                                                                  |
| `use_bm25`           | bool | true   | 启用自然语言/关键词搜索工具（`tool_search_tool_bm25`）。**警告**：比正则搜索消耗更多资源                       |
| `use_regex`          | bool | false  | 启用正则模式搜索工具（`tool_search_tool_regex`）                                                              |

> **注意：** 如果 `discovery.enabled` 为 `true`，你**必须**启用至少一个搜索引擎（`use_bm25` 或 `use_regex`），
> 否则应用程序将无法启动。

### 单服务器配置

| 配置项     | 类型   | 必需     | 描述                               |
|------------|--------|----------|------------------------------------|
| `enabled`  | bool   | 是       | 启用此 MCP 服务器                  |
| `type`     | string | 否       | 传输类型：`stdio`、`sse`、`http`   |
| `command`  | string | stdio    | stdio 传输的可执行命令             |
| `args`     | array  | 否       | stdio 传输的命令参数               |
| `env`      | object | 否       | stdio 进程的环境变量               |
| `env_file` | string | 否       | stdio 进程的环境文件路径           |
| `url`      | string | sse/http | `sse`/`http` 传输的端点 URL        |
| `headers`  | object | 否       | `sse`/`http` 传输的 HTTP 头        |

### 传输行为

- 如果省略 `type`，传输方式将自动检测：
    - 设置了 `url` → `sse`
    - 设置了 `command` → `stdio`
- `http` 和 `sse` 都使用 `url` + 可选的 `headers`。
- `env` 和 `env_file` 仅应用于 `stdio` 服务器。
- 自定义 `headers` 绑定到配置的 origin。跳转到其他 scheme/host/port 会被拒绝；跳转或 transport 层请求到其他 origin 时不会收到配置的 headers。
- 关闭时 manager 先标记 closed，再等待在途工具调用。新调用返回 `manager is closed`；在途调用有短暂的限时排空（默认 2 秒），随后关闭服务器连接。超过截止时间返回 `mcp manager close timed out`，不会无限挂起。

### 配置示例

#### 1) Stdio MCP 服务器

```json
{
  "tools": {
    "mcp": {
      "enabled": true,
      "servers": {
        "filesystem": {
          "enabled": true,
          "command": "npx",
          "args": [
            "-y",
            "@modelcontextprotocol/server-filesystem",
            "/tmp"
          ]
        }
      }
    }
  }
}
```

#### 2) 远程 SSE/HTTP MCP 服务器

```json
{
  "tools": {
    "mcp": {
      "enabled": true,
      "servers": {
        "remote-mcp": {
          "enabled": true,
          "type": "sse",
          "url": "https://example.com/mcp",
          "headers": {
            "Authorization": "Bearer YOUR_TOKEN"
          }
        }
      }
    }
  }
}
```

#### 3) 启用工具发现的大规模 MCP 设置

*在此示例中，LLM 只会看到 `tool_search_tool_bm25`。它将仅在用户请求时动态搜索并解锁 Github 或 Postgres 工具。*

```json
{
  "tools": {
    "mcp": {
      "enabled": true,
      "discovery": {
        "enabled": true,
        "ttl": 5,
        "max_search_results": 5,
        "use_bm25": true,
        "use_regex": false
      },
      "servers": {
        "github": {
          "enabled": true,
          "command": "npx",
          "args": [
            "-y",
            "@modelcontextprotocol/server-github"
          ],
          "env": {
            "GITHUB_PERSONAL_ACCESS_TOKEN": "YOUR_GITHUB_TOKEN"
          }
        },
        "postgres": {
          "enabled": true,
          "command": "npx",
          "args": [
            "-y",
            "@modelcontextprotocol/server-postgres",
            "postgresql://user:password@localhost/dbname"
          ]
        },
        "slack": {
          "enabled": true,
          "type": "slack",
          "command": "npx",
          "args": [
            "-y",
            "@modelcontextprotocol/server-slack"
          ],
          "env": {
            "SLACK_BOT_TOKEN": "YOUR_SLACK_BOT_TOKEN",
            "SLACK_TEAM_ID": "YOUR_SLACK_TEAM_ID"
          }
        }
      }
    }
  }
}
```

<a id="skills-tool"></a>
## Skills 工具

Skills 工具配置通过 ClawHub 等注册表进行技能发现和安装。

归档安装先暂存并执行资源限制。ClawHub ZIP 解压到临时暂存目录，默认限制为 1,024 个条目、展开总计 64 MiB、单条目 5 MiB、路径 512 字节、深度 32 级；符号链接、不安全路径和不支持的条目类型会被拒绝。取消或失败会删除暂存目录并保持旧安装不变，校验通过的暂存目录再原子发布。

### 注册表

| 配置项                             | 类型   | 默认值               | 描述                                 |
|------------------------------------|--------|----------------------|--------------------------------------|
| `registries.clawhub.enabled`       | bool   | true                 | 启用 ClawHub 注册表                  |
| `registries.clawhub.base_url`      | string | `https://clawhub.ai` | ClawHub 基础 URL                     |
| `registries.clawhub.auth_token`    | string | `""`                 | 可选的 Bearer 令牌，用于更高速率限制 |
| `registries.clawhub.search_path`   | string | `""`                 | 搜索 API 路径                        |
| `registries.clawhub.skills_path`   | string | `""`                 | Skills API 路径                      |
| `registries.clawhub.download_path` | string | `""`                 | 下载 API 路径                        |
| `registries.clawhub.timeout`       | int    | 0                    | 请求超时时间（秒），0 = 默认         |
| `registries.clawhub.max_zip_size`  | int    | 0                    | 技能 zip 最大大小（字节），0 = 默认  |
| `registries.clawhub.max_response_size` | int | 0                   | API 响应最大大小（字节），0 = 默认   |

### GitHub 集成

| 配置项           | 类型   | 默认值 | 描述                          |
|------------------|--------|--------|-------------------------------|
| `github.proxy`   | string | `""`   | GitHub API 请求的 HTTP 代理   |
| `github.token`   | string | `""`   | GitHub 个人访问令牌           |

### 搜索设置

| 配置项                     | 类型 | 默认值 | 描述                     |
|----------------------------|------|--------|--------------------------|
| `max_concurrent_searches`  | int  | 2      | 最大并发技能搜索请求数   |
| `search_cache.max_size`    | int  | 50     | 最大缓存搜索结果数       |
| `search_cache.ttl_seconds` | int  | 300    | 缓存 TTL（秒）           |

### 配置示例

```json
{
  "tools": {
    "skills": {
      "registries": {
        "clawhub": {
          "enabled": true,
          "base_url": "https://clawhub.ai",
          "auth_token": ""
        }
      },
      "github": {
        "proxy": "",
        "token": ""
      },
      "max_concurrent_searches": 2,
      "search_cache": {
        "max_size": 50,
        "ttl_seconds": 300
      }
    }
  }
}
```

## 环境变量

所有配置选项都可以通过格式为 `PICOCLAW_TOOLS_<SECTION>_<KEY>` 的环境变量覆盖：

例如：

- `PICOCLAW_TOOLS_WEB_TAVILY_ENABLED=true`
- `PICOCLAW_TOOLS_EXEC_ENABLED=false`
- `PICOCLAW_TOOLS_EXEC_ENABLE_DENY_PATTERNS=false`
- `PICOCLAW_TOOLS_CRON_EXEC_TIMEOUT_MINUTES=10`
- `PICOCLAW_TOOLS_MCP_ENABLED=true`

注意：嵌套的映射式配置（例如 `tools.mcp.servers.<name>.*`）在 `config.json` 中配置，而非通过环境变量。

## Skills Tool

Skills 工具用于通过仓库源发现和安装 Skill，支持 ClawHub 与 GitHub。

### Registries

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `registries.clawhub.enabled` | bool | true | 是否启用 ClawHub |
| `registries.clawhub.base_url` | string | `https://clawhub.ai` | ClawHub 基础地址 |
| `registries.clawhub.auth_token` | string | `""` | ClawHub 认证令牌 |
| `registries.github.enabled` | bool | true | 是否启用 GitHub |
| `registries.github.base_url` | string | `https://github.com` | GitHub 或 GitHub Enterprise 基础地址 |
| `registries.github.auth_token` | string | `""` | GitHub 访问令牌 |
| `registries.github.proxy` | string | `""` | GitHub 请求代理 |

### 旧版 GitHub 配置

`github.*` 已废弃，建议迁移到 `registries.github.*`。当前仍保留兼容，后续可移除。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `github.base_url` | string | `https://github.com` | 已废弃 |
| `github.proxy` | string | `""` | 已废弃 |
| `github.token` | string | `""` | 已废弃 |

## 1.3.5 工具与 CLI 新增项

- **`read_office`（`tools.read_office`）**：零依赖 OOXML 文档文本提取工具，支持 workspace 内的 `.docx`、`.xlsx` 与 `.pptx`（默认上限 `50000` 字符，最高 `200000` 字符），拒绝非标准 ZIP 路径、过多条目与超大条目。
- **`web_fetch` 非 UTF-8 解码**：自动识别并将非 UTF-8 网页字符集解码为有效 UTF-8 文本。
- **持久化 `todo` 存储**：`todo` 任务持久化至 `<workspace>/state/todos.json`，不再仅保存在内存中。
- **`memory` 工具新动作与时间参数**：
  - `action=propose_commitment`（`text`，可选 `due_at`、`due_timezone`）
  - `action=list_commitments`（可选 `include_closed`）
  - `action=propose_preference`（`text`，可选 `id`、`facet`、`layer`、`value`）——在 `memory_change_plans` 中创建待 owner 审批的提案（`preference_add` / `preference_correct`）
  - 事件时间参数：`event_start`、`event_end`、`event_time_precision`、`event_timezone`
- **MCP 动态刷新与产物 TTL 清理**：支持 MCP 工具列表动态刷新，并按修改时间 TTL 清理 `<workspace>/.artifacts/mcp/` 下的过期产物。
- **无头运维 CLI 命令**：
  - `picoclaw config validate` / `picoclaw config show`
  - `picoclaw doctor`
  - `picoclaw gateway status` / `picoclaw gateway reload` / `picoclaw gateway stop`
