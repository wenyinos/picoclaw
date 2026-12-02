---
id: index
title: Configuration Overview
sidebar_label: Overview
---

# Configuration

Config file: `~/.picoclaw/config.json`

:::tip Config Version 3
Config schema version `3` is the current format. New configs should include `"version": 3` at the top level. Existing V0/V1/V2 configs are automatically migrated on first load. See the [Migration Guide](../migration/model-list-migration.md) for details.
:::

For a smoother setup experience, we recommend using Web UI as the primary way to configure and manage models.

![Web UI Model Setup](/img/providers/webuimodel.png)

## Sections

| Section | Purpose |
| --- | --- |
| `version` | Config schema version (current: `3`) |
| `agents.defaults` | Default agent settings (`model_name`, `model_fallbacks`, workspace, limits) |
| `agents.dispatch` | Route messages to specific agents by channel/context (`rules`) |
| `model_list` | LLM provider definitions and credentials |
| `channel_list` | Chat app integrations |
| `memory` | SQLite long-term memory settings |
| `tools` | Web search, exec, cron, skills, MCP |
| `evolution` | Agent self-evolution records |
| `hooks` | Hook processes and runtime events |
| `events` | Event logging |
| `voice` | Speech-to-text and text-to-speech models |
| `heartbeat` | Periodic task settings |
| `gateway` | HTTP gateway host/port and log level |
| `devices` | USB device monitoring |

## Workspace Layout

PicoClaw stores data in your configured workspace (default: `~/.picoclaw/workspace`):

```
~/.picoclaw/workspace/
├── sessions/          # Conversation sessions and history
├── memory/            # memory.db + forget-ledger.db (SQLite)
├── state/             # Persistent state (last channel, etc.)
├── cron/              # Scheduled jobs database
├── skills/            # Custom skills
├── AGENT.md           # Agent behavior guide (AGENTS.md is the legacy name)
├── HEARTBEAT.md       # Periodic task prompts (checked every 30 min)
├── IDENTITY.md        # Agent identity
├── SOUL.md            # Agent soul
└── USER.md            # User preferences
```

## Environment Variables

Most config values can be set via environment variables using the pattern `PICOCLAW_<SECTION>_<KEY>` in UPPER_SNAKE_CASE:

```bash
export PICOCLAW_AGENTS_DEFAULTS_MODEL_NAME=my-model
export PICOCLAW_HEARTBEAT_ENABLED=false
export PICOCLAW_HEARTBEAT_INTERVAL=60
export PICOCLAW_AGENTS_DEFAULTS_RESTRICT_TO_WORKSPACE=false
```

### Special Environment Variables

| Variable | Description |
| --- | --- |
| `PICOCLAW_HOME` | Override PicoClaw home directory (default: `~/.picoclaw`). Changes the default location of the `workspace` and other data directories. |
| `PICOCLAW_CONFIG` | Override the path to the configuration file. Directly tells PicoClaw which `config.json` to load, ignoring all other locations. |
| `PICOCLAW_LOG_LEVEL` | Override gateway log level (see below) |

**Examples:**

```bash
# Run picoclaw using a specific config file
PICOCLAW_CONFIG=/etc/picoclaw/production.json picoclaw gateway

# Run picoclaw with all its data stored in /opt/picoclaw
PICOCLAW_HOME=/opt/picoclaw picoclaw agent

# Use both for a fully customized setup
PICOCLAW_HOME=/srv/picoclaw PICOCLAW_CONFIG=/srv/picoclaw/main.json picoclaw gateway
```

## Gateway Log Level

`gateway.log_level` controls Gateway log verbosity and is configurable in `config.json`:

```json
{
  "gateway": {
    "log_level": "warn"
  }
}
```

When omitted, the default is `warn`. Supported values: `debug`, `info`, `warn`, `error`, `fatal`.

You can also override this with the environment variable `PICOCLAW_LOG_LEVEL`.

## Security Configuration

PicoClaw supports separating sensitive data (API keys, tokens, secrets) from your main configuration by storing them in a `.security.yml` file. See [`.security.yml Reference`](./security-reference.md) for field mapping and overlay rules, [Security Sandbox](./security-sandbox.md) for workspace restrictions, and [Credential Encryption](../credential-encryption.md) for encrypted secret formats.

Key benefits:
- **Security**: Sensitive data is never in your main config file
- **Easy sharing**: Share `config.json` without exposing API keys
- **Version control**: Add `.security.yml` to `.gitignore`
- **Flexible deployment**: Different environments can use different security files

## Agent dispatch

Use `agents.dispatch.rules` to route incoming messages to different agents by channel, account, or context. The top-level `bindings` object from schema v2 is removed during migration. For example, route all Telegram DMs from a specific user to a support agent, or route an entire Discord server to a sales agent.

See the [Full Config Reference](./config-reference.md) for the complete dispatch specification.

## Quick Links

- [Model Configuration (model_list)](./model-list.md) — add LLM providers
- [Security Sandbox](./security-sandbox.md) — workspace restrictions and `.security.yml`
- [`.security.yml` Reference](./security-reference.md) — field-by-field mapping and precedence
- [Token Authentication](./token_authentication.md) — gateway API and web login access tokens
- [Heartbeat](./heartbeat.md) — periodic tasks
- [Tools Configuration](./tools.md) — web search, exec, cron
- [Credential Encryption](../credential-encryption.md) — encrypt API keys with `enc://`
- [Full Config Reference](./config-reference.md) — complete annotated example
