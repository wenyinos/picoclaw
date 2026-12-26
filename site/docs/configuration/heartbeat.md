---
id: heartbeat
title: Heartbeat (Periodic Tasks)
---

# Heartbeat

PicoClaw can perform periodic tasks automatically. Create a `HEARTBEAT.md` file in your workspace:

```markdown
# Periodic Tasks

- Check my email for important messages
- Review my calendar for upcoming events
- Check the weather forecast
```

The agent reads this file every 30 minutes (configurable) and executes any tasks using available tools.

## 1.3.5 Quiet Hours & Proactive Care

Heartbeat and proactive checks respect configured **quiet hours** so non-urgent outreach is deferred outside active windows, and support commitment proposals, birthday/anniversary scans and multi-target private proactive recall.

## Configuration

```json
{
  "heartbeat": {
    "enabled": true,
    "interval": 30
  }
}
```

| Option | Default | Description |
| --- | --- | --- |
| `enabled` | `true` | Enable/disable heartbeat |
| `interval` | `30` | Check interval in minutes (min: 5) |

**Environment variables:**
- `PICOCLAW_HEARTBEAT_ENABLED=false` — disable heartbeat
- `PICOCLAW_HEARTBEAT_INTERVAL=60` — change interval

## Destination and delivery rules

- Heartbeats only deliver to an explicitly private one-to-one destination
  (`direct`/`private`) taken from one atomic snapshot of the last *real* inbound
  conversation. Synthetic heartbeat turns never overwrite that snapshot.
- Group, channel, unknown or empty destinations fail closed before any model turn
  or proactive candidate is evaluated; the result is not sent.
- Only an exact `HEARTBEAT_OK` response is treated as silent. Other replies are sent
  once to the validated private destination and their delivery outcome is recorded
  as sent, failed or unknown; failures/unknowns do not look like success.
- Heartbeat proactive candidates (see [Proactive delivery](../proactive-delivery.md))
  retry failed or unknown deliveries at most three times with a 10-minute backoff
  before giving up; a delivered or explicitly silent outcome is not retried.

## Async Tasks with Spawn

For long-running tasks (web search, API calls), use the `spawn` tool to create a **subagent**:

```markdown
# Periodic Tasks

## Quick Tasks (respond directly)

- Report current time

## Long Tasks (use spawn for async)

- Search the web for AI news and summarize
- Check email and report important messages
```

**Key behaviors:**

| Feature | Description |
| --- | --- |
| **spawn** | Creates async subagent, doesn't block heartbeat |
| **Independent context** | Subagent has its own context, no session history |
| **message tool** | Subagent communicates with user directly |
| **Non-blocking** | After spawning, heartbeat continues to next task |

## How Subagent Communication Works

```
Heartbeat triggers
    ↓
Agent reads HEARTBEAT.md
    ↓
For long task: spawn subagent
    ↓                           ↓
Continue to next task      Subagent works independently
    ↓                           ↓
All tasks done            Subagent uses "message" tool
    ↓                           ↓
Respond HEARTBEAT_OK      User receives result directly
```

The subagent has access to tools (message, web_search, etc.) and communicates with the user independently without going through the main agent.
