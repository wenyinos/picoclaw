---
id: tools
title: Tools Configuration
---

# Tools Configuration

PicoClaw's tools configuration is located in the `tools` field of `config.json`.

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

## 1.3.5 Additions

- **`read_office`** — reads OOXML Office documents (`.docx`, `.xlsx`, `.pptx`) inside the workspace without external runtimes.
- **Non-UTF-8 `web_fetch` decoding** — decodes common non-UTF-8 charsets before returning page content.
- **MCP dynamic refresh** — reload MCP server tools dynamically without restarting the gateway.

## Tool chat scope

Each tool card has separate **Private** and **Group** switches; `enabled` is derived from them (either one on means enabled). Group covers group/public/channel-style chats.

```json
"write_file": {
  "enabled": true,
  "chat_scope": { "private": true, "group": false }
}
```

- All tools are enabled by default except hardware tools (`i2c`, `spi`, `serial`) and the optional CLI integrations (`bilibili`, `xiaohongshu`).
- Hard private-only (Group locked off): `exec`, `run_program`, `find_skills`, `install_skill`, `mcp` + discovery tools, `zhihu_knowledge`, `zhihu_tools`.
- Other file/media/search/message/cron tools default to private + group; channel capabilities, credentials and tool-specific gates still apply.
- `memory` has no card and keeps its audience filtering for group/public chats.

## Sensitive Data Filtering

Before tool results are sent to the LLM, PicoClaw can filter sensitive values (API keys, tokens, secrets) from the output. This prevents the LLM from seeing its own credentials.

See [Sensitive Data Filtering](/docs/sensitive-data-filtering) for full documentation.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `filter_sensitive_data` | bool | `true` | Enable/disable filtering |
| `filter_min_length` | int | `8` | Minimum content length to trigger filtering |

## Web Tools

Web tools are used for web search and fetching.

In config schema `3`, `tavily` uses `api_keys` (an array). A singular `api_key` is an unknown field and fails strict config validation. `deepseek_search` uses a singular `api_key`.

### Web Fetcher

General settings for fetching and processing webpage content.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | true | Enable the webpage fetching capability |
| `fetch_limit_bytes` | int | 10485760 | Maximum size of the webpage payload to fetch, in bytes (default is 10MB) |
| `format` | string | `"plaintext"` | Output format of the fetched content. Options: `plaintext` or `markdown` (recommended) |

### DeepSeek Search

DeepSeek Search uses the [DeepSeek Search API](https://api-docs.deepseek.com/zh-cn/guides/search/) with a Bearer API key. `count` is limited to 1–50. It supports text search plus image search through `text_to_image` (text-to-image) and `image_to_image` (reverse image search). The same `tools.web.deepseek_search` settings power both `web_search` and `send_image`.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | false | Enable DeepSeek Search |
| `api_key` | string | -- | DeepSeek API key |
| `base_url` | string | `https://api.deepseek.com/v1/tools/search` | DeepSeek Search API URL |
| `max_results` | int | 10 | Maximum number of results |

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

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | false | Enable Zhihu Search |
| `access_secret` | string | -- | Access Secret from the Zhihu developer console |
| `base_url` | string | `https://developer.zhihu.com/api/v1/content/global_search` | Zhihu global search API URL |
| `max_results` | int | 10 | Maximum number of results |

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

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | false | Enable Tavily search |
| `api_keys` | string[] | -- | One or more Tavily API keys for rotation |
| `base_url` | string | -- | Custom Tavily API base URL |
| `max_results` | int | 5 | Maximum number of results |

### SerpAPI

SerpAPI powers both web search (Google engine) and image search (Google Images). It requires a SerpAPI key. SerpAPI is used for text image search only; reverse image search is provided by DeepSeek Search.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | false | Enable SerpAPI for `web_search` and `send_image` |
| `api_key` | string | -- | SerpAPI key |
| `base_url` | string | `https://serpapi.com/search.json` | SerpAPI search endpoint |
| `max_results` | int | 10 | Maximum results per request |

### Web Proxy

All web tools (search and fetch) can use a shared proxy:

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `proxy` | string | -- | Proxy URL for all web tools (http, https, socks5) |
| `fetch_limit_bytes` | int64 | 10485760 | Maximum bytes to fetch per URL (default 10MB) |

### Additional Web Settings

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `prefer_native` | bool | true | Prefer provider's native search over configured search engines |
| `private_host_whitelist` | string[] | `[]` | Private/internal hosts allowed for web fetching |

### `web_search` Tool Parameters

At runtime, the `web_search` tool accepts the following parameters:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `query` | string | yes | Search query string |
| `count` | integer | no | Number of results to return. Default: `10`, max: `10` |
| `range` | string | no | Optional time filter: `d` (day), `w` (week), `m` (month), `y` (year) |

If `range` is omitted, PicoClaw performs an unrestricted search.

**Example `web_search` call:**

```json
{
  "query": "ai agent news",
  "count": 10,
  "range": "w"
}
```

### Web Tools Configuration Example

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


## Media & Speech Tools

The `generate_image` and `transcribe_audio` tools are disabled by default and default to private-only (`chat_scope.private=true`, `chat_scope.group=false`). Configure image generation on the dashboard **Tools → Image Generation** tab and speech recognition on the **Voice** page; the active Provider is pre-filled with TeleAI, with Agnes Image 2.5 Flash also pre-configured, and every field remains editable.

### Image generation (`generate_image`)

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.generate_image.enabled` | bool | `false` | Enable the image-generation tool |
| `tools.generate_image.active_provider` | string | `teleai` | Provider profile used for generation (`teleai` or `agnes`) |
| `tools.generate_image.providers.<id>.base_url` | string | `https://api-maas.teleai.com.cn` | Provider API origin |
| `tools.generate_image.providers.<id>.submit_path` | string | `/aipaas/mllm/v1/aiGeneratedImage/multimodal` | Submission endpoint path |
| `tools.generate_image.providers.<id>.query_path` | string | `/aipaas/lm/v1/asyncResult/query` | Async result polling path |
| `tools.generate_image.providers.<id>.file_base_url` | string | `https://api-maas.teleai.com.cn/aipaas-file/lm` | Prefix for relative result paths |
| `tools.generate_image.providers.<id>.timeout_seconds` | int | `600` | Overall polling timeout (clamped 60–1800) |
| `tools.generate_image.providers.<id>.poll_interval_seconds` | int | `3` | Poll interval (clamped 1–10) |
| `tools.generate_image.providers.<id>.size` | string | `2K` | Agnes output size tier (`1K`, `2K`, `3K`, `4K`) |
| `tools.generate_image.providers.<id>.download_timeout_seconds` | int | `120` | Per-image download timeout |

Credentials (`api_key`, optional `app_id`) belong in `.security.yml`, never in `config.json`. Two profiles are pre-configured: `teleai` (asynchronous Xing-Image2.0) and `agnes` (`agnes-image-2.5-flash`, synchronous `POST https://apihub.agnes-ai.cn/v1/images/generations`). Generated images use the `generate-image-*` cache prefix; **Tools → Image Generation → Image cache → Clean image cache** (`POST /api/tools/image-cache/clean`) removes regular `generate-image-*` image files older than one minute without touching `send-image-*` or `tts-*.mp3`.

Before calling the image provider, `generate_image` asks the agent's text model for a fast, tool-free prompt refinement that resolves unfamiliar entities and expands a brief request into visual detail (20s timeout, 600-token cap, normalized and capped at 2000 characters, falling back to the original prompt on failure). Right before invoking the provider, the effective prompt is sent back to the originating chat (10s timeout; delivery failures log a warning and do not block generation). The active model is the agent's current text model; no extra configuration is required.

### Speech recognition (`transcribe_audio`)

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.transcribe_audio.enabled` | bool | `false` | Enable the speech-to-text tool |
| `tools.transcribe_audio.auto_transcribe_inbound` | bool | `true` | Automatically transcribe inbound audio when the tool is enabled |
| `tools.transcribe_audio.active_provider` | string | `teleai` | Provider profile used for transcription |
| `tools.transcribe_audio.providers.<id>.short_path` | string | `/aipaas/voice/v1/asr/short` | Short speech recognition endpoint path |
| `tools.transcribe_audio.providers.<id>.model` | string | `短语音识别(2202011)` | Display model name |
| `tools.transcribe_audio.providers.<id>.timeout_seconds` | int | `600` | Overall operation timeout (clamped 60–1800) |
| `tools.transcribe_audio.providers.<id>.device_uuid` | string | `""` | Optional `Device-UUID` header |

- Two providers are pre-configured: **teleai** (short speech 2202011, Base64 PCM with 60-second chunks) and **mimo** (`mimo-v2.5-asr`, OpenAI-compatible data URL, wav/mp3 up to 10 MB Base64). Select one with `active_provider`.
- `ffmpeg` must be installed on the gateway host to decode/convert local audio.
- `tools.transcribe_audio.providers.<id>.language` (`auto`/`zh`/`en`) applies to MiMo ASR.
- `file_path`, `query_path`, `stream_path`, `public_base_url` and `poll_interval_seconds` remain only for 1.2.6 config compatibility and are ignored.
- The `transcribe_audio` card reports `blocked` / `requires_asr_provider` until an API key is configured; `generate_image` reports `requires_image_provider`.
- Legacy `voice.model_name` ASR still works when `transcribe_audio` is disabled.

## Exec Tool

The exec tool executes shell commands on behalf of the agent.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | true | Enable the exec tool |
| `allow_remote` | bool | true | Allow non-internal channels; `allowed_chat_kinds` still applies |
| `allowed_chat_kinds` | array | `["private"]` | Only private chats; group/public permanently denied |
| `allow_network` | bool | true | Allow the isolated process to access the network |
| `isolation` | string | `preferred` | `preferred`, `required`, or `off` |
| `maintenance_paths` | array | [] | Absolute paths writable by private maintenance scripts |
| `enable_deny_patterns` | bool | true | Enable default dangerous command blocking |
| `custom_deny_patterns` | array | [] | Custom deny patterns (regular expressions) |
| `custom_allow_patterns` | array | [] | Custom allow patterns -- matching commands bypass deny checks |

### Private Chat Scripts and SQLite Maintenance

`exec` is enabled by default only for private chats. Group and public chats are permanently denied. The deny list is a best-effort guard, not a sandbox; use `tools.exec.isolation` to enforce the process boundary.

The default `memory.db_path=memory/memory.db` is inside the workspace, so a private chat can run:

```sh
sqlite3 memory/memory.db "PRAGMA integrity_check;"
```

If the database is outside the workspace, add its directory to `maintenance_paths`. Back up with `.backup`/`VACUUM INTO` before changes, and run `picoclaw memory audit` plus `recovery-status` afterward.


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

### Default Blocked Command Patterns

By default, PicoClaw blocks these dangerous commands:

- Delete commands: `rm -rf`, `del /f/q`, `rmdir /s`
- Disk operations: `format`, `mkfs`, `diskpart`, `dd if=`, writing to block devices (`/dev/sd*`, `/dev/nvme*`, `/dev/mmcblk*`, etc.)
- System operations: `shutdown`, `reboot`, `poweroff`
- Command substitution: `$()`, `${}`, backticks
- Pipe to shell: `| sh`, `| bash`
- Privilege escalation: `sudo`, `chmod`, `chown`
- Process control: `pkill`, `killall`, `kill -9`
- Remote operations: `curl | sh`, `wget | sh`, `ssh`
- Package management: `apt`, `yum`, `dnf`, `npm install -g`, `pip install --user`
- Containers: `docker run`, `docker exec`
- Git: `git push`, `git force`
- Other: `eval`, `source *.sh`

### Custom Allow Patterns

Use `custom_allow_patterns` to explicitly permit commands that would otherwise be blocked by deny patterns:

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

### Known Architectural Limitation

The exec guard only validates the top-level command sent to PicoClaw. It does **not** recursively inspect child processes spawned by build tools or scripts after that command starts running.

Examples of workflows that can bypass the direct command guard once the initial command is allowed:

- `make run`
- `go run ./cmd/...`
- `cargo run`
- `npm run build`

This means the guard is useful for blocking obviously dangerous direct commands, but it is **not** a full sandbox for unreviewed build pipelines. If your threat model includes untrusted code in the workspace, use stronger isolation such as containers, VMs, or an approval flow around build-and-run commands.

### Exec Configuration Example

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

## Run Program Tool

`run_program` executes an allowlisted program with an argument array and never invokes a shell. It is enabled by default but private-chat only. It is still a same-user process and should use strict isolation.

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

### MCP Workspace Boundary

MCP and discovery tools are enabled by default but **private-chat only**; `restrict_to_workspace` does not inspect arbitrary MCP arguments. Treat MCP servers as host code, use isolation for stdio servers where possible, and do not expose host-access servers to group/public chats.

## Cron Tool

The cron tool is used for scheduling periodic tasks.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | true | Register the agent-facing cron tool |
| `allow_command` | bool | true | Allow command jobs without extra confirmation |
| `exec_timeout_minutes` | int | 5 | Execution timeout in minutes, 0 means no limit |

For schedule types, execution modes (`deliver`, agent turn, and command jobs), persistence, and the current command-security gates, see [Scheduled Tasks and Cron Jobs](/docs/cron).

## Reaction Tool

The reaction tool adds a reaction (emoji) to a message. It is registered automatically and has no configuration options.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `message_id` | string | No | Target message ID; defaults to the current inbound message |
| `channel` | string | No | Target channel (telegram, whatsapp, etc.) |
| `chat_id` | string | No | Target chat/user ID |

When all optional parameters are omitted, the tool reacts to the current inbound message on the current channel.

## MCP (Model Context Protocol)

PicoClaw supports MCP servers for extending agent capabilities with external tools.

### Tool Discovery (Lazy Loading)

When connecting to multiple MCP servers, exposing hundreds of tools simultaneously can exhaust the LLM's context window and increase API costs. The **Discovery** feature solves this by keeping MCP tools *hidden* by default.

Instead of loading all tools, the LLM is provided with a lightweight search tool (using BM25 keyword matching or Regex). When the LLM needs a specific capability, it searches the hidden library. Matching tools are then temporarily "unlocked" and injected into the context for a configured number of turns (`ttl`).

### Global Config

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | false | Enable MCP integration globally |
| `discovery` | object | `{}` | Configuration for Tool Discovery (see below) |
| `servers` | object | `{}` | Map of server name to server config |

### Discovery Config (`discovery`)

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | true | Global default: if `true`, all MCP tools are hidden and loaded on-demand via search; if `false`, all tools are loaded into context. Individual servers can override this with the per-server `deferred` field. |
| `ttl` | int | 5 | Number of conversational turns a discovered tool remains unlocked |
| `max_search_results` | int | 5 | Maximum number of tools returned per search query |
| `use_bm25` | bool | true | Enable the natural language/keyword search tool (`tool_search_tool_bm25`). **Warning**: consumes more resources than regex search |
| `use_regex` | bool | false | Enable the regex pattern search tool (`tool_search_tool_regex`) |

> **Note:** If `discovery.enabled` is `true`, you MUST enable at least one search engine (`use_bm25` or `use_regex`), otherwise the application will fail to start.

### Per-Server Config

| Config | Type | Required | Description |
|--------|------|----------|-------------|
| `enabled` | bool | yes | Enable this MCP server |
| `deferred` | bool | no | Override deferred mode for this server only. `true` = tools are hidden and discoverable via search; `false` = tools are always visible in context. When omitted, the global `discovery.enabled` value applies. |
| `type` | string | no | Transport type: `stdio`, `sse`, `http` |
| `command` | string | stdio | Executable command for stdio transport |
| `args` | array | no | Command arguments for stdio transport |
| `env` | object | no | Environment variables for stdio process |
| `env_file` | string | no | Path to environment file for stdio process |
| `url` | string | sse/http | Endpoint URL for `sse`/`http` transport |
| `headers` | object | no | HTTP headers for `sse`/`http` transport |

### Transport Behavior

- If `type` is omitted, transport is auto-detected:
    - `url` is set -> `sse`
    - `command` is set -> `stdio`
- `http` and `sse` both use `url` + optional `headers`.
- `env` and `env_file` are only applied to `stdio` servers.
- Dashboard edits to a server's `headers` or `env` are saved even while the server is
  disabled; malformed input is reported, and URL/command validation runs only when the
  server is enabled. Disabling a server never starts it.

MCP tools are registered with the naming convention `mcp_<server>_<tool>` and appear alongside built-in tools.

### MCP Configuration Examples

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

*In this example, the LLM will only see the `tool_search_tool_bm25`. It will search and unlock Github or Postgres tools dynamically only when requested by the user.*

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

#### 4) Mixed setup: per-server deferred override

*Discovery is enabled globally, but `filesystem` is pinned as always-visible while `context7` follows the global default (deferred). `aws` explicitly opts in to deferred mode even though it is the same as the global default.*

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

> **Tip:** `deferred` on a per-server basis is independent of `discovery.enabled`. You can keep `discovery.enabled: false` globally (all tools visible by default) and still mark individual high-volume servers as `"deferred": true` to avoid polluting the context with their tools.

## Zhihu content and tools

All Zhihu tools are **enabled by default** but show as blocked until `tools.web.zhihu_search.access_secret` is configured. Site search, hot list and Zhida may be used in private, group and public chats because they return public content; knowledge base and small tools remain private-chat only.

| Setting | Default | Purpose |
|---|---|---|
| `tools.zhihu_site_search.enabled` | `false` | Search Zhihu questions, answers and articles |
| `tools.zhihu_hotlist.enabled` | `false` | Fetch the current Zhihu hot list |
| `tools.zhihu_zhida.enabled` | `false` | Ask Zhihu Zhida (non-streaming) |
| `tools.zhihu_knowledge.enabled` | `false` | List/paginate/search the owner's knowledge bases and upload one explicit workspace file |
| `tools.zhihu_tools.enabled` | `false` | Parse PDFs and generate PPTX from Zhihu answer/article links |
| `tools.zhihu_api.base_url` | `https://developer.zhihu.com` | API origin (scheme + host), not the full global-search endpoint |

- On-site search parameters: `query`, `count` (1–10), optional `sort_by` (e.g. `VoteUpCount:desc`). It searches Zhihu only; `web_search` remains the global-search provider.
- Hot list: `limit` 1–30. Zhida: `query`, optional `model` (`zhida-fast-1p5`/`zhida-thinking-1p5`/`zhida-agent`) and `system`; non-streaming only.
- Knowledge actions: `list`, `items`, `search`, `upload`. Uploads are capped at 100 MB, require a workspace-relative path, and reject absolute paths, `..` and symlink escapes.
- Small tools: `pdf_parse`, `ppt_generate`, `task_status`; task creation is never retried automatically and PDF/PPT share the Zhihu daily small-tool quota (10/day regular, 2/day low quota; successful tasks only).
- `tools.web.zhihu_search.base_url` is a full endpoint; `tools.zhihu_api.base_url` is only the origin. Supplying a full URL to the latter still uses just its origin.

## Bilibili and Xiaohongshu CLI tools

Two opt-in tools wrap locally installed command-line programs. Both are disabled by default and show as blocked until their CLI is on `PATH` (`requires_bili_cli` for `bili`, `requires_xhs_cli` for `xhs`).

| Setting | Default | Purpose |
|---|---|---|
| `tools.bilibili.enabled` | `false` | Enable the `bilibili` tool (`uv tool install bilibili-cli`) |
| `tools.xiaohongshu.enabled` | `false` | Enable the `xiaohongshu` tool (`uv tool install xiaohongshu-cli`) |

- The CLI owns its credentials (`~/.bilibili-cli/credential.json`, `~/.xiaohongshu-cli/cookies.json`, `0700`/`0600`). `login` accepts `method=qrcode` (sends a QR PNG to chat, polls in the background up to ~4 minutes and reports a fixed notice without waking the model; one global login process) or `method=cookies` (writes the model-forwarded user cookie string and verifies it with `status`). Install the commands first (`uv tool install bilibili-cli` and `uv tool install xiaohongshu-cli`); the tools search `PATH` and then the current user's `$XDG_BIN_HOME`, `~/.local/bin` and `~/.local/share/uv/tools/bin`, so systemd user services with a minimal `PATH` work without usernames or machine-specific paths. `bilibili audio` default splitting additionally needs `uv tool install 'bilibili-cli[audio]'` (PyAV). No browser, Camoufox, Xvfb or ffmpeg is required.
- If the gateway still reports a missing CLI, create a system-wide link for the missing command: `sudo ln -s ~/.local/bin/bili /usr/local/bin/bili` and `sudo ln -s ~/.local/bin/xhs /usr/local/bin/xhs`.
- Reads work in private and group chats; login/logout and all write or delete actions are private-chat only. Destructive actions require `confirm=true`. Local file arguments must stay inside the workspace; `bilibili audio` writes under `<workspace>/media/bilibili-audio-*`.
- Only one login/QR process runs at a time; cookies, QR URLs and saved credentials never appear in tool results or logs.

## File Tools

### Read File

The `read_file` tool reads files from the workspace. It supports two modes:

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | true | Enable the read_file tool |
| `mode` | string | `"bytes"` | Read mode: `"bytes"` (offset/length slicing) or `"lines"` (line-number-based slicing) |
| `max_read_file_size` | int | 65536 | Max file size in bytes the tool will read |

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

In `"bytes"` mode the agent specifies byte offsets; in `"lines"` mode it specifies line numbers. Choose `"lines"` when working with source code that the agent frequently navigates by line reference.

### Load Image

The `load_image` tool loads a local image file into the agent's context so vision-capable models can analyze it. Supported formats: JPEG, PNG, GIF, static WebP, and BMP (decoded with `golang.org/x/image`; BMP is transcoded to JPEG before model input; animated WebP is rejected).

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | true | Enable the load_image tool |

```json
{
  "tools": {
    "load_image": {
      "enabled": true
    }
  }
}
```

The tool returns a `media://` reference that the agent loop resolves to a base64-encoded image in the next LLM request. This is distinct from `send_file` (which sends the file to the user); `load_image` makes the image visible to the LLM.

Before an image reaches the model, `tools.image_input` enforces source bytes (default 30 MiB), header dimensions before full decode (max edge 16384, 40 MP per image, 80 MP cumulative per turn), per-message image count (default 20) and model copy bytes (default 5 MiB each, 20 MiB total), downscaling only when the format decodes successfully. Unrecognized/unknown formats, corrupt images and over-limit headers or pixel budgets are rejected instead of falling back to the original. Set `tools.image_input.enabled: false` to disable this policy.

### Send Image

The `send_image` tool handles explicit picture or sticker requests such as “发个图片” or “发个表情包”, and supports reverse image search. In auto mode it searches Tavily, SerpAPI, and/or DeepSeek Search image results, downloads the first usable image into `<workspace>/media/`, and sends it to the current chat. When multiple providers are configured, the order is randomized per request and the other providers are used as fallbacks.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | true | Enable the send_image tool |

```json
{
  "tools": {
    "send_image": {
      "enabled": true
    }
  }
}
```

Query mode uses the same `tools.web.tavily`, `tools.web.serpapi`, and `tools.web.deepseek_search` providers as `web_search`; do not configure separate image-search keys. At least one provider must be enabled with its credentials. A direct `url` argument works without search. Reverse image search uses the `image` argument and is supported only by DeepSeek Search (`image_to_image`); `image` accepts a public `http(s)` URL, a `media://` reference, or a workspace-local path, with local images submitted as Base64. Path access follows `load_image` rules (`restrict_to_workspace` / `allow_read_paths`, including inbound media temp files). DeepSeek accepts JPEG, PNG, GIF and WebP up to 32 MiB (also bounded by the agent `max_media_size`) with a single-edge limit of 10–8192 px; `query` is optional auxiliary text. `url` and `image` are mutually exclusive, and `kind="sticker"` cannot be used with `image`. `kind="sticker"` adds a sticker hint and places GIF/WebP candidates first, but the first successful download wins. Up to five candidates download concurrently, each with a 10-second timeout. Only JPEG, PNG, GIF, static WebP and BMP are accepted; SVG and animated WebP are rejected (falling back to other candidates). Downloaded `send-image-*` files live in the workspace and are removed by the `tools.media_cleanup` schedule (30-minute maximum age, 5-minute scan by default).

### Search Files

`search_files` searches workspace paths (`mode="glob"`) or file contents (`mode="grep"`) without invoking a shell. It respects read restrictions and skips binary files, symlinks, and common dependency/build directories. It is enabled by default via `tools.search_files.enabled`.

### Download File

`download_file` saves a public http(s) URL into the workspace, defaulting to `downloads/<filename>`. It enforces SSRF protection, redirect and size limits, and refuses to overwrite unless `overwrite=true`. It is enabled by default via `tools.download_file.enabled`.

### Question

`question` asks a 2-6 option question. Every channel receives numbered plain text and the user replies with the option number (free text is accepted). The pending question is bound to the same session, channel, and chat and expires after 15 minutes. It is enabled by default via `tools.question.enabled`.

### Todo

`todo` maintains a session-scoped task list with `pending`, `in_progress`, `completed`, and `cancelled` items. At most one item may be `in_progress`. It is visible to the model, is not long-term memory, and is cleared on restart. It is enabled by default via `tools.todo.enabled`.

### Send TTS

The `send_tts` tool converts text to speech and sends MP3 audio to the current chat. Configure MiMo, Qwen-Audio-TTS or Voice Studio on the dashboard **Voice** page, then enable **Allow voice replies** on each channel. The global tool is on by default; the per-channel voice switch still defaults to off.

The tool is explicit: enabling voice does not automatically convert every assistant reply. Telegram sends the generated MP3 as a native voice note through `SendVoice`; WeCom voice messages accept AMR only, so MP3 is delivered as a file attachment. See [Voice Synthesis](./voice.md) for Base URL rules, supported modes and cache cleanup.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | false | Enable the send_tts tool globally |

```json
{
  "tools": {
    "send_tts": {
      "enabled": true
    }
  }
}
```

The legacy `voice.tts_model_name` + `model_list` TTS path remains supported when no direct `voice.tts.active_provider` is configured.

## Skills Tool

The skills tool manages skill discovery and installation via registries like ClawHub.

### Registries

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `registries.clawhub.enabled` | bool | true | Enable ClawHub registry |
| `registries.clawhub.base_url` | string | `https://clawhub.ai` | ClawHub base URL |
| `registries.clawhub.auth_token` | string | `""` | Optional Bearer token for higher rate limits |
| `registries.clawhub.search_path` | string | `""` | Search API path |
| `registries.clawhub.skills_path` | string | `""` | Skills API path |
| `registries.clawhub.download_path` | string | `""` | Download API path |
| `registries.clawhub.timeout` | int | 0 | Request timeout in seconds (0 = default) |
| `registries.clawhub.max_zip_size` | int | 0 | Max skill zip size in bytes (0 = default) |
| `registries.clawhub.max_response_size` | int | 0 | Max API response size in bytes (0 = default) |

### GitHub Integration

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `github.proxy` | string | `""` | HTTP proxy for GitHub API requests |
| `github.token` | string | `""` | GitHub personal access token |

### Search Settings

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `max_concurrent_searches` | int | 2 | Max concurrent skill search requests |
| `search_cache.max_size` | int | 50 | Max cached search results |
| `search_cache.ttl_seconds` | int | 300 | Cache TTL in seconds |

### Skills Configuration Example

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

## Environment Variables

All configuration options can be overridden via environment variables with the format `PICOCLAW_TOOLS_<SECTION>_<KEY>`:

- `PICOCLAW_TOOLS_WEB_TAVILY_ENABLED=true`
- `PICOCLAW_TOOLS_EXEC_ENABLED=false`
- `PICOCLAW_TOOLS_EXEC_ENABLE_DENY_PATTERNS=false`
- `PICOCLAW_TOOLS_CRON_EXEC_TIMEOUT_MINUTES=10`
- `PICOCLAW_TOOLS_MCP_ENABLED=true`

Note: Nested map-style config (for example `tools.mcp.servers.<name>.*`) is configured in `config.json` rather than environment variables.
