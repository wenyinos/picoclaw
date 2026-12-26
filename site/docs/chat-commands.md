---
id: chat-commands
title: Chat Command Reference
sidebar_label: Chat Command Reference
---

PicoClaw supports interacting with the Agent through chat commands.
> PicoClaw chat commands are defined centrally under `pkg/commands` and are handled by the Agent when a message starts with a command prefix.

Supported prefixes:

- `/` e.g. `/help`
- `!` e.g. `!help`

Telegram-style `/command@botname` is also normalized to the command name.

## 1.3.5 Commands

### `/incognito`

Toggles an ephemeral no-memory session. While active, the conversation does not write long-term memory or trigger extraction.

### `/outbox`

Inspects and manages failed outbound deliveries stored in the bounded outbox (with exponential backoff status).

### `/whoami`

Displays your resolved caller identity, channel context, and any linked `IdentityLinks` canonical identity.

## Command List

### `/start`

Starts or greets the bot. It replies with "Hello! I am PicoClaw 🦞".

Usage: `/start`

### `/stop`

Stops the current generation or running turn for the conversation.

### `/help`

Shows all available commands with short descriptions.

Usage: `/help`

### `/show [model|channel|agents|mcp <server>]`

Shows current configuration or runtime information.

**Subcommands:**

| Subcommand | Description |
|---|---|
| `/show model` | Shows the current model and provider. |
| `/show channel` | Shows the current channel. |
| `/show agents` | Shows registered agents. |
| `/show mcp <server>` | Shows active tools for a specified MCP server. |

### `/list [models|channels|agents|skills|mcp]`

Lists available options or configured resources.

**Subcommands:**

| Subcommand | Description |
|---|---|
| `/list models` | Shows the configured model and provider information. |
| `/list channels` | Lists enabled channels. |
| `/list agents` | Lists registered agents. |
| `/list skills` | Lists installed skills and hints how to use `/use`. |
| `/list mcp` | Lists configured MCP servers, enabled/deferred/connected status, and active tool count. |

### `/use <skill> [message]`

Forces use of a specific installed skill.

**Usage patterns:**

| Pattern | Behavior |
|---|---|
| `/use <skill> <message>` | Uses the specified skill for this message. |
| `/use <skill>` | Arms the skill for the next normal message. |
| `/use clear` or `/use off` | Clears the pending skill override. |

### `/btw <question>`

Asks a side question without changing the current session history. Useful for temporary or interrupting questions.

Usage: `/btw <question>`

Example: `/btw what is 2+2?`

### `/switch model to <name>`

Switches the model used by the current Agent.

Usage: `/switch model to <name>`

:::note
`/switch channel` has been migrated to `/check channel`.
:::

### `/check channel <name>`

Checks whether a channel is available and enabled.

Usage: `/check channel <name>`

### `/clear`

Clears the chat history for the current session.

Usage: `/clear`

Reply: `Chat history cleared!`

### `/context`

Shows current session context and token usage, including message count, used tokens, total context window, compression threshold, compression progress, and remaining tokens.

Usage: `/context`

### `/subagents`

Shows running subagents or the active task tree in the current session. If none are running, it reports that no active tasks exist.

Usage: `/subagents`

### `/reload`

Reloads the configuration file.

Usage: `/reload`

Reply: `Config reload triggered!` or an error message.

## Implementation Locations

| Area | Path |
|---|---|
| Command definitions | `pkg/commands/builtin.go` and `pkg/commands/cmd_*.go` |
| Command parsing | `pkg/commands/request.go` |
| Command execution | `pkg/commands/executor.go` |
| Agent integration | `pkg/agent/agent_command.go` |
| Top-level CLI subcommands | `cmd/picoclaw/main.go` |

## Additional: Top-level CLI Subcommands

Besides chat slash commands, the `picoclaw` binary also provides Cobra CLI subcommands, including:

`picoclaw config` · `picoclaw onboard` · `picoclaw agent` · `picoclaw auth` · `picoclaw gateway` · `picoclaw status` · `picoclaw cron` · `picoclaw mcp` · `picoclaw memory` · `picoclaw migrate` · `picoclaw skills` · `picoclaw model` · `picoclaw update` · `picoclaw version`

These CLI commands and chat commands are separate entry points: CLI commands run in the terminal, while chat commands are triggered through channel messages such as Telegram, Feishu, WeChat, etc.

For detailed CLI command documentation, see [CLI Commands and Parameters](/docs/configuration/cli-parameters).

## IM session commands (1.1.0)

These commands are available from an IM chat when the runtime supports them.

| Command | Purpose |
| --- | --- |
| `/new [title]` | Start a new session for the current chat. |
| `/status` | Show version, model, session, workspace and task state. |
| `/version` | Show the running PicoClaw version. |
| `/model [name]` | List or switch the session model. |
| `/reasoning` | Show the current model; this runtime has no separate reasoning levels. |
| `/compact` | Request context compaction. |
| `/session [id]` | List sessions or bind this chat to a session. |
| `/workspace [name]` | List or switch the agent workspace. |
| `/history [1-5]` | Show the most recent messages in the session. |
| `/steer <text>` | Add an instruction to the running turn. |
| `/batch`, `/send`, `/cancel` | Collect up to 10 private-chat texts, submit or discard them. |
| `/menu` | Show the command menu (native keyboard on QQ when enabled). |
| `/delivery bind <bot_id> <target_id>` | Bind this session to a proactive delivery target. |
| `/approval &lt;id&gt; approve / reject` | Resolve a pending tool approval (native buttons on Discord, Telegram, Feishu and QQ; text fallback elsewhere). |

## Direct-only command scope (1.3.0)

14 sensitive or cross-session commands are marked `DirectOnly` and rejected fail-closed in group/public chats with a localized prompt:

`reload` · `model` · `switch` · `workspace` · `delivery` · `session` · `subagents` · `list` · `show` · `check` · `use` · `batch` · `send` · `cancel`

- `/status` and `/reasoning` stay available in group chats.
- Telegram registers separate private, group and default command scopes; Feishu, QQ, DingTalk and WeCom hide `DirectOnly` commands from group menus.
