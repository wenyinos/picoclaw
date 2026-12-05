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

DeepSeek Search uses the [DeepSeek Search API](https://api-docs.deepseek.com/zh-cn/guides/search/). The key is sent as a Bearer token; `count` is limited to 1–50.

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
It is disabled by default until an API key is configured.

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

### `send_image`

`send_image` handles explicit requests such as "发个图片", "来张猫图", or
"发个表情包". It searches Tavily and/or SerpAPI image results in auto mode, downloads the
first usable raster image into `<workspace>/media/`, registers it in the media
store, and sends it to the active chat as the reply. With both providers
configured it randomizes which one is tried first and falls back to the next if
that provider fails or returns no downloadable image. The tool is enabled by default.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.send_image.enabled` | bool | `true` | Enable the image search/send tool |

- Query mode uses the same `tools.web.tavily` and `tools.web.serpapi` providers
  as `web_search`; do not configure separate image-search keys. At least one
  provider must be enabled with its API key. A direct `url` argument works
  without search.
- `kind="sticker"` appends a sticker hint to the query; GIF/WebP candidates are
  placed first, but the first successfully downloaded image wins. Stickers are
  still ordinary image files; there is no native sticker message API or built-in
  sticker library.
- Up to five candidates are downloaded concurrently. Each image has a 10-second
  timeout; the whole call remains capped at 60 seconds.
- Only JPEG, PNG, GIF, WebP, and BMP are accepted. SVG is rejected. The default
  maximum is the agent `max_media_size` (20 MB).
- Downloaded files use the `send-image-*` cache prefix. The existing
  `tools.media_cleanup` schedule removes expired registered files and stale
  `send-image-*` orphans; defaults are 30 minutes maximum age and a 5-minute
  scan interval.
- The active channel must implement media delivery. LINE, for example, only
  sends a text placeholder for media and cannot deliver the image itself.

## Workspace Tools

### `search_files`

`search_files` searches workspace paths or file contents without invoking a shell. It supports `mode="glob"` for path patterns such as `**/*.go`, and `mode="grep"` for Go/RE2 regular expressions with an optional `include` glob. It respects read restrictions, skips binary files, symlinks, and common dependency/build directories.

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `tools.search_files.enabled` | bool | `true` | Enable workspace file search |

### `download_file`

`download_file` downloads a public http(s) URL into the workspace. It enforces SSRF protection, redirect limits, the agent `max_media_size` limit, and refuses to overwrite an existing file unless `overwrite=true`.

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

`run_program` executes an allowlisted program with a structured argv and never invokes a shell. It is disabled by default. It is useful for routine operations such as `git status` or `sqlite3` without shell parsing, but it is still a same-user process and must use the strict isolation profile.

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

MCP tools are available by default when their server is configured, but `restrict_to_workspace` does not inspect arbitrary MCP arguments. Treat an MCP server as host code: run stdio servers under the isolation profile when possible, limit server allowlists, and do not expose host-access MCP servers to group/public chats. MCP is not a substitute for a filesystem sandbox. `edit_file` and `append_file` are in-process tools: `isolation` does not wrap them; they rely on `restrict_to_workspace` and allow paths.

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
| `enabled`            | bool | false   | Global default: if `true`, all MCP tools are hidden and loaded on-demand via search; if `false`, all tools are loaded into context. Individual servers can override this with the per-server `deferred` field. |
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
