---
id: cron
title: Scheduled Tasks & Cron Jobs
---

# Scheduled Tasks & Cron Jobs

PicoClaw stores scheduled jobs in the current workspace and can run them either as agent turns, direct deliveries, or shell commands.

## 1.3.5 Enhancements

- **`gronx` & timezone validation** — cron expressions are validated with `gronx` and honor explicit timezone (`tz`) settings.
- **`run_now` & run history** — trigger scheduled jobs on demand with `run_now` and inspect persisted run history.

## Schedule Types

The cron tool supports three schedule forms:

| Type | Description | One-time? |
|------|-------------|-----------|
| `at_seconds` | Fires once, relative to now. The job is deleted after it runs. | Yes |
| `every_seconds` | Recurring interval, in seconds. | No |
| `cron_expr` | Standard cron expression (e.g. `0 9 * * *`). | No |

### Priority

When multiple schedule fields are provided, the tool uses this priority order: `at_seconds` > `every_seconds` > `cron_expr`.

### CLI Usage

The CLI command `picoclaw cron add` supports recurring jobs only:

- `--every <seconds>` -- recurring interval
- `--cron '<expr>'` -- cron expression

There is no CLI flag for a one-time `at` job today. One-time jobs can only be created through the agent tool.

**Examples:**

```bash
picoclaw cron add --name "Daily summary" --message "Summarize today's logs" --cron "0 18 * * *" --channel wecom --to user123
picoclaw cron add --name "Ping" --message "heartbeat" --every 300 --channel wecom --to user123 --deliver
```

## Execution Modes

Jobs are stored with a message payload and can execute in three modes:

### Agent Turn (`deliver: false`)

This is the **default** mode for the cron tool.

When the job fires, PicoClaw sends the saved message back through the agent loop as a new agent turn. Use this for scheduled work that may need reasoning, tools, or a generated reply.

### Direct Delivery (`deliver: true`)

When the job fires, PicoClaw publishes the saved message directly to the target channel and recipient without agent processing.

The CLI `picoclaw cron add --deliver` flag uses this mode.

### Command Execution

When a cron job includes a `command` field, PicoClaw runs that shell command through the `exec` tool and publishes the command output back to the channel.

For command jobs:
- `deliver` is forced to `false` when the job is created
- The saved `message` becomes descriptive text only; the scheduled action is the shell command
- Command jobs require an internal channel
- The current CLI `picoclaw cron add` command does not expose a `command` flag

## Tool Actions

The agent-facing cron tool supports these actions:

| Action | Description | Required Parameters |
|--------|-------------|---------------------|
| `add` | Create a new scheduled job | `message`, plus one of `at_seconds` / `every_seconds` / `cron_expr` |
| `list` | List all enabled scheduled jobs | -- |
| `get` | Read one job before editing it | `job_id` |
| `update` | Change an existing job without losing its payload | `job_id`, plus the fields to change |
| `remove` | Remove a job by ID | `job_id` |
| `enable` | Enable a disabled job | `job_id` |
| `disable` | Disable a job (keeps it in the store) | `job_id` |

### Tool Parameters

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `add`, `list`, `get`, `update`, `remove`, `enable`, or `disable` |
| `message` | string | For `add` | The reminder/task message to display when triggered |
| `command` | string | No | Shell command to execute directly |
| `command_confirm` | boolean | No | Explicit confirmation flag for scheduling a shell command |
| `at_seconds` | integer | No | One-time: seconds from now (e.g. `600` for 10 minutes) |
| `every_seconds` | integer | No | Recurring interval in seconds (e.g. `3600` for every hour) |
| `cron_expr` | string | No | Cron expression (e.g. `0 9 * * *`) |
| `job_id` | string | For `get`/`update`/`remove`/`enable`/`disable` | Target job ID |

## Configuration & Security

### `tools.cron`

| Config | Type | Default | Description |
|--------|------|---------|-------------|
| `enabled` | bool | `true` | Register the agent-facing cron tool |
| `allow_command` | bool | `true` | Allow command jobs without extra confirmation |
| `exec_timeout_minutes` | int | `5` | Timeout for scheduled command execution (0 = no limit) |
| `command_allowed_remotes` | array | `[]` | Extra remote channels allowed to schedule command jobs |

If you disable `tools.cron.enabled`, the agent can no longer create or manage jobs through the cron tool. The gateway still starts the CronService and keeps the execution callback installed, so already-persisted jobs continue to run.

### `tools.exec` dependency

Scheduled command jobs depend on `tools.exec.enabled` (default: `true`). Command jobs inherit the target chat kind from `payload.chat_type`: private jobs use the private-chat exec policy, while group/public command jobs are permanently rejected. Legacy jobs without `chat_type` fail closed as public until recreated.

If `tools.exec.enabled` is `false`:
- New command jobs are rejected by the cron tool
- Existing command jobs publish a "command execution is disabled" error when they fire

### `allow_command` behavior

`tools.cron.allow_command` defaults to `true`. This is not a hard disable switch. If you set `allow_command` to `false`, PicoClaw still allows a command job when the caller explicitly passes `command_confirm: true`.

Command jobs also require an internal channel. Non-command reminders do not have that restriction.

**Example configuration:**

```json
{
  "tools": {
    "cron": {
      "enabled": true,
      "exec_timeout_minutes": 5,
      "allow_command": true
    },
    "exec": {
      "enabled": true
    }
  }
}
```

## Dashboard Management

The dashboard sidebar includes **Scheduled tasks** (`/cron`). It reads and writes
the same `<workspace>/cron/jobs.json` file as the gateway and CLI, and lists every
job, including disabled ones.

- create, edit, enable/disable, and delete jobs
- inspect schedule, delivery target, mode, last status/error, and next run
- create one-time (`at`), interval (`every`), and cron-expression jobs
- choose the target `channel` and `chat_id`; `chat_type` preserves whether a
  scheduled agent turn runs as a group, direct, or channel conversation
- editing a job without touching its schedule fields (for example renaming it) does
  not submit a new schedule: the original exact schedule (millisecond `atMS`/`everyMs`
  or cron expr/tz) and `nextRunAtMs` are preserved. The next run is recomputed only
  when the schedule actually changes or a disabled job is re-enabled.

The running gateway reloads the file through its existing watcher, so dashboard
changes take effect without restarting it. Creation and update persist the complete
job once (atomic file write with the full payload) and only publish to the in-memory
store/scheduler after the save succeeds; a failed save leaves the previous state and
emits no notification or executable partial job. All `CronService` mutations take a
cross-process lock under `<workspace>/cron/.locks` and reload the latest disk state
before merging, so the gateway, dashboard and CLI cannot overwrite each other's job
edits or run status.

When a job was created from a group chat, the cron tool stores the bare chat ID
together with `payload.chat_type`. QQ targets are normalized by removing
internal `group:` / `direct:` scope prefixes before they are persisted or sent,
because the QQ Bot API only accepts the raw `group_openid` / member OpenID.
Older jobs that already contain a prefixed target are normalized when they run.
An old job whose OpenID was already lowercased by session-scope storage cannot
recover its original case; delete and recreate that job from the chat.

## Persistence & Storage

Cron jobs are stored in:

```
<workspace>/cron/jobs.json
```

By default, the workspace is:

```
~/.picoclaw/workspace
```

If `PICOCLAW_HOME` is set, the default workspace becomes:

```
$PICOCLAW_HOME/workspace
```

Both the gateway and `picoclaw cron` CLI subcommands use the same `cron/jobs.json` file.

### Storage behavior

- One-time `at_seconds` jobs are deleted after they run
- Recurring jobs stay in the store until explicitly removed
- Disabled jobs stay in the store and still appear in `picoclaw cron list`
- Adds and updates are persisted atomically before in-memory state or scheduler notification changes

## Job Lifecycle

```
Job created (enabled=true)
      |
      v
CronService computes nextRunAtMS
      |
      v
Timer fires when nextRunAtMS is reached
      |
      +-- at (one-time) ------> Execute -> Delete job
      |
      +-- every / cron -------> Execute -> Recompute nextRunAtMS
```

Each job tracks execution state:

| Field | Description |
|-------|-------------|
| `nextRunAtMs` | Next scheduled execution time |
| `lastRunAtMs` | Last execution start time |
| `lastStatus` | `ok` or `error` |
| `lastError` | Error message from last failed execution |
