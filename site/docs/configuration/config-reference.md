---
id: config-reference
title: Full Configuration Reference
---

# Full Configuration Reference

Annotated `config.json` example covering the common sections. `config/config.example.json` in the repository is the authoritative complete example.

`"version": 3` here means **config schema version 3**, not a product release version.

For day-to-day model management, Web UI is recommended. Use manual JSON editing for automation templates and advanced deployment workflows.

![Web UI Model Setup](/img/providers/webuimodel.png)

## New optional sections in 1.3.5

Config schema remains **`"version": 3`**; existing `config.json` files load directly. 1.3.5 adds optional configuration support for:

- **`read_office` tool** — OOXML document reader under `tools`.
- **Whisper / OpenAI TTS providers** — selectable providers under `voice`.
- **Quiet hours** — quiet-window deferral for `heartbeat` and proactive outreach.
- **`UsageBudgetConfig`** — standalone token usage ledger and budget breaker thresholds.
- **Optional intent routing weights** — opt-in intent weights for routing (disabled by default).

```json
{
  "version": 3,
  "agents": {
    "defaults": {
      "workspace": "~/.picoclaw/workspace",
      "restrict_to_workspace": true,
      "model_name": "gpt-5.4",
      "max_tokens": 32768,
      "max_tool_iterations": 50,
      "max_parallel_turns": 1
    }
  },
  "model_list": [
    {
      "model_name": "ark-code-latest",
      "model": "volcengine/ark-code-latest",
      "api_keys": [
        "sk-your-volcengine-key"
      ]
    },
    {
      "model_name": "gpt-5.4",
      "model": "openai/gpt-5.4",
      "api_keys": [
        "sk-your-openai-key"
      ],
      "api_base": "https://api.openai.com/v1"
    },
    {
      "model_name": "claude-sonnet-4.6",
      "model": "anthropic/claude-sonnet-4.6",
      "api_keys": [
        "sk-ant-your-key"
      ],
      "api_base": "https://api.anthropic.com/v1"
    },
    {
      "model_name": "gemini",
    },
    {
      "model_name": "deepseek",
      "model": "deepseek/deepseek-chat",
      "api_keys": [
        "sk-your-deepseek-key"
      ]
    },
    {
      "model_name": "loadbalanced-gpt-5.4",
      "model": "openai/gpt-5.4",
      "api_keys": [
        "sk-key1"
      ],
      "api_base": "https://api1.example.com/v1"
    },
    {
      "model_name": "loadbalanced-gpt-5.4",
      "model": "openai/gpt-5.4",
      "api_keys": [
        "sk-key2"
      ],
      "api_base": "https://api2.example.com/v1"
    }
  ],
  "tools": {
    "zhihu_site_search": {
      "enabled": true,
      "chat_scope": { "private": true, "group": true }
    },
    "zhihu_hotlist": {
      "enabled": true,
      "chat_scope": { "private": true, "group": true }
    },
    "zhihu_zhida": {
      "enabled": true,
      "chat_scope": { "private": true, "group": true }
    },
    "zhihu_knowledge": {
      "enabled": true,
      "chat_scope": { "private": true, "group": false }
    },
    "zhihu_tools": {
      "enabled": true,
      "chat_scope": { "private": true, "group": false }
    },
    "zhihu_api": {
      "base_url": "https://developer.zhihu.com"
    },
    "web": {
      "tavily": {
        "enabled": false,
        "api_keys": [
          "YOUR_TAVILY_API_KEY"
        ],
        "max_results": 5
      },
      "deepseek_search": {
        "enabled": false,
        "api_key": "YOUR_DEEPSEEK_API_KEY",
        "max_results": 10
      },
      "zhihu_search": {
        "enabled": false,
        "access_secret": "YOUR_ZHIHU_ACCESS_SECRET",
        "max_results": 10
      },
      "serpapi": {
        "enabled": false,
        "api_key": "YOUR_SERPAPI_KEY",
        "max_results": 10
      },
      "proxy": ""
    },
    "mcp": {
      "enabled": false,
      "servers": {
        "context7": {
          "enabled": false,
          "type": "http",
          "url": "https://mcp.context7.com/mcp"
        },
        "filesystem": {
          "enabled": false,
          "command": "npx",
          "args": [
            "-y",
            "@modelcontextprotocol/server-filesystem",
            "/tmp"
          ]
        },
        "github": {
          "enabled": false,
          "command": "npx",
          "args": [
            "-y",
            "@modelcontextprotocol/server-github"
          ],
          "env": {
            "GITHUB_PERSONAL_ACCESS_TOKEN": "YOUR_TOKEN"
          }
        }
      }
    },
    "cron": {
      "exec_timeout_minutes": 5
    },
    "exec": {
      "enable_deny_patterns": true,
      "custom_deny_patterns": [],
      "custom_allow_patterns": []
    },
    "skills": {
      "registries": {
        "clawhub": {
          "enabled": true,
          "base_url": "https://clawhub.ai",
          "search_path": "/api/v1/search",
          "skills_path": "/api/v1/skills",
          "download_path": "/api/v1/download"
        }
      }
    }
  },
  "heartbeat": {
    "enabled": true,
    "interval": 30
  },
  "devices": {
    "enabled": false,
    "monitor_usb": true
  },
  "gateway": {
    "host": "127.0.0.1",
    "port": 18790,
    "log_level": "warn"
  },
  "channel_list": {
    "telegram": {
      "enabled": false,
      "type": "telegram",
      "allow_from": [
        "YOUR_USER_ID"
      ],
      "reasoning_channel_id": "",
      "settings": {
        "token": "YOUR_TELEGRAM_BOT_TOKEN",
        "base_url": "",
        "proxy": ""
      }
    },
    "discord": {
      "enabled": false,
      "type": "discord",
      "allow_from": [],
      "reasoning_channel_id": "",
      "group_trigger": {
        "mention_only": false
      },
      "settings": {
        "token": "YOUR_DISCORD_BOT_TOKEN",
        "proxy": ""
      }
    },
    "qq": {
      "enabled": false,
      "type": "qq",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "app_id": "YOUR_QQ_APP_ID",
        "app_secret": "YOUR_QQ_APP_SECRET"
      }
    },
    "maixcam": {
      "enabled": false,
      "type": "maixcam",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "host": "0.0.0.0",
        "port": 18790,
        "devices": [
          {
            "device_id": "cam-01",
            "secret": "YOUR_DEVICE_SECRET"
          }
        ]
      }
    },
    "whatsapp": {
      "enabled": false,
      "type": "whatsapp",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "bridge_url": "ws://localhost:3001",
        "use_native": false,
        "session_store_path": ""
      }
    },
    "feishu": {
      "enabled": false,
      "type": "feishu",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "app_id": "",
        "app_secret": "",
        "encrypt_key": "",
        "verification_token": ""
      }
    },
    "dingtalk": {
      "enabled": false,
      "type": "dingtalk",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "client_id": "YOUR_CLIENT_ID",
        "client_secret": "YOUR_CLIENT_SECRET"
      }
    },
    "slack": {
      "enabled": false,
      "type": "slack",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "bot_token": "xoxb-YOUR-BOT-TOKEN",
        "app_token": "xapp-YOUR-APP-TOKEN"
      }
    },
    "line": {
      "enabled": false,
      "type": "line",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "channel_secret": "YOUR_LINE_CHANNEL_SECRET",
        "channel_access_token": "YOUR_LINE_CHANNEL_ACCESS_TOKEN",
        "webhook_path": "/webhook/line"
      }
    },
    "onebot": {
      "enabled": false,
      "type": "onebot",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "ws_url": "ws://127.0.0.1:3001",
        "access_token": "",
        "reconnect_interval": 5,
        "group_trigger_prefix": []
      }
    },
    "wecom": {
      "enabled": false,
      "type": "wecom",
      "allow_from": [],
      "reasoning_channel_id": "",
      "settings": {
        "bot_id": "YOUR_BOT_ID",
        "secret": "YOUR_SECRET",
        "websocket_url": "wss://openws.work.weixin.qq.com",
        "send_thinking_message": true
      }
    },
    }
}
```

## Field Reference

### `version`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `version` | int | `0` | Config schema version. Current version is `3`. New configs should set this to `3`. |

### `agents.defaults`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `workspace` | string | `~/.picoclaw/workspace` | Working directory for the agent (respects `PICOCLAW_HOME`) |
| `restrict_to_workspace` | bool | `true` | Restrict file/command access to workspace |
| `allow_read_outside_workspace` | bool | `false` | Allow file reads outside workspace (when `restrict_to_workspace` is true) |
| `model_name` | string | — | Default model name (must match a `model_list` entry) |
| `model` | string | — | **Deprecated**: use `model_name` instead |
| `model_fallbacks` | array | [] | Fallback model names tried in order if primary fails |
| `max_tokens` | int | 32768 | Maximum tokens per response |
| `temperature` | float | — | LLM temperature 0–2. Clearing it in the dashboard saves `null` and restores the provider default; an explicit `0` is preserved |
| `max_tool_iterations` | int | 50 | Maximum tool call iterations per request |
| `max_parallel_turns` | int | 1 | Maximum concurrent session turns (1 = sequential, max 8; same-session messages stay serialized) |
| `bot_language` | string | `zh` | Fixed bot command/menu/help/usage/error language: `zh`, `en`, `pt-BR`, `bn-IN` or `cs`. Model replies are not forced |
| `max_media_size` | int | 20971520 | Maximum media file size in bytes (default 20MB) |
| `image_model` | string | — | Model name for image generation |
| `image_model_fallbacks` | array | [] | Fallback image models |
| `routing` | object | — | Intelligent model routing settings (see below) |

#### `routing`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `enabled` | bool | `false` | Enable intelligent model routing |
| `light_model` | string | — | Model name (from `model_list`) to use for simple tasks |
| `threshold` | float | — | Complexity score in [0,1]; messages scoring >= threshold use the primary model, below use `light_model` |

When enabled, PicoClaw scores each incoming message against structural features (length, code blocks, tool call history, conversation depth, attachments) and routes simple messages to a lighter/cheaper model.

### `session`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `dm_scope` | string | derived from `dimensions` | Preset direct-message session scope: `per-channel-peer`, `per-channel`, `per-peer` or `global`. Applies only when `dimensions` is empty. |
| `dimensions` | array | `[]` | Explicit session key dimensions (for example `["chat","topic"]`). Takes precedence over `dm_scope`; custom values leave `dm_scope` empty. |
| `identity_links` | object | `{}` | Identity alias map for session/identity resolution |

The dashboard treats custom `dimensions` without a matching preset as a custom scope: saving unrelated settings does not submit `session.dm_scope` and preserves the existing dimensions and routing. Switching to a preset explicitly submits the selected scope; the backend only rebuilds derived dimensions when `dm_scope` actually changes or the patch includes explicit `dimensions`.

### `evolution`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `llm_enabled` | bool | `false` | Separate opt-in switch for evolution cold-path/judge/draft model calls. Off uses local heuristics only. |
| `llm_allowed_receivers` | array | `[]` | Authorized receivers in `provider` or `provider/model` form. Empty means no external model calls; each call is checked against this list, and private or unmarked-source records are not sent. |

### `voice.tts`

Provider profiles under `voice.tts.providers.<id>` accept:

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `private_host_whitelist` | array | `[]` | Explicit IP/CIDR allowlist for private or loopback audio URLs returned by Qwen-Audio-TTS or Voice Studio. Empty blocks private destinations. |
| `allow_private_hosts` | bool | `false` | Explicitly allow any private destination for self-hosted TTS audio URLs. Initial URL, redirects and dialed IPs are checked by the download guard. |

### `model_list[]`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `model_name` | string | Yes | Alias used in `agents.defaults.model_name` |
| `model` | string | Yes | `vendor/model-id` format. The leading `vendor/` is used only for protocol/API base resolution and is not sent upstream as-is. |
| `api_keys` | array | Depends | API authentication keys (array; supports multiple keys for load balancing). Required for HTTP-based providers unless `api_base` points to a local server. |
| `api_base` | string | No | Override default API base URL |
| `enabled` | bool | No | Whether this model entry is active. Defaults to `true` during migration for models with API keys or named `local-model`. Set to `false` to disable a model without removing its configuration. |
| `proxy` | string | No | HTTP/SOCKS proxy for this model |
| `request_timeout` | int | No | Request timeout in seconds; `<=0` uses default 120s |
| `rpm` | int | No | Rate limit (requests per minute) |
| `max_tokens_field` | string | No | Override the max tokens field name in API requests |
| `connect_mode` | string | No | Connection mode override |
| `workspace` | string | No | Per-model workspace override |
| `thinking_level` | string | No | Extended thinking level: `off`, `low`, `medium`, `high`, `xhigh`, or `adaptive` |
| `fallbacks` | array | No | Fallback model names for failover |
| `extra_body` | object | No | Additional fields to inject into the API request body |
| `custom_headers` | object | No | Additional HTTP headers to inject into every request to this provider (HTTP-based providers only) |

:::note API Key Behavior in Schema V3
In config schema V3, a singular `model_list[].api_key` is not a valid field and fails strict unknown-field validation. Use `api_keys` and prefer storing real credentials in `.security.yml`. During V1 to V2 migration, legacy `api_key` values were merged into `api_keys` automatically. API keys can use `SecureString` formats: plaintext, `enc://<base64>`, or `file://<path>`. See [Credential Encryption](../credential-encryption.md).
:::

### `gateway`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `host` | string | `localhost` | Gateway listen host |
| `port` | int | 18790 | Gateway listen port |
| `log_level` | string | `warn` | Log verbosity: `debug`, `info`, `warn`, `error`, `fatal`. Can also be set via `PICOCLAW_LOG_LEVEL` env var. |
| `hot_reload` | bool | `false` | Enable hot-reload of config changes |

Set `host: "0.0.0.0"` to make the gateway accessible from other devices.

### Common Channel Fields

All channels support these fields:

| Field | Type | Description |
| --- | --- | --- |
| `enabled` | bool | Enable/disable the channel |
| `allow_from` | array | User IDs allowed to use the bot (empty delegates DM access to `dm_policy`) |
| `dm_policy` | string | Per-channel DM policy: `pairing` (default), `allowlist` or `open`. Applies to controlled IM channels; exempts `pico`, `pico_client`, `maixcam`, `mqtt`, `slack_webhook` and `teams_webhook` |
| `reasoning_channel_id` | string | Dedicated channel/chat ID for routing reasoning output |
| `group_trigger` | object | Group chat trigger settings (see below) |
| `placeholder` | object | Placeholder message settings (see below) |
| `typing` | object | Typing indicator settings (see below) |

#### `group_trigger`

| Field | Type | Description |
| --- | --- | --- |
| `mention_only` | bool | Only respond when @-mentioned in groups |
| `prefixes` | array | Keyword prefixes that trigger the bot in groups |

#### `placeholder`

| Field | Type | Description |
| --- | --- | --- |
| `enabled` | bool | Enable placeholder messages |
| `text` | string | Placeholder text shown while processing (e.g., "Thinking...") |

Supported by: Feishu, Slack.

#### `typing`

| Field | Type | Description |
| --- | --- | --- |
| `enabled` | bool | Show typing indicator while processing |

Supported by: Slack.

## Security Configuration

### .security.yml File

PicoClaw supports a dedicated `.security.yml` file for sensitive credentials (API keys, tokens, secrets). It is loaded from the same directory as the active `config.json` (including custom paths set by `PICOCLAW_CONFIG`).

### Key Priority Order

When resolving credentials, PicoClaw applies values in this order:

1. **Environment variables**: Highest priority (`env.Parse` runs after file loading)
2. **.security.yml**: Overrides same-path values from `config.json`
3. **config.json**: Base values

For `model_list` in schema V3, `api_key` in `config.json` is invalid; use `.security.yml` + `api_keys`.

### Configuration Write Safety

Dashboard/API/CLI configuration writers serialize through a cross-process lock in a dedicated `config-write` namespace, with the lock directory beside the config file (normally `PICOCLAW_HOME/.locks`), so saving settings does not conflict with the shared data lock held by a running gateway. `config.json` and `.security.yml` are backed up and published as a pair with atomic rename-over; if publishing the second file fails, the previous pair is restored instead of leaving metadata and secrets on different generations. `LoadConfig` takes a shared read lock so readers never observe a missing file or a mixed pair. Concurrent migrations/changes are retried or rejected rather than silently overwriting newer edits. MCP server `headers` and `env` edits are also saved while the server is disabled; URL/command validation only applies when that server is enabled.

For field-by-field `.security.yml` paths, mapping rules, and complete examples, see [`.security.yml Reference`](./security-reference.md).
