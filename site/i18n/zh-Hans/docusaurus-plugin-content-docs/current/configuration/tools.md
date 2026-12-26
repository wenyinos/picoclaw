---
id: tools
title: 工具配置
---

# 工具配置

工具配置位于 `config.json` 的 `tools` 字段下。

```json
{
  "tools": {
    "web": { ... },
    "mcp": { ... },
    "exec": { ... },
    "cron": { ... },
    "skills": { ... }
  }
}
```

## 1.3.5 新增

- **`read_office`**：在 workspace 内读取 OOXML Office 文档（`.docx`、`.xlsx`、`.pptx`），无需外部运行时。
- **非 UTF-8 `web_fetch` 解码**：在返回网页正文前解码常见非 UTF-8 字符集。
- **MCP 动态刷新**：支持在不重启 Gateway 的情况下动态刷新 MCP Server 工具。

## 工具聊天范围

每个工具卡片有**私聊**和**群聊**两个独立开关；`enabled` 由两者推导（任一开启即启用）。群聊覆盖 group/public/channel 类会话。

```json
"write_file": {
  "enabled": true,
  "chat_scope": { "private": true, "group": false }
}
```

- 除硬件工具（`i2c`、`spi`、`serial`）和可选 CLI 集成（`bilibili`、`xiaohongshu`）默认关闭外，其余工具默认开启。
- 强制仅私聊（群聊开关锁定）：`exec`、`run_program`、`find_skills`、`install_skill`、`mcp` 及 discovery 工具、`zhihu_knowledge`、`zhihu_tools`。
- 其余文件/媒体/搜索/消息/定时任务工具默认私聊 + 群聊可用；渠道能力、密钥和工具自身门禁仍然生效。
- `memory` 没有工具卡片，继续按受众规则过滤群聊/公开内容。

## 敏感数据过滤

在工具结果发送到 LLM 之前，PicoClaw 可以过滤输出中的敏感值（API Key、Token、Secret）。这可以防止 LLM 看到自己的凭证。

详见 [敏感数据过滤](/docs/sensitive-data-filtering)。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `filter_sensitive_data` | bool | `true` | 启用/禁用过滤 |
| `filter_min_length` | int | `8` | 触发过滤的最小内容长度 |

## 网络搜索工具

网络搜索工具用于网页搜索和抓取。

在配置 schema `3` 中，`tavily` 使用 `api_keys`（数组）。单数 `api_key` 属于未知字段，会触发严格配置校验失败。`deepseek_search` 使用单数 `api_key`。

### Web Fetcher（网页抓取）

网页内容抓取和处理的通用设置。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | true | 启用网页抓取功能 |
| `fetch_limit_bytes` | int | 10485760 | 抓取网页的最大字节数（默认 10MB） |
| `format` | string | `"plaintext"` | 抓取内容的输出格式。可选：`plaintext` 或 `markdown`（推荐） |

### DeepSeek 搜索

DeepSeek 搜索使用 [DeepSeek 搜索 API](https://api-docs.deepseek.com/zh-cn/guides/search/)，以 Bearer API Key 认证；`count` 范围为 1–50。它支持文本搜索以及图片搜索（`text_to_image` 以文搜图、`image_to_image` 以图搜图）；同一份 `tools.web.deepseek_search` 配置同时供 `web_search` 与 `send_image` 使用。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | false | 启用 DeepSeek 搜索 |
| `api_key` | string | -- | DeepSeek API Key |
| `base_url` | string | `https://api.deepseek.com/v1/tools/search` | DeepSeek 搜索 API 地址 |
| `max_results` | int | 10 | 最大返回结果数 |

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

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | false | 启用知乎全网搜索 |
| `access_secret` | string | -- | 知乎开放平台生成的 Access Secret |
| `base_url` | string | `https://developer.zhihu.com/api/v1/content/global_search` | 知乎全网搜索 API 地址 |
| `max_results` | int | 10 | 最大结果数 |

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

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | false | 启用 Tavily 搜索 |
| `api_keys` | string[] | -- | 一个或多个 Tavily API Key，用于轮换 |
| `base_url` | string | -- | 自定义 Tavily API 地址 |
| `max_results` | int | 5 | 最大返回结果数 |

### SerpAPI

SerpAPI 同时支持网页搜索（Google 引擎）和图片搜索（Google Images），需要 SerpAPI Key。SerpAPI 仅用于文本图片搜索；以图搜图由 DeepSeek 搜索提供。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | false | 为 `web_search` 和 `send_image` 启用 SerpAPI |
| `api_key` | string | -- | SerpAPI Key |
| `base_url` | string | `https://serpapi.com/search.json` | SerpAPI 搜索 Endpoint |
| `max_results` | int | 10 | 单次最大结果数 |

### 网络代理

所有网络工具（搜索和抓取）可共享同一个代理：

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `proxy` | string | -- | 所有网络工具的代理地址（支持 http、https、socks5） |
| `fetch_limit_bytes` | int64 | 10485760 | 每次 URL 抓取的最大字节数（默认 10MB） |

### 其他 Web 设置

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `prefer_native` | bool | true | 优先使用提供商的原生搜索而非配置的搜索引擎 |
| `private_host_whitelist` | string[] | `[]` | 允许网页抓取的私有/内部主机列表 |

### `web_search` 工具参数

运行时，`web_search` 工具接受以下参数：

| 字段 | 类型 | 必需 | 说明 |
|------|------|------|------|
| `query` | string | 是 | 搜索查询字符串 |
| `count` | integer | 否 | 返回结果数量。默认：`10`，最大：`10` |
| `range` | string | 否 | 可选时间过滤：`d`（天）、`w`（周）、`m`（月）、`y`（年） |

省略 `range` 时，PicoClaw 执行不限时间的搜索。

**`web_search` 调用示例：**

```json
{
  "query": "ai agent news",
  "count": 10,
  "range": "w"
}
```

### 网络搜索配置示例

```json
{
  "tools": {
    "web": {
      "tavily": {
        "enabled": false,
        "api_keys": ["YOUR_TAVILY_API_KEY"],
        "max_results": 5
      },
      "deepseek_search": {
        "enabled": false,
        "api_key": "YOUR_DEEPSEEK_API_KEY",
        "max_results": 10
      },
      "proxy": "socks5://127.0.0.1:1080"
    }
  }
}
```


## 媒体与语音工具

`generate_image` 与 `transcribe_audio` 默认关闭，且默认仅私聊可用（`chat_scope.private=true`、`chat_scope.group=false`）。图片生成在后台「工具 → 图片生成」标签页配置，语音识别在「语音」页配置；活动 Provider 默认预填 TeleAI，同时预置 Agnes Image 2.5 Flash，所有字段均可修改。

### 图片生成（`generate_image`）

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `tools.generate_image.enabled` | bool | `false` | 启用图片生成工具 |
| `tools.generate_image.active_provider` | string | `teleai` | 使用的 Provider 配置（`teleai` 或 `agnes`） |
| `tools.generate_image.providers.<id>.base_url` | string | `https://api-maas.teleai.com.cn` | Provider API 地址 |
| `tools.generate_image.providers.<id>.submit_path` | string | `/aipaas/mllm/v1/aiGeneratedImage/multimodal` | 提交接口路径 |
| `tools.generate_image.providers.<id>.query_path` | string | `/aipaas/lm/v1/asyncResult/query` | 异步结果查询路径 |
| `tools.generate_image.providers.<id>.file_base_url` | string | `https://api-maas.teleai.com.cn/aipaas-file/lm` | 相对结果路径前缀 |
| `tools.generate_image.providers.<id>.timeout_seconds` | int | `600` | 总轮询超时（秒，60–1800） |
| `tools.generate_image.providers.<id>.poll_interval_seconds` | int | `3` | 轮询间隔（秒，1–10） |
| `tools.generate_image.providers.<id>.size` | string | `2K` | Agnes 输出尺寸档位（`1K`、`2K`、`3K`、`4K`） |
| `tools.generate_image.providers.<id>.download_timeout_seconds` | int | `120` | 单张下载超时（秒） |

凭据（`api_key`、可选 `app_id`）应保存在 `.security.yml`，不得写入 `config.json`。默认预置 `teleai`（异步 Xing-Image2.0）与 `agnes`（`agnes-image-2.5-flash`，同步 `POST https://apihub.agnes-ai.cn/v1/images/generations`）两个 Profile。生成图片使用 `generate-image-*` 缓存前缀；「工具 → 图片生成 → 图片缓存 → 清理图片缓存」（`POST /api/tools/image-cache/clean`）仅删除超过一分钟的普通 `generate-image-*` 图片文件，不影响 `send-image-*` 与 `tts-*.mp3`。

`generate_image` 在调用图片 Provider 前会请求当前 Agent 文本模型做一次无工具快速润色：识别并展开简短需求中的实体为具体视觉特征（20 秒超时、600 tokens 上限、归一化并截断至 2000 字符），失败自动回退原始提示词；发起生图前会先把最终提示词回复到原渠道（10 秒超时，发送失败仅记警告、不阻断生图）。无需额外配置。

### 语音识别（`transcribe_audio`）

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `tools.transcribe_audio.enabled` | bool | `false` | 启用语音转文字工具 |
| `tools.transcribe_audio.auto_transcribe_inbound` | bool | `true` | 工具启用时自动转写入站音频 |
| `tools.transcribe_audio.active_provider` | string | `teleai` | 使用的 Provider 配置 |
| `tools.transcribe_audio.providers.<id>.short_path` | string | `/aipaas/voice/v1/asr/short` | 短语音识别接口路径 |
| `tools.transcribe_audio.providers.<id>.model` | string | `短语音识别(2202011)` | 展示用模型名称 |
| `tools.transcribe_audio.providers.<id>.timeout_seconds` | int | `600` | 总操作超时（秒，60–1800） |
| `tools.transcribe_audio.providers.<id>.device_uuid` | string | `""` | 可选 `Device-UUID` 请求头 |

- 默认预置两个 Provider：**teleai**（短语音 2202011，Base64 PCM，按 60 秒切片）与 **mimo**（`mimo-v2.5-asr`，OpenAI 兼容 data URL，wav/mp3，Base64 上限 10 MB），通过 `active_provider` 切换。
- 网关主机需安装 `ffmpeg` 以解码/转换本地音频。
- `tools.transcribe_audio.providers.<id>.language`（`auto`/`zh`/`en`）用于 MiMo ASR。
- `file_path`、`query_path`、`stream_path`、`public_base_url`、`poll_interval_seconds` 仅为兼容 1.2.6 旧配置保留，短语音 Provider 会忽略。
- 未配置 API Key 时，`transcribe_audio` 卡片显示 `blocked` / `requires_asr_provider`，`generate_image` 显示 `requires_image_provider`。
- `transcribe_audio` 关闭时，旧版 `voice.model_name` ASR 仍可用。

## Exec 工具（命令执行）

Exec 工具代替 Agent 在系统上执行 Shell 命令。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | true | 启用 exec 工具 |
| `allow_remote` | bool | true | 是否允许非 internal 渠道；仍受 `allowed_chat_kinds` 限制 |
| `allowed_chat_kinds` | array | `["private"]` | 只允许私聊；群聊/公开永久禁用 |
| `allow_network` | bool | true | 是否允许隔离后的进程访问网络 |
| `isolation` | string | `preferred` | `preferred`、`required` 或 `off` |
| `maintenance_paths` | array | [] | 私聊维护脚本可写的绝对路径 |
| `enable_deny_patterns` | bool | true | 启用默认危险命令拦截 |
| `custom_deny_patterns` | array | [] | 自定义拦截正则表达式 |
| `custom_allow_patterns` | array | [] | 自定义允许规则 -- 匹配的命令可绕过拦截检查 |

### 私聊脚本与 SQLite 维护

`exec` 默认只在私聊启用，群聊/公开永久禁用。deny list 只是误操作保护，不是沙箱；进程边界由 `tools.exec.isolation` 提供。

默认 `memory.db_path=memory/memory.db` 位于 workspace 内，私聊可以直接运行：

```sh
sqlite3 memory/memory.db "PRAGMA integrity_check;"
```

如果数据库在 workspace 外，需要把目录加入 `maintenance_paths`。修改前用 `.backup`/`VACUUM INTO`，修改后运行 `picoclaw memory audit` 与 `recovery-status`。


### 禁用 Exec 工具

要完全禁用 `exec` 工具，将 `enabled` 设为 `false`：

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

> **注意：** 禁用后，Agent 将无法执行 Shell 命令。这同时会影响 Cron 工具执行定时 Shell 命令的能力。

### 默认拦截的危险命令

PicoClaw 默认拦截以下命令：

- 删除类：`rm -rf`、`del /f/q`、`rmdir /s`
- 磁盘操作：`format`、`mkfs`、`diskpart`、`dd if=`、写入块设备（`/dev/sd*`、`/dev/nvme*`、`/dev/mmcblk*` 等）
- 系统操作：`shutdown`、`reboot`、`poweroff`
- 命令替换：`$()`、`${}`、反引号
- 管道执行：`| sh`、`| bash`
- 权限提升：`sudo`、`chmod`、`chown`
- 进程控制：`pkill`、`killall`、`kill -9`
- 远程执行：`curl | sh`、`wget | sh`、`ssh`
- 包管理：`apt`、`yum`、`dnf`、`npm install -g`、`pip install --user`
- 容器：`docker run`、`docker exec`
- Git：`git push`、`git force`
- 其他：`eval`、`source *.sh`

### 自定义允许规则

使用 `custom_allow_patterns` 可以显式放行被拦截规则阻止的命令：

```json
{
  "tools": {
    "exec": {
      "enable_deny_patterns": true,
      "custom_allow_patterns": ["^git push origin main$"]
    }
  }
}
```

### 已知架构限制

exec 安全检查仅验证发送给 PicoClaw 的顶层命令，**不会**递归检查构建工具或脚本在该命令启动后派生的子进程。

以下工作流在初始命令被允许后，可以绕过直接命令检查：

- `make run`
- `go run ./cmd/...`
- `cargo run`
- `npm run build`

这意味着该检查对于阻止明显危险的直接命令很有用，但它**不是**未审查构建流水线的完整沙箱。如果您的威胁模型包括工作空间中的不可信代码，请使用更强的隔离措施，如容器、虚拟机或围绕构建运行命令的审批流程。

### Exec 配置示例

```json
{
  "tools": {
    "exec": {
      "enable_deny_patterns": true,
      "custom_deny_patterns": ["\\brm\\s+-r\\b", "\\bkillall\\s+python"],
      "custom_allow_patterns": []
    }
  }
}
```

## Run Program 工具

`run_program` 使用参数数组执行 allowlist 中的程序，绝不经过 shell。默认开启，但仅限私聊；它仍是同 UID 进程，应使用严格隔离。

```json
{
  "tools": {
    "run_program": {
      "enabled": true,
      "allowed_chat_kinds": ["private"],
      "allow_network": true,
      "isolation": "preferred",
      "allowed_programs": {
        "git": ["status", "diff", "log"],
        "sqlite3": ["*"]
      }
    }
  }
}
```

### MCP 与 workspace 边界

MCP 与 discovery 工具默认开启，但**仅私聊可用**；`restrict_to_workspace` 不会检查任意 MCP 参数。请把 MCP 服务器视为宿主机代码，尽量对 stdio server 使用隔离，不要把可访问宿主机的 server 暴露给群聊/公开频道。

## Cron 工具（定时任务）

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | true | 注册 Agent 端的 cron 工具 |
| `allow_command` | bool | true | 允许命令作业无需额外确认 |
| `exec_timeout_minutes` | int | 5 | 任务执行超时时间（分钟），0 表示不限制 |

有关调度类型、执行模式（`deliver`、Agent 回合、命令作业）、持久化和命令安全策略的详细信息，请参阅[定时任务与 Cron 作业](/docs/cron)。

## Reaction 工具（消息回应）

Reaction 工具为消息添加回应（表情）。它会自动注册，无需配置选项。

| 参数 | 类型 | 必需 | 说明 |
|------|------|------|------|
| `message_id` | string | 否 | 目标消息 ID；默认为当前入站消息 |
| `channel` | string | 否 | 目标频道（telegram、whatsapp 等） |
| `chat_id` | string | 否 | 目标聊天/用户 ID |

所有可选参数省略时，工具会在当前频道对当前入站消息添加回应。

## MCP（Model Context Protocol）

PicoClaw 支持 MCP 服务器，通过外部工具扩展 Agent 能力。

### 工具发现（延迟加载）

连接多个 MCP 服务器时，同时暴露数百个工具可能会耗尽 LLM 的上下文窗口并增加 API 成本。**Discovery** 功能通过默认隐藏 MCP 工具来解决此问题。

LLM 不会加载所有工具，而是获得一个轻量级搜索工具（使用 BM25 关键词匹配或正则表达式）。LLM 需要特定功能时，它会搜索隐藏的工具库。匹配的工具随后被临时"解锁"并注入上下文，持续配置的回合数（`ttl`）。

### 全局配置

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | false | 全局启用 MCP 集成 |
| `discovery` | object | `{}` | 工具发现配置（见下文） |
| `servers` | object | `{}` | 服务器名称到服务器配置的映射 |

### Discovery 配置

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | true | 全局默认：`true` 时所有 MCP 工具隐藏并按需加载；`false` 时所有工具加载到上下文。各服务器可通过 `deferred` 字段覆盖。 |
| `ttl` | int | 5 | 发现的工具保持解锁的对话回合数 |
| `max_search_results` | int | 5 | 每次搜索返回的最大工具数 |
| `use_bm25` | bool | true | 启用自然语言/关键词搜索工具（`tool_search_tool_bm25`）。**注意**：比正则搜索消耗更多资源 |
| `use_regex` | bool | false | 启用正则模式搜索工具（`tool_search_tool_regex`） |

> **注意：** 如果 `discovery.enabled` 为 `true`，您**必须**启用至少一个搜索引擎（`use_bm25` 或 `use_regex`），否则应用将无法启动。

### 每服务器配置

| 配置项 | 类型 | 必需 | 说明 |
|--------|------|------|------|
| `enabled` | bool | 是 | 启用此 MCP 服务器 |
| `deferred` | bool | 否 | 覆盖此服务器的延迟模式。`true` = 工具隐藏并可通过搜索发现；`false` = 工具始终在上下文中可见。省略时使用全局 `discovery.enabled` 值。 |
| `type` | string | 否 | 传输类型：`stdio`、`sse`、`http` |
| `command` | string | stdio | stdio 传输的可执行命令 |
| `args` | array | 否 | stdio 传输的命令参数 |
| `env` | object | 否 | stdio 进程的环境变量 |
| `env_file` | string | 否 | stdio 进程的环境变量文件路径 |
| `url` | string | sse/http | `sse`/`http` 传输的端点 URL |
| `headers` | object | 否 | `sse`/`http` 传输的 HTTP 头 |

### 传输行为

- 如果省略 `type`，自动检测传输方式：
    - 设置了 `url` -> `sse`
    - 设置了 `command` -> `stdio`
- `http` 和 `sse` 都使用 `url` + 可选 `headers`。
- `env` 和 `env_file` 仅应用于 `stdio` 服务器。
- 在 Dashboard 中，服务器即使处于停用状态，其 `headers` 与 `env` 编辑也会保存；格式错误会明确报错，URL/命令校验只在服务器启用时执行。停用服务器不会启动它。

MCP 工具以 `mcp_<服务器名>_<工具名>` 的命名格式注册，与内置工具并列显示。

### MCP 配置示例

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

#### 3) 大规模 MCP 配置（启用工具发现）

*在此示例中，LLM 只会看到 `tool_search_tool_bm25`。它会在用户请求时动态搜索并解锁 Github 或 Postgres 工具。*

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
          "args": ["-y", "@modelcontextprotocol/server-github"],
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
          "command": "npx",
          "args": ["-y", "@modelcontextprotocol/server-slack"],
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

#### 4) 混合配置：每服务器延迟覆盖

*全局启用 Discovery，但 `filesystem` 固定为始终可见，`context7` 遵循全局默认（延迟加载）。`aws` 显式选择延迟模式，尽管这与全局默认相同。*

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

> **提示：** 每服务器的 `deferred` 设置与 `discovery.enabled` 是独立的。您可以保持全局 `discovery.enabled: false`（所有工具默认可见），同时将高工具量的服务器标记为 `"deferred": true` 以避免它们的工具污染上下文。

## 知乎内容与工具

所有知乎工具**默认开启**，未配置 `tools.web.zhihu_search.access_secret` 时显示为 blocked。站内搜索、热榜与直答只返回公共内容，可用于私聊、群聊与公开渠道；知识库与小工具仍仅私聊可用。

| 配置 | 默认 | 作用 |
|---|---|---|
| `tools.zhihu_site_search.enabled` | `false` | 知乎站内搜索（问题/回答/文章） |
| `tools.zhihu_hotlist.enabled` | `false` | 获取知乎热榜 |
| `tools.zhihu_zhida.enabled` | `false` | 调用知乎直答（非流式） |
| `tools.zhihu_knowledge.enabled` | `false` | 知识库列表/分页/检索，以及上传单个明确指定的工作区文件 |
| `tools.zhihu_tools.enabled` | `false` | 解析 PDF、按知乎回答/文章链接生成 PPTX |
| `tools.zhihu_api.base_url` | `https://developer.zhihu.com` | API origin（scheme + host），不是全网搜索的完整 endpoint |

- 站内搜索参数：`query`、`count`（1–10）、可选 `sort_by`（如 `VoteUpCount:desc`）；只搜索知乎站内内容，`web_search` 仍然是全网搜索。
- 热榜：`limit` 1–30。直答：`query`、可选 `model`（`zhida-fast-1p5`/`zhida-thinking-1p5`/`zhida-agent`）与 `system`；固定非流式。
- 知识库动作：`list`、`items`、`search`、`upload`。上传上限 100 MB，只接受工作区相对路径，拒绝绝对路径、`..` 与符号链接逃逸。
- 小工具：`pdf_parse`、`ppt_generate`、`task_status`；创建任务超时不自动重试，PDF/PPT 共享知乎每日额度（普通 10 次/天、低额度 2 次/天，成功才计费）。
- `tools.web.zhihu_search.base_url` 是完整 endpoint；`tools.zhihu_api.base_url` 只取 origin，即使填完整 URL 也不会携带旧路径。

## Bilibili 与小红书 CLI 工具

这两个可选工具封装本机安装的命令行程序，默认禁用；对应命令不在 `PATH` 中时工具页显示为阻塞（`bili` 为 `requires_bili_cli`，`xhs` 为 `requires_xhs_cli`）。

| 配置项 | 默认值 | 用途 |
|---|---|---|
| `tools.bilibili.enabled` | `false` | 启用 `bilibili` 工具（`uv tool install bilibili-cli`） |
| `tools.xiaohongshu.enabled` | `false` | 启用 `xiaohongshu` 工具（`uv tool install xiaohongshu-cli`） |

- 凭证由 CLI 自行保存（`~/.bilibili-cli/credential.json`、`~/.xiaohongshu-cli/cookies.json`，目录 0700、文件 0600）。`login` 支持 `method=qrcode`（将二维码 PNG 发到聊天，后台轮询最长约 4 分钟，结束后发固定通知且不唤醒模型；全局同一时间仅一个登录进程）或 `method=cookies`（写入模型转发的用户 Cookie，并通过 `status` 校验）。需先安装命令（`uv tool install bilibili-cli`、`uv tool install xiaohongshu-cli`）；工具先查 `PATH`，再按当前用户查找 `$XDG_BIN_HOME`、`~/.local/bin` 与 `~/.local/share/uv/tools/bin`，因此 systemd user 服务使用最小 `PATH` 也可直接工作，无需用户名或机器相关绝对路径。`bilibili audio` 默认切分另需 `uv tool install 'bilibili-cli[audio]'`（PyAV）。不需要浏览器、Camoufox、Xvfb 或 ffmpeg。
- 若 gateway 仍提示找不到 CLI，请按实际路径创建系统级链接：`sudo ln -s ~/.local/bin/bili /usr/local/bin/bili`、`sudo ln -s ~/.local/bin/xhs /usr/local/bin/xhs`。
- 只读动作在私聊和群聊均可用；登录/退出及所有写入或删除动作仅限私聊。删除类动作需要 `confirm=true`。本地文件参数必须位于 workspace 内；`bilibili audio` 输出固定到 `<workspace>/media/bilibili-audio-*`。
- 同一时间只允许一个登录/扫码进程；Cookie、二维码 URL 和已保存凭证不会出现在工具结果或日志中。

## 文件工具

### 读取文件（read_file）

`read_file` 工具用于从 workspace 中读取文件，支持两种模式：

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | true | 启用 read_file 工具 |
| `mode` | string | `"bytes"` | 读取模式：`"bytes"`（按字节偏移切片）或 `"lines"`（按行号切片） |
| `max_read_file_size` | int | 65536 | 工具可读取的最大文件大小（字节） |

```json
{
  "tools": {
    "read_file": {
      "enabled": true,
      "mode": "bytes"
    }
  }
}
```

`"bytes"` 模式下 Agent 指定字节偏移；`"lines"` 模式下 Agent 指定行号。处理经常按行号引用代码的场景时推荐使用 `"lines"` 模式。

### 加载图片（load_image）

`load_image` 工具将本地图片文件加载到 Agent 上下文中，使支持视觉的模型能够分析本地图片。支持格式：JPEG、PNG、GIF、静态 WebP、BMP（静态 WebP/BMP 解码基于 `golang.org/x/image`；BMP 送入模型前强制转码 JPEG；动画 WebP 不支持）。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | true | 启用 load_image 工具 |

```json
{
  "tools": {
    "load_image": {
      "enabled": true
    }
  }
}
```

该工具返回 `media://` 引用，Agent 循环在下一次 LLM 请求中将其解析为 base64 编码的图片。这与 `send_file`（将文件发送给用户）不同；`load_image` 使 LLM 能看到图片内容。

图片送入模型前，`tools.image_input` 会检查源文件字节（默认 30 MiB）、完整解码前的图片头尺寸（最大边 16384、单图 40 MP、每回合累计 80 MP）、每条消息图片数（默认 20）和模型副本字节（默认单图 5 MiB、总计 20 MiB）；只有在格式可解码时才会缩放。未知/不支持的格式、损坏图片、超限尺寸或像素预算都会被拒绝，不会回退为原图。可将 `tools.image_input.enabled` 设为 `false` 关闭该策略。

### 发送图片（send_image）

`send_image` 工具处理明确的图片或表情包请求，例如“发个图片”“发个表情包”，也支持以图搜图。在 auto 模式下，它会搜索 Tavily、SerpAPI 和/或 DeepSeek 搜索的图片结果，把第一张可用图片下载到 `<workspace>/media/`，并发送到当前聊天。配置多个 Provider 时，每次请求随机决定先试哪个，失败后回退到其他 Provider。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | true | 启用 send_image 工具 |

```json
{
  "tools": {
    "send_image": {
      "enabled": true
    }
  }
}
```

查询模式与 `web_search` 共用 `tools.web.tavily`、`tools.web.serpapi` 和 `tools.web.deepseek_search`，不要再配置图片专用 Key；至少启用其中一个 Provider 并填写凭证。直接传入 `url` 时不需要搜索。以图搜图使用 `image` 参数，且仅支持 DeepSeek 搜索（`image_to_image`）；`image` 接受公网 `http(s)` URL、`media://` 引用或 workspace 内本地图片路径，本地图片以 Base64 提交，路径权限沿用 `load_image` 的 `restrict_to_workspace` / `allow_read_paths`（包含入站媒体临时目录）。DeepSeek 接受 JPEG、PNG、GIF、WebP，单张最大 32 MiB（同时受 agent `max_media_size` 限制），单边 10–8192 px；`query` 为可选辅助文本。`url` 与 `image` 互斥，`kind="sticker"` 不能与 `image` 同时使用。`kind="sticker"` 会追加表情包提示并把 GIF/WebP 候选排在前面，但最终以最先成功下载的图片为准。最多同时下载 5 张候选图，单张超时 10 秒。只接受 JPEG、PNG、GIF、静态 WebP、BMP，拒绝 SVG 与动画 WebP（搜索下载时自动回退其他候选）。下载的 `send-image-*` 文件保存在 workspace，由 `tools.media_cleanup` 定时任务清理（默认最大保留 30 分钟，每 5 分钟扫描一次）。

### 搜索文件（search_files）

`search_files` 不经过 shell 搜索 workspace 路径（`mode="glob"`）或文件内容（`mode="grep"`）。它遵守读取限制，跳过二进制文件、符号链接和常见依赖/构建目录。默认通过 `tools.search_files.enabled` 启用。

### 下载文件（download_file）

`download_file` 把公开 http(s) URL 保存到 workspace，默认路径为 `downloads/<filename>`。它启用 SSRF 防护、重定向和大小限制，目标已存在时默认拒绝，只有 `overwrite=true` 才覆盖。默认通过 `tools.download_file.enabled` 启用。

### 追问（question）

`question` 提出 2-6 个选项的问题。所有渠道都发送编号纯文本，用户回复编号（也接受自由文本）。待回答问题绑定同一 session、channel、chat，15 分钟后过期。默认通过 `tools.question.enabled` 启用。

### 任务清单（todo）

`todo` 维护会话级任务清单，状态为 `pending`、`in_progress`、`completed`、`cancelled`，最多一个 `in_progress`。清单对模型可见，不是长期记忆，重启后清空。默认通过 `tools.todo.enabled` 启用。

### 发送语音（send_tts）

`send_tts` 工具将文本转换为 MP3 语音并发送到当前聊天。先在后台上“语音”页配置 MiMo、Qwen-Audio-TTS 或 Voice Studio，再在每个渠道开启“允许语音回复”。全局工具默认开启；渠道语音开关仍默认关闭。

该工具是显式调用：开启语音不会把每条助手回复自动转成音频。Telegram 把生成的 MP3 通过 `SendVoice` 发送为原生语音气泡；企业微信语音消息只接受 AMR，因此 MP3 作为文件附件发送。Base URL 规则、支持模式和缓存清理见[语音合成](./voice.md)。

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `enabled` | bool | false | 全局启用 send_tts 工具 |

```json
{
  "tools": {
    "send_tts": {
      "enabled": true
    }
  }
}
```

未配置直接 `voice.tts.active_provider` 时，旧的 `voice.tts_model_name` + `model_list` 路径继续可用。

## Skills 工具（技能商店）

Skills 工具管理通过注册表（如 ClawHub）发现和安装技能。

### 注册表

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `registries.clawhub.enabled` | bool | true | 启用 ClawHub 注册表 |
| `registries.clawhub.base_url` | string | `https://clawhub.ai` | ClawHub 地址 |
| `registries.clawhub.auth_token` | string | `""` | 可选的 Bearer Token，用于获取更高的速率限制 |
| `registries.clawhub.search_path` | string | `""` | 搜索 API 路径 |
| `registries.clawhub.skills_path` | string | `""` | 技能 API 路径 |
| `registries.clawhub.download_path` | string | `""` | 下载 API 路径 |
| `registries.clawhub.timeout` | int | 0 | 请求超时秒数（0 = 默认） |
| `registries.clawhub.max_zip_size` | int | 0 | 技能 zip 最大字节数（0 = 默认） |
| `registries.clawhub.max_response_size` | int | 0 | API 响应最大字节数（0 = 默认） |

### GitHub 集成

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `github.proxy` | string | `""` | GitHub API 请求的 HTTP 代理 |
| `github.token` | string | `""` | GitHub 个人访问令牌 |

### 搜索设置

| 配置项 | 类型 | 默认值 | 说明 |
|--------|------|--------|------|
| `max_concurrent_searches` | int | 2 | 最大并发技能搜索请求数 |
| `search_cache.max_size` | int | 50 | 最大缓存搜索结果数 |
| `search_cache.ttl_seconds` | int | 300 | 缓存 TTL 秒数 |

### Skills 配置示例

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

所有配置项均可通过环境变量覆盖，格式为 `PICOCLAW_TOOLS_<区域>_<键>`：

- `PICOCLAW_TOOLS_WEB_TAVILY_ENABLED=true`
- `PICOCLAW_TOOLS_EXEC_ENABLED=false`
- `PICOCLAW_TOOLS_EXEC_ENABLE_DENY_PATTERNS=false`
- `PICOCLAW_TOOLS_CRON_EXEC_TIMEOUT_MINUTES=10`
- `PICOCLAW_TOOLS_MCP_ENABLED=true`

注意：嵌套映射式配置（如 `tools.mcp.servers.<name>.*`）需通过 `config.json` 配置，不支持通过环境变量设置。
