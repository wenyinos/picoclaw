# Tools Configuration

PicoClaw's tools configuration is located in the `tools` field of `config.json`.

## Directory Structure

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

## Tool chat scope

Every tool card now has separate **Private** and **Group** switches; `enabled` is derived from them (either one on means enabled). The Group switch covers group/public/channel-style chats.

```json
"write_file": {
  "enabled": true,
  "chat_scope": { "private": true, "group": false }
}
```

- Defaults: every tool is enabled except the hardware tools (`i2c`, `spi`, `serial`), the optional CLI integrations (`bilibili`, `xiaohongshu`), and the optional image-generation and speech-recognition tools (`generate_image`, `transcribe_audio`), which stay disabled.
- Hard private-only (Group switch locked off): `exec`, `run_program`, `find_skills`, `install_skill`, `mcp` and its discovery tools, `zhihu_knowledge`, `zhihu_tools`.
- File, media, message, search, cron and the remaining tools default to private + group; channel capability, credentials and tool-specific gates still apply. `generate_image` and `transcribe_audio` default to private-only (`chat_scope.private=true`, `chat_scope.group=false`) while disabled.
- The `memory` tool has no card and keeps its audience filtering in group/public chats.

## Sensitive Data Filtering

Before tool results are sent to the LLM, PicoClaw can filter sensitive values (API keys, tokens, secrets) from the output. This prevents the LLM from seeing its own credentials.

See [Sensitive Data Filtering](../security/sensitive_data_filtering.md) for full documentation.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `filter_sensitive_data` | bool | `true` | Enable/disable filtering |
| `filter_min_length` | int | `8` | Minimum content length to trigger filtering |

## Web Tools

Web tools are used for web search and fetching.

### Web Fetcher
General settings for fetching and processing webpage content.

| Config              | Type   | Default       | Description                                                                                   |
|---------------------|--------|---------------|-----------------------------------------------------------------------------------------------|
| `enabled`           | bool   | true          | Enable the webpage fetching capability.                                                       |
| `fetch_limit_bytes` | int    | 10485760      | Maximum size of the webpage payload to fetch, in bytes (default is 10MB).                     |
| `format`            | string | "plaintext"   | Output format of the fetched content. Options: `plaintext` or `markdown` (recommended).       |

In config schema `3`, `tavily` uses `api_keys` (an array). A singular `api_key` is an unknown field and fails strict config validation. `deepseek_search` uses a singular `api_key`; `zhihu_search` uses `access_secret`.

### DeepSeek Search

DeepSeek Search uses the [DeepSeek Search API](https://api-docs.deepseek.com/zh-cn/guides/search/). The key is sent as a Bearer token; `count` is limited to 1–50. It supports text search plus image search through `text_to_image` (text-to-image) and `image_to_image` (reverse image search). The same `tools.web.deepseek_search` settings power both `web_search` and `send_image`.

| Config        | Type   | Default                                  | Description                    |
|---------------|--------|------------------------------------------|--------------------------------|
| `enabled`     | bool   | false                                    | Enable DeepSeek Search         |
| `api_key`     | string | -                                        | DeepSeek API key               |
| `base_url`    | string | `https://api.deepseek.com/v1/tools/search` | DeepSeek Search API URL      |
| `max_results` | int    | 10                                       | Maximum number of results      |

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

### Zhihu Search

Zhihu Search uses the [Zhihu global search API](https://developer.zhihu.com/docs?key=global_search). Requests authenticate with an Access Secret sent as a Bearer token plus the `X-Request-Timestamp` header. The `range` argument maps to a `publish_time` filter; the `web_search` tool caps results at 10 even though the upstream API accepts up to 20.

| Config           | Type   | Default                                                   | Description                          |
|------------------|--------|-----------------------------------------------------------|--------------------------------------|
| `enabled`        | bool   | false                                                     | Enable Zhihu Search                  |
| `access_secret`  | string | -                                                         | Access Secret from the Zhihu developer console |
| `base_url`       | string | `https://developer.zhihu.com/api/v1/content/global_search` | Zhihu global search API URL          |
| `max_results`    | int    | 10                                                        | Maximum number of results            |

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

| Config        | Type   | Default | Description               |
|---------------|--------|---------|---------------------------|
| `enabled`     | bool   | false   | Enable Tavily search      |
| `api_keys`    | string[] | -     | One or more Tavily API keys for rotation |
| `base_url`    | string | -       | Custom Tavily API base URL |
| `max_results` | int    | 5       | Maximum number of results |

### SerpAPI

SerpAPI powers both web search (Google engine) and image search (Google Images).
It is disabled by default until an API key is configured. SerpAPI is used for
text image search only; reverse image search is provided by DeepSeek Search.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | false | Enable SerpAPI for `web_search` and `send_image` |
| `api_key` | string | - | SerpAPI API key |
| `base_url` | string | `https://serpapi.com/search.json` | SerpAPI search endpoint |
| `max_results` | int | 10 | Maximum results per request |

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

For production, keep the key in `.security.yml` instead:

```yaml
web:
  serpapi:
    api_key: "YOUR_SERPAPI_KEY"
```

### Additional Web Settings

| Config                   | Type     | Default | Description                                                    |
|--------------------------|----------|---------|----------------------------------------------------------------|
| `prefer_native`          | bool     | true    | Prefer provider's native search over configured search engines |
| `private_host_whitelist` | string[] | `[]`    | Private/internal hosts allowed for web fetching                |

### `web_search` Tool Parameters

At runtime, the `web_search` tool accepts the following parameters:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `query` | string | yes | Search query string |
| `count` | integer | no | Number of results to return. Default: `10`, max: `10` |
| `range` | string | no | Optional time filter: `d` (day), `w` (week), `m` (month), `y` (year) |

If `range` is omitted, PicoClaw performs an unrestricted search. Tavily maps it to `time_range`; SerpAPI maps it to `tbs=qdr:*`; DeepSeek appends an `after:YYYY-MM-DD` query operator.

### Example `web_search` Call

```json
{
  "query": "ai agent news",
  "count": 10,
  "range": "w"
}
```

## Media Tools

### Inbound image limits

Before an inbound image is fully decoded, PicoClaw reads its header dimensions and enforces a 40-megapixel per-image ceiling and an 80-megapixel cumulative budget per turn. An image that exceeds either limit is rejected instead of falling back to the original file. Unknown or non-whitelisted formats are rejected, and the existing source-byte, per-message count and model-copy budgets still apply.

### `send_image`

`send_image` handles explicit requests such as "发个图片", "来张猫图", or
"发个表情包". It searches Tavily, SerpAPI, and/or DeepSeek Search image results
in auto mode, downloads the first usable raster image into `<workspace>/media/`,
registers it in the media store, and sends it to the active chat as the reply.
When multiple providers are configured it randomizes which one is tried first
and falls back to the next if that provider fails or returns no downloadable
image. The tool is enabled by default.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.send_image.enabled` | bool | `true` | Enable the image search/send tool |

- Query mode uses the same `tools.web.tavily`, `tools.web.serpapi`, and
  `tools.web.deepseek_search` providers as `web_search`; do not configure
  separate image-search keys. At least one provider must be enabled with its
  API key. A direct `url` argument works without search.
- Reverse image search uses the `image` argument and is supported only by
  DeepSeek Search (`image_to_image`). `image` accepts a public `http(s)` image
  URL, a `media://` reference, or a workspace-local image path. Local images are
  submitted as standard Base64 without a `data:` prefix; path access follows
  `load_image` rules (`restrict_to_workspace` / `allow_read_paths`, including
  inbound media temp files). DeepSeek accepts JPEG, PNG, GIF, and WebP up to
  32 MiB (also bounded by the agent `max_media_size`) with a single-edge limit
  of 10–8192 px. The optional `query` acts as
  auxiliary retrieval text. `url` and `image` are mutually exclusive, and
  `kind="sticker"` cannot be combined with `image`.
- `kind="sticker"` appends a sticker hint to the query; GIF/WebP candidates are
  placed first, but the first successfully downloaded image wins. Stickers are
  still ordinary image files; there is no native sticker message API or built-in
  sticker library.
- Up to five candidates are downloaded concurrently. Each image has a 10-second
  timeout; the whole call remains capped at 60 seconds.
- Only JPEG, PNG, GIF, WebP (static), and BMP are accepted. SVG and animated WebP are rejected (falling back to other candidates). BMP images are transcoded to JPEG before model input; static WebP/BMP decoding uses `golang.org/x/image`. The default maximum is the agent `max_media_size` (20 MB).
- Generated images use the `generate-image-*` cache prefix and can be removed from **Tools → Image Generation → Image cache → Clean image cache** (`POST /api/tools/image-cache/clean`), which only removes regular `generate-image-*` image files older than one minute; `send-image-*` and `tts-*.mp3` caches are left untouched.
- Downloaded files use the `send-image-*` cache prefix. The existing
  `tools.media_cleanup` schedule removes expired registered files and stale
  `send-image-*` orphans; defaults are 30 minutes maximum age and a 5-minute
  scan interval.
- The active channel must implement media delivery. LINE does not declare real outbound media capability; the tool rejects it with an explicit error before downloading an image, rather than sending a text placeholder.

### `generate_image`

`generate_image` creates images from a text prompt through the configured image-generation Provider, stores them through the media store, and sends them to the active chat as the reply. It is **disabled by default** and defaults to private-only (`chat_scope.private=true`, `chat_scope.group=false`). The active Provider must have a credential configured.

| Setting | Type | Default | Meaning |
|---------|------|---------|---------|
| `tools.generate_image.enabled` | bool | `false` | Enable the image-generation tool |
| `tools.generate_image.chat_scope.private` | bool | `true` | Allow in private chats |
| `tools.generate_image.chat_scope.group` | bool | `false` | Allow in group/public chats |
| `tools.generate_image.active_provider` | string | `teleai` | Provider profile used for generation (`teleai` or `agnes`) |

Tool parameters (`additionalProperties: false`):

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `prompt` | string | yes | Text prompt describing the image to generate |
| `aspect_ratio` | string | no | One of `1:1`, `9:16`, `16:9`, `4:3`, `3:4`, `2:3`, `3:2`; default `1:1` |
| `count` | integer | no | Number of images, 1–4; default `1` |
| `quality` | string | no | One of `normal`, `highres`, `midres`, `lowres`; default `normal` |

Provider profile fields (`tools.generate_image.providers.<id>`):

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `base_url` | string | `https://api-maas.teleai.com.cn` | Provider API origin |
| `submit_path` | string | `/aipaas/mllm/v1/aiGeneratedImage/multimodal` | Submission endpoint path |
| `query_path` | string | `/aipaas/lm/v1/asyncResult/query` | Async result polling path |
| `file_base_url` | string | `https://api-maas.teleai.com.cn/aipaas-file/lm` | Base URL prepended to relative result paths |
| `model` | string | `Xing-Image2.0` | Model identifier |
| `task_id` | int | `10001` | TeleAI provider task identifier |
| `size` | string | `2K` | Agnes output size tier (`1K`, `2K`, `3K`, `4K`) |
| `timeout_seconds` | int | `600` | Overall polling timeout in seconds (clamped to 60–1800) |
| `poll_interval_seconds` | int | `3` | Poll interval in seconds (clamped to 1–10) |
| `download_timeout_seconds` | int | `120` | Per-image download timeout in seconds |

Two profiles are pre-configured: `teleai` (asynchronous Xing-Image2.0, submit + poll + file base URL) and `agnes` (`agnes-image-2.5-flash`, synchronous `POST https://apihub.agnes-ai.cn/v1/images/generations` using `size` + `ratio` and `extra_body.response_format`). Select one with `active_provider`.

Before calling the image provider, the agent runtime refines the `prompt` with one fast, tool-free call to the agent's current text model: it identifies entities referenced in a brief request (for example a pelican or Qin Shi Huang) and expands them into concrete visual features, scene, composition, lighting and style while preserving the user's original intent. The call has a 20-second budget and 600-token cap; the result is normalized, capped at 2000 characters, and falls back to the raw prompt on any failure. Immediately before invoking the image provider, the runtime sends the effective prompt back to the originating chat (10-second timeout; delivery failures log a warning and do not block generation). The refinement uses the current agent text model and requires no extra configuration.

Credentials (`api_key`, optional `app_id`) are never written to `config.json`. They live in `.security.yml` (0600). Because `tools` is YAML-inline in the config structure, the security file uses top-level tool keys rather than a nested `tools:` mapping:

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

`transcribe_audio` transcribes a public audio URL or a workspace audio file with a configured speech provider and returns the transcript to the model; by default it does not send a chat message. It is **disabled by default** and defaults to private-only (`chat_scope.private=true`, `chat_scope.group=false`).

Two providers are pre-configured and selectable via `active_provider`:

- **teleai** — TeleAI short speech recognition (2202011): accepts Base64 PCM directly, so no public file URL is required. PicoClaw decodes local audio to 16 kHz/16-bit/mono PCM with `ffmpeg` and submits it in 60-second chunks.
- **mimo** — MiMo ASR (`mimo-v2.5-asr`): OpenAI-compatible `/chat/completions` with an `input_audio` data URL (wav/mp3, max 10 MB Base64). Non-wav/mp3 audio is converted to wav with `ffmpeg`; `asr_options.language` accepts `auto`/`zh`/`en`.

`ffmpeg` must be available on the gateway host for local-file or inbound transcription with either provider.

| Setting | Type | Default | Meaning |
|---------|------|---------|---------|
| `tools.transcribe_audio.enabled` | bool | `false` | Enable the speech-to-text tool |
| `tools.transcribe_audio.chat_scope.private` | bool | `true` | Allow in private chats |
| `tools.transcribe_audio.chat_scope.group` | bool | `false` | Allow in group/public chats |
| `tools.transcribe_audio.auto_transcribe_inbound` | bool | `true` | Automatically transcribe inbound audio messages when the tool is enabled |
| `tools.transcribe_audio.active_provider` | string | `teleai` | Provider profile used for transcription |

Tool parameters (`additionalProperties: false`; provide `url` or `path`):

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `url` | string | no | Public HTTP(S) audio URL; downloaded locally before decoding |
| `path` | string | no | Audio file inside the workspace |
| `hotwords` | string[] | no | Hotword list (max 500) |
| `enable_punctuation` | boolean | no | Punctuation switch; provider default enabled |
| `enable_itn` | boolean | no | Inverse text normalization switch; provider default enabled |
| `enable_s2t` | boolean | no | Traditional Chinese output switch |

Provider profile fields (`tools.transcribe_audio.providers.<id>`):

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `base_url` | string | `https://api-maas.teleai.com.cn` | Provider API origin |
| `short_path` | string | `/aipaas/voice/v1/asr/short` | Short speech recognition endpoint path |
| `model` | string | `短语音识别(2202011)` | Display model name |
| `timeout_seconds` | int | `600` | Overall operation timeout in seconds (clamped to 60–1800) |
| `device_uuid` | string | `""` | Optional `Device-UUID` header value |

- The short speech API supports mono PCM only, up to 1 minute and 4 MiB of Base64 payload per request. PicoClaw splits decoded PCM into 60-second chunks and concatenates the results.
- `file_path`, `query_path`, `stream_path`, `public_base_url` and `poll_interval_seconds` are retained only so 1.2.6 configs continue to load; the short speech provider ignores them.
- Credentials stay in `.security.yml` (0600) under the top-level `transcribe_audio` key (since `tools` is YAML-inline):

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

## Zhihu content, knowledge base and small tools

All Zhihu tools share `tools.web.zhihu_search.access_secret`. `zhihu_site_search`/`zhihu_hotlist`/`zhihu_zhida` return public content and work in private, group and public chats; `zhihu_knowledge`/`zhihu_tools` involve private account data or local uploads and are private-chat only. `tools.zhihu_api.base_url` is a **scheme + host origin** (default `https://developer.zhihu.com`), not the full `tools.web.zhihu_search.base_url` endpoint; the latter defaults to `.../api/v1/content/global_search`. Even if a full URL is supplied, only its origin is used and each API path is appended.

### `zhihu_site_search`

Zhihu on-site search over questions, answers and articles. **Enabled by default (requires Access Secret); available in private, group and public chats** (public Zhihu content only).

| Setting | Type | Default | Meaning |
|---|---|---|---|
| `tools.zhihu_site_search.enabled` | bool | `false` | Enable Zhihu on-site search |

- Parameters: `query` (required), `count` (1–10, default 10), `sort_by` (Zhihu SortBy syntax, e.g. `VoteUpCount:desc`).
- This is different from the `web_search` global-search provider: it searches Zhihu only; both share the same Access Secret.

### `zhihu_hotlist`

Fetches the current Zhihu hot list. **Enabled by default (requires Access Secret); available in private, group and public chats** (public Zhihu content only).

| Setting | Type | Default | Meaning |
|---|---|---|---|
| `tools.zhihu_hotlist.enabled` | bool | `false` | Enable the hot-list tool |

- Parameter: `limit` (1–30, default 30); results keep title, summary and the original link.

### `zhihu_zhida`

Calls Zhihu Zhida (non-streaming). **Enabled by default (requires Access Secret); available in private, group and public chats**, but consumes the owner's open-platform quota.

| Setting | Type | Default | Meaning |
|---|---|---|---|
| `tools.zhihu_zhida.enabled` | bool | `false` | Enable Zhihu Zhida |

- Parameters: `query` (required), `model` (`zhida-fast-1p5`/`zhida-thinking-1p5`/`zhida-agent`, default `zhida-fast-1p5`), optional `system`.
- Uses `/v1/chat/completions` with `stream=false`; returns only the answer body, not reasoning content; up to 12k characters in the prompt.
- Subject to Zhihu tenant authorization and quota; OpenAI-style `error.message/code` is surfaced.

### `zhihu_knowledge`

Reads/searches the Zhihu knowledge bases owned by the Access Secret's account and uploads one explicitly named file. **Enabled by default (requires Access Secret); private chats only.**

| Setting | Type | Default | Meaning |
|---|---|---|---|
| `tools.zhihu_knowledge.enabled` | bool | `false` | Enable the knowledge-base tool |
| `tools.zhihu_api.base_url` | string | `https://developer.zhihu.com` | Zhihu open-platform base URL |

- Actions: `list`, `items`, `search` (RAG), `upload` (one file).
- Reuses `tools.web.zhihu_search.access_secret`; no new secret field. The Access Secret stays in `.security.yml` (0600), never in `config.json`.
- Only the credential owner's account is queried, and the agent should not enumerate all bases automatically. Upload requires an explicitly named file, accepts only workspace-relative paths, rejects absolute paths/`..`/symlink escapes, caps at 100 MB and follows Zhihu's extension whitelist.
- Results keep titles, abstracts and original links. RAG returns snippets, not guaranteed full text.

### `zhihu_tools`

Runs Zhihu small-tool async jobs: PDF parsing and PPT generation. **Enabled by default (requires Access Secret); private chats only.**

| Setting | Type | Default | Meaning |
|---|---|---|---|
| `tools.zhihu_tools.enabled` | bool | `false` | Enable PDF/PPT small tools |

- `pdf_parse`: uploads a workspace PDF (≤100 MB) to `/resources/v1/files`, creates a parse task, polls it, downloads the JSON result and extracts text (up to 40k chars in the prompt), saving up to 200k characters of extracted text under `<workspace>/media/zhihu-pdf-*.txt`.
- `ppt_generate`: submits a Zhihu answer/article URL with 6–21 pages, downloads the PPTX into `<workspace>/media/`; when the channel supports file delivery it is registered as a media reply, otherwise the local path is returned.
- `task_status`: resumes a `pdf`/`ppt` task by id. A polling timeout never retries task creation automatically; the returned `task_id` can be resumed.
- Task creation uses `Idempotency-Key`; identical parameters replay the same task. PDF and PPT share the Zhihu small-tools daily quota (10/day regular, 2/day low quota; successful tasks only). Error codes such as `30001`/`30002`/`40003` are surfaced verbatim without silent retries.
- Not supported: arbitrary host-path upload, knowledge-base create/delete, automatic voice/image triggers from PDF/PPT.

## Bilibili and Xiaohongshu CLI tools

Two opt-in tools wrap locally installed command-line programs (no Python code is bundled with PicoClaw). Both are **disabled by default** and appear in the Tools page with a blocked status until their CLI is on `PATH` (`requires_bili_cli` / `requires_xhs_cli`).

| Setting | Type | Default | Description |
|---|---|---|---|
| `tools.bilibili.enabled` | bool | `false` | Enable the `bilibili` tool |
| `tools.xiaohongshu.enabled` | bool | `false` | Enable the `xiaohongshu` tool |

- Install the CLIs separately: `uv tool install bilibili-cli` provides `bili`; `uv tool install xiaohongshu-cli` provides `xhs`. The tools resolve the command on `PATH` first, then fall back to the gateways' user-level uv locations (`$XDG_BIN_HOME`, `~/.local/bin`, `~/.local/share/uv/tools/bin`) using the process user's home, so a systemd user service with a minimal `PATH` works without machine-specific absolute paths; the resolved directories are also appended to child `PATH`. For `bilibili audio` default splitting, also install the optional PyAV extra with `uv tool install 'bilibili-cli[audio]'` (`no_split=true` does not need `av`). No browser, Camoufox, Xvfb, ffmpeg or other system package is required.
- If the gateway still reports a missing CLI after installation (for example a service account whose home differs), create a system-wide symlink in `/usr/local/bin` for each missing command: `sudo ln -s ~/.local/bin/bili /usr/local/bin/bili` and `sudo ln -s ~/.local/bin/xhs /usr/local/bin/xhs`.
- The CLI owns its saved credential files (`~/.bilibili-cli/credential.json` and `~/.xiaohongshu-cli/cookies.json`, `0700`/`0600`). PicoClaw only writes them when the user chooses `login` with `method=cookies` and passes the pasted cookie string.
- `login` with `method=qrcode` sends a QR PNG to the active chat and keeps the CLI polling in the background (up to 4 minutes). The result is reported with a fixed notice in that chat without waking the model. Only one login/QR process runs at a time.
- Chat scope: read actions (`status`, `whoami`, search/read/content/feed/history/profile actions) work in private and group chats; `login`, `logout` and every write action (like/coin/triple/unfollow/dynamic-post/dynamic-delete/audio, and the Xiaohongshu interaction/creator actions) are rejected in group chats.
- Destructive actions (`unfollow`, `dynamic-delete`, `delete`, `delete-comment`) require `confirm=true`; the CLI is then called non-interactively.
- Local file arguments are workspace-relative only; absolute paths, `~`, `..` and symlink escapes are rejected. `bilibili` `audio` writes under `<workspace>/media/bilibili-audio-*`.
- Cookie values, QR URLs and saved credentials are never echoed in tool results or logs. Pasting a cookie sends it through model tool arguments, so choose `method=cookies` only when the session history may hold it.

## Workspace Tools

### `search_files`

`search_files` searches workspace paths or file contents without invoking a shell. It supports `mode="glob"` for path patterns such as `**/*.go`, and `mode="grep"` for Go/RE2 regular expressions with an optional `include` glob. It respects read restrictions, skips binary files, symlinks, and common dependency/build directories.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.search_files.enabled` | bool | `true` | Enable workspace file search |

### `download_file`

`download_file` downloads a public http(s) URL into the workspace. It enforces SSRF protection, redirect limits, the agent `max_media_size` limit, and refuses to overwrite an existing file unless `overwrite=true`. The `overwrite=false` path is an atomic no-replace create: concurrent writers cannot both succeed, and a permission or I/O error is not reported as “file already exists”.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.download_file.enabled` | bool | `true` | Enable URL downloads into the workspace |

### `question`

`question` asks the user a multiple-choice question and waits for the next matching chat reply. Every channel receives numbered plain text; the user answers with the option number (or free text). The pending question is bound to the same session, channel, and chat, and expires after 15 minutes.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.question.enabled` | bool | `true` | Enable numbered multiple-choice questions |

### `todo`

`todo` creates or replaces a session-scoped task list with `pending`, `in_progress`, `completed`, and `cancelled` states. At most one item may be `in_progress`. The list is visible to the model but is not long-term memory and is cleared on restart.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.todo.enabled` | bool | `true` | Enable the session task list |

## Exec Tool

The exec tool is used to execute shell commands.

| Config | Type | Default | Description |
|---|---|---|---|
| `enabled` | bool | true | Enable the exec tool |
| `allow_remote` | bool | true | Allow non-internal channels (private, group, public) to reach the tool; `allowed_chat_kinds` still applies |
| `allowed_chat_kinds` | array | `["private"]` | Only `private` is accepted. `group` and `public` are permanently disabled |
| `allow_network` | bool | true | Allow the isolated exec process to access the network; set `false` to add network isolation |
| `isolation` | string | `preferred` | `preferred`, `required`, or `off` |
| `maintenance_paths` | array | [] | Absolute paths writable by private-chat maintenance scripts (for example an external memory DB directory) |
| `enable_deny_patterns` | bool | true | Enable default dangerous command blocking |
| `custom_deny_patterns` | array | [] | Custom deny patterns (regular expressions) |

### Disabling the Exec Tool

To completely disable the `exec` tool, set `enabled` to `false`:

**Via config file:**
```json
{
  "tools": {
    "exec": {
      "enabled": false
    }
  }
}
```

**Via environment variable:**
```bash
PICOCLAW_TOOLS_EXEC_ENABLED=false
```

> **Note:** When disabled, the agent will not be able to execute shell commands. This also affects the Cron tool's ability to run scheduled shell commands.

### Functionality

- **`enable_deny_patterns`**: Set to `false` to completely disable the default dangerous command blocking patterns
- **`custom_deny_patterns`**: Add custom deny regex patterns; commands matching these will be blocked

### Default Blocked Command Patterns

By default, PicoClaw blocks the following dangerous commands:

- Root deletion: `rm -rf /`, `rm -rf /*` (recursive deletion inside the workspace is allowed)
- Windows deletion: `del /f/q`, `rmdir /s`
- Disk operations: `format`, `mkfs`, `diskpart`, `dd if=`, writing to `/dev/sd*`
- System operations: `shutdown`, `reboot`, `poweroff`
- Command substitution: `$()`, `${}`, backticks
- Pipe to shell: `| sh`, `| bash`
- Privilege escalation: `sudo`, `chown`
- Process control: `pkill`, `killall`, `kill -9`
- Remote operations: `curl | sh`, `wget | sh`, `ssh`
- Package management: `apt`, `yum`, `dnf`, `npm install -g`, `pip install --user`
- Containers: `docker run`, `docker exec`
- Git: `git push`, `git force`
- Other: `eval`, `source *.sh`

### Workspace permissions and memory protection

Inside the workspace, normal file management is allowed: `rm -rf`, `chmod`, and chained deletes are not denied globally. The guard still refuses to leave the workspace: it expands `~`, `$HOME` and `$PWD`, rejects bare `/` and `..`, and validates `cd`/`pushd`/`popd` plus directory options such as `git -C`, `make -C`, `tar -C` and `env -C`. Symbolic links are resolved before the boundary check.

`<workspace>/memory` (and the directory containing a custom `memory.db_path`) is protected. Scripts may modify data with `sqlite3`, but direct deletion or replacement through `rm`/`rmdir`/`unlink`/`shred`/`truncate`, `mv`, overwrite copies (`cp`, `install`, `tee`, redirection, `sed -i`), `find -delete`, `rsync` into the directory, embedded `sh -c`, or Python `rmtree` is rejected. Parent directories, including the workspace root, are treated as protected, so `rm -rf .` and `rm -rf *` at the workspace root are refused. This is a command-level guard, not a kernel sandbox.

### Known Architectural Limitation

The exec guard only validates the top-level command sent to PicoClaw. It does **not** recursively inspect child
processes spawned by build tools or scripts after that command starts running.

Examples of workflows that can bypass the direct command guard once the initial command is allowed:

- `make run`
- `go run ./cmd/...`
- `cargo run`
- `npm run build`

This means the guard is useful for blocking obviously dangerous direct commands, but it is **not** a full sandbox for
unreviewed build pipelines. If your threat model includes untrusted code in the workspace, use stronger isolation such
as containers, VMs, or an approval flow around build-and-run commands.

### Private-chat script policy and isolation

The deny list is a best-effort guard, **not a sandbox**. Quoting, variable expansion, scripts, build tools and child processes can bypass it. The real boundaries are the chat-kind policy and the subprocess isolation profile.

- `private` chats are allowed by default: Pico Web, Telegram DM, QQ C2C and other direct conversations.
- `group` and `public` chats are permanently denied; there is no configuration switch to re-enable them.
- A missing chat kind on an external channel is treated as `public` and denied.
- `tools.exec.isolation=preferred` uses the strict bwrap profile when available. If bubblewrap is missing it logs a prominent warning and falls back; `required` fails closed instead.
- The strict Linux profile mounts `PICOCLAW_HOME` read-only, keeps the workspace writable (including `memory/memory.db`), and allows network access by default; set `allow_network=false` to disable it.
- `maintenance_paths` is only for absolute paths that must be writable by a private-chat maintenance script; never add `/`, `$HOME`, or the whole `PICOCLAW_HOME`.

Direct SQLite maintenance works for the default database because `memory.db_path` defaults to `memory/memory.db` under the workspace:

```sh
sqlite3 memory/memory.db "PRAGMA integrity_check;"
```

If `memory.db_path` points outside the workspace, add its directory to `maintenance_paths`; otherwise exec blocks it. Use `.backup` or `VACUUM INTO` before changes, and run `picoclaw memory audit`/`recovery-status` afterward.

### Configuration Example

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

## Run Program Tool

`run_program` executes an allowlisted program with a structured argv and never invokes a shell. It is enabled by default but private-chat only (`allowed_chat_kinds` is fixed to private; group/public are permanently rejected). It is useful for routine operations such as `git status` or `sqlite3` without shell parsing, but it is still a same-user process and must use the strict isolation profile.

| Config | Type | Default | Description |
|---|---|---|---|
| `enabled` | bool | false | Enable the tool |
| `allow_remote` | bool | true | Allow non-internal channels; `allowed_chat_kinds` still applies |
| `allowed_chat_kinds` | array | `["private"]` | Only `private` is accepted; group/public are permanently denied |
| `allow_network` | bool | true | Allow the program to access the network |
| `isolation` | string | `preferred` | `preferred`, `required`, or `off` |
| `timeout_seconds` | int | 60 | Per-program timeout |
| `allowed_programs` | object | `{}` | Map of program name to allowed first arguments; `"*"` allows any args, `[]` allows no args |

Example:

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

`run_program` arguments are passed directly to the program, so `|`, `;`, `$()` are literal arguments rather than shell syntax. The allowlist only limits the entry point; it does not make the program safe. Use `exec` for shell scripts and keep both tools private-only.

### MCP workspace boundary

MCP and discovery tools are enabled by default but **private-chat only** (group/public are rejected); `restrict_to_workspace` does not inspect arbitrary MCP arguments. Treat an MCP server as host code: run stdio servers under the isolation profile when possible, limit server allowlists, and do not expose host-access MCP servers to group/public chats. MCP is not a substitute for a filesystem sandbox. `edit_file` and `append_file` are in-process tools: `isolation` does not wrap them; they rely on `restrict_to_workspace` and allow paths.

## Cron Tool

The cron tool is used for scheduling periodic tasks.

| Config                    | Type     | Default | Description                                                    |
|---------------------------|----------|---------|----------------------------------------------------------------|
| `enabled`                 | bool     | true    | Register the agent-facing cron tool                            |
| `allow_command`           | bool     | true    | Allow command jobs without extra confirmation                  |
| `command_allowed_remotes` | string[] | []      | Remote channels or `channel:chat_id` values allowed for command jobs; `*` allows every channel and is dangerous unless all remote channels are trusted |
| `exec_timeout_minutes`    | int      | 5       | Execution timeout in minutes, 0 means no limit                 |

For schedule types, execution modes (`deliver`, agent turn, and command jobs), persistence, and the current command-security gates, see [Scheduled Tasks and Cron Jobs](cron.md).

## MCP Tool

The MCP tool enables integration with external Model Context Protocol servers.

If you prefer not to edit JSON manually, PicoClaw also provides an MCP configuration manager CLI:

- `picoclaw mcp add` — add or update a server (supports `--deferred` / `--no-deferred`)
- `picoclaw mcp list` — list all configured servers with status and deferred state
- `picoclaw mcp show <name>` — show full details and the tool list for one server
- `picoclaw mcp test <name>` — connectivity check for one server
- `picoclaw mcp remove <name>` — remove a server entry
- `picoclaw mcp edit` — open `config.json` in `$EDITOR` for advanced edits

These commands manage the same `tools.mcp.servers` section documented below. See [MCP Server CLI](mcp-cli.md) for command syntax, examples, and behavior details.

### Tool Discovery (Lazy Loading)

When connecting to multiple MCP servers, exposing hundreds of tools simultaneously can exhaust the LLM's context window
and increase API costs. The **Discovery** feature solves this by keeping MCP tools *hidden* by default.

Instead of loading all tools, the LLM is provided with a lightweight search tool (using BM25 keyword matching or Regex).
When the LLM needs a specific capability, it searches the hidden library. Matching tools are then temporarily "unlocked"
and injected into the context for a configured number of turns (`ttl`).

### Global Config

| Config      | Type   | Default | Description                                  |
|-------------|--------|---------|----------------------------------------------|
| `enabled`   | bool   | false   | Enable MCP integration globally              |
| `discovery` | object | `{}`    | Configuration for Tool Discovery (see below) |
| `servers`   | object | `{}`    | Map of server name to server config          |

### Discovery Config (`discovery`)

| Config               | Type | Default | Description                                                                                                                       |
|----------------------|------|---------|-----------------------------------------------------------------------------------------------------------------------------------|
| `enabled`            | bool | true    | Global default: if `true`, all MCP tools are hidden and loaded on-demand via search; if `false`, all tools are loaded into context. Individual servers can override this with the per-server `deferred` field. |
| `ttl`                | int  | 5       | Number of conversational turns a discovered tool remains unlocked                                                                 |
| `max_search_results` | int  | 5       | Maximum number of tools returned per search query                                                                                 |
| `use_bm25`           | bool | true    | Enable the natural language/keyword search tool (`tool_search_tool_bm25`). **Warning**: consumes more resources than regex search |
| `use_regex`          | bool | false   | Enable the regex pattern search tool (`tool_search_tool_regex`)                                                                   |

> **Note:** If `discovery.enabled` is `true`, you MUST enable at least one search engine (`use_bm25` or `use_regex`),
> otherwise the application will fail to start.

### Per-Server Config

| Config     | Type    | Required | Description                                                                                                                                                     |
|------------|---------|----------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `enabled`  | bool    | yes      | Enable this MCP server                                                                                                                                          |
| `deferred` | bool    | no       | Override deferred mode for this server only. `true` = tools are hidden and discoverable via search; `false` = tools are always visible in context. When omitted, the global `discovery.enabled` value applies. |
| `type`     | string  | no       | Transport type: `stdio`, `sse`, `http`                                                                                                                          |
| `command`  | string  | stdio    | Executable command for stdio transport                                                                                                                          |
| `args`     | array   | no       | Command arguments for stdio transport                                                                                                                           |
| `env`      | object  | no       | Environment variables for stdio process                                                                                                                         |
| `env_file` | string  | no       | Path to environment file for stdio process                                                                                                                      |
| `url`      | string  | sse/http | Endpoint URL for `sse`/`http` transport                                                                                                                         |
| `headers`  | object  | no       | HTTP headers for `sse`/`http` transport                                                                                                                         |

### Transport Behavior

- If `type` is omitted, transport is auto-detected:
    - `url` is set → `sse`
    - `command` is set → `stdio`
- `http` and `sse` both use `url` + optional `headers`.
- `env` and `env_file` are only applied to `stdio` servers.
- Custom `headers` are bound to the configured origin. Redirects to another scheme/host/port are refused, and a redirect (or transport-level request) to a different origin never receives the configured headers.
- On shutdown, the manager marks itself closed before waiting for in-flight tool calls. New calls fail with `manager is closed`; in-flight calls get a short bounded drain (2 seconds by default) and then the server connections are closed. A drain that exceeds the deadline returns `mcp manager close timed out` instead of hanging indefinitely.

### Configuration Examples

#### 1) Stdio MCP server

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

#### 2) Remote SSE/HTTP MCP server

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

#### 3) Massive MCP setup with Tool Discovery enabled

*In this example, the LLM will only see the `tool_search_tool_bm25`. It will search and unlock Github or Postgres tools
dynamically only when requested by the user.*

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

#### 4) Mixed setup: per-server deferred override

*Discovery is enabled globally, but `filesystem` is pinned as always-visible while `context7` follows the global
default (deferred). `aws` explicitly opts in to deferred mode even though it is the same as the global default.*

```json
{
  "tools": {
    "mcp": {
      "enabled": true,
      "discovery": {
        "enabled": true,
        "ttl": 5,
        "max_search_results": 5,
        "use_bm25": true
      },
      "servers": {
        "filesystem": {
          "enabled": true,
          "command": "npx",
          "args": ["-y", "@modelcontextprotocol/server-filesystem", "/workspace"],
          "deferred": false
        },
        "context7": {
          "enabled": true,
          "command": "npx",
          "args": ["-y", "@upstash/context7-mcp"]
        },
        "aws": {
          "enabled": true,
          "command": "npx",
          "args": ["-y", "aws-mcp-server"],
          "deferred": true
        }
      }
    }
  }
}
```

> **Tip:** `deferred` on a per-server basis is independent of `discovery.enabled`. You can keep
> `discovery.enabled: false` globally (all tools visible by default) and still mark individual
> high-volume servers as `"deferred": true` to avoid polluting the context with their tools.

## Skills Tool

The skills tool configures skill discovery and installation via registries like ClawHub and GitHub.

Archive installation is staged and bounded. ClawHub ZIPs are extracted into a temporary staging directory with default limits of 1,024 entries, 64 MiB total expanded bytes, 5 MiB per entry, 512-byte paths and 32 path levels; symlinks, unsafe paths and unsupported entry types are rejected. A cancelled or failed extraction removes the staging directory and leaves the previous installation unchanged, and the verified staging tree is published atomically.

### Registries

| Config                             | Type   | Default              | Description                                  |
|------------------------------------|--------|----------------------|----------------------------------------------|
| `registries.clawhub.enabled`       | bool   | true                 | Enable ClawHub registry                      |
| `registries.clawhub.base_url`      | string | `https://clawhub.ai` | ClawHub base URL                             |
| `registries.clawhub.auth_token`    | string | `""`                 | Optional Bearer token for higher rate limits |
| `registries.clawhub.search_path`   | string | `""`                 | Search API path                              |
| `registries.clawhub.skills_path`   | string | `""`                 | Skills API path                              |
| `registries.clawhub.download_path` | string | `""`                 | Download API path                            |
| `registries.clawhub.timeout`       | int    | 0                    | Request timeout in seconds (0 = default)     |
| `registries.clawhub.max_zip_size`  | int    | 0                    | Max skill zip size in bytes (0 = default)    |
| `registries.clawhub.max_response_size` | int | 0                   | Max API response size in bytes (0 = default) |
| `registries.github.enabled`        | bool   | true                 | Enable GitHub installs via registry config    |
| `registries.github.base_url`       | string | `https://github.com` | GitHub or GitHub Enterprise base URL          |
| `registries.github.auth_token`     | string | `""`                | GitHub personal access token                  |
| `registries.github.proxy`          | string | `""`                | HTTP proxy for GitHub API requests            |

### Legacy GitHub Config

`github.*` is deprecated. Use `registries.github.*` instead. The legacy fields are still supported for compatibility and will be removed later.

| Config             | Type   | Default              | Description                    |
|--------------------|--------|----------------------|--------------------------------|
| `github.base_url`  | string | `https://github.com` | Deprecated GitHub base URL     |
| `github.proxy`     | string | `""`                | Deprecated GitHub proxy        |
| `github.token`     | string | `""`                | Deprecated GitHub token        |

### Search Settings

| Config                    | Type | Default | Description                                |
|---------------------------|------|---------|--------------------------------------------|
| `max_concurrent_searches` | int  | 2       | Max concurrent skill search requests       |
| `search_cache.max_size`   | int  | 50      | Max cached search results                  |
| `search_cache.ttl_seconds`| int  | 300     | Cache TTL in seconds                       |

### Configuration Example

```json
{
  "tools": {
    "skills": {
      "registries": {
        "clawhub": {
          "enabled": true,
          "base_url": "https://clawhub.ai",
          "auth_token": "",
	          "search_path": "",
	          "skills_path": "",
	          "download_path": "",
	          "timeout": 0,
	          "max_zip_size": 0,
	          "max_response_size": 0
        },
        "github": {
          "enabled": true,
          "base_url": "https://github.com",
	          "auth_token": "",
	          "proxy": ""
        }
      },
      "github": {
	        "base_url": "https://github.com",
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

## Environment Variables

All configuration options can be overridden via environment variables with the format `PICOCLAW_TOOLS_<SECTION>_<KEY>`:

For example:

- `PICOCLAW_TOOLS_WEB_TAVILY_ENABLED=true`
- `PICOCLAW_TOOLS_EXEC_ENABLED=false`
- `PICOCLAW_TOOLS_EXEC_ENABLE_DENY_PATTERNS=false`
- `PICOCLAW_TOOLS_CRON_EXEC_TIMEOUT_MINUTES=10`
- `PICOCLAW_TOOLS_MCP_ENABLED=true`
- `PICOCLAW_TOOLS_MCP_MAX_INLINE_TEXT_CHARS=16384`

Note: Nested map-style config (for example `tools.mcp.servers.<name>.*`) is configured in `config.json` rather than
environment variables.

For MCP tools, `tools.mcp.max_inline_text_chars` controls how much text result is kept inline in model context. The threshold is counted in Unicode characters (Go runes), not bytes. For example, `16384` means up to 16,384 characters inline, which may occupy more than 16 KB for multibyte text such as CJK. Above this threshold, PicoClaw saves the MCP text result as a local artifact in the agent workspace and gives the model a short note plus a structured `[file:...]` artifact path instead of injecting the full payload into context.

## 1.3.5 Tool & CLI Additions

- **`read_office` (`tools.read_office`)**: zero-dependency OOXML document text extractor for `.docx`, `.xlsx`, and `.pptx` files within the workspace (`defaultReadOfficeMaxChars=50000`, `maxReadOfficeChars=200000`). Rejects non-standard ZIP paths, excessive entry counts, and oversized entries.
- **`web_fetch` non-UTF-8 decoding**: automatically detects and decodes non-UTF-8 webpage charsets into valid UTF-8 text.
- **Persistent `todo` store**: `todo` items are persisted to `<workspace>/state/todos.json` instead of memory-only state.
- **`memory` tool new actions & time parameters**:
  - `action=propose_commitment` (`text`, optional `due_at`, `due_timezone`)
  - `action=list_commitments` (optional `include_closed`)
  - `action=propose_preference` (`text`, optional `id`, `facet`, `layer`, `value`) — creates a pending owner-approved proposal in `memory_change_plans` (`preference_add` / `preference_correct`)
  - Event-time parameters: `event_start`, `event_end`, `event_time_precision`, `event_timezone`
- **MCP dynamic refresh & artifact TTL cleanup**: MCP tool lists support dynamic refresh, and stale files under `<workspace>/.artifacts/mcp/` are cleaned up by modification-time TTL.
- **Headless ops CLI commands**:
  - `picoclaw config validate` / `picoclaw config show`
  - `picoclaw doctor`
  - `picoclaw gateway status` / `picoclaw gateway reload` / `picoclaw gateway stop`
