---
id: getting-started
title: Getting Started
---

# Getting Started

Get PicoClaw running in 2 minutes.

:::tip Reminder
Please get and verify your API key first. For supported models, see [Model Configuration](./configuration/model-list.md). Web search is **optional**. You can get a free [Tavily API](https://tavily.com) (1,000 free queries/month), or use SerpAPI with an API key.
:::

## Configure with WebUI (`picoclaw-launcher`)

For most users, we recommend configuring through **Launcher WebUI** instead of editing config files first.

1. Start the WebUI launcher directly (no pre-initialization required) via command line:

```bash
picoclaw-launcher
```

Or double-click `picoclaw-launcher` (`picoclaw-launcher.exe` on Windows).

<div style={{textAlign: 'center'}}>
  <img src="/img/launcher.png" alt="picoclaw-launcher icon" width="120" />
</div>

> `picoclaw onboard` is no longer maintained and is being phased out. Prefer `picoclaw-launcher`.

2. Open `http://localhost:18800`. On first launch, finish `/launcher-setup` using
   the one-time token from `~/.picoclaw/launcher-setup-token` (or
   `PICOCLAW_LAUNCHER_SETUP_TOKEN`), then complete the following in the UI:
- Add at least one LLM model and set it as default
- Configure web search in the launcher or in config files; see [Web Search Setup](./configuration/web-search-setup.md)
- Open `/memory` to check long-term memory status
- Start Gateway in Launcher

The launcher binds loopback by default. Remote access requires an explicit
`-public`/`-host` or `PICOCLAW_LAUNCHER_HOST` binding plus your own TLS/access layer;
see [Authentication](./configuration/token_authentication.md#launcher-dashboard-password).

![WebUI](/img/picoclaw-launcher.png)

For more model fields and full config file examples, see [Model Configuration](./configuration/model-list.md).

After configuration is complete, you can start using PicoClaw.
![WebUI](/img/Hello.png)

## Enable Web Search

Without web search enabled, many real-world scenarios (checking the latest information, finding links, fact verification) are significantly limited.
We recommend enabling at least one search engine during initial setup.

Configure search in the launcher's Web Search settings, or edit `config.json` and `.security.yml` directly. See [Web Search Setup](./configuration/web-search-setup.md) for details.

## CLI Command Reference

For CLI commands and `picoclaw-launcher` parameters, see [CLI Commands and Parameters](./configuration/cli-parameters.md).

## Scheduled Tasks

PicoClaw supports reminders and recurring tasks via the `cron` tool:

- **One-time**: "Remind me in 10 minutes"
- **Recurring**: "Remind me every 2 hours"
- **Cron expressions**: "Remind me at 9am daily"

Jobs are stored in `~/.picoclaw/workspace/cron/` and processed automatically.

## Troubleshooting

### Web Search Shows "API key configuration issue"

If you have not configured a search API key yet, this is expected.

To enable web search:

1. **Option 1 (Recommended)**: Get a free [Tavily API key](https://tavily.com) (1,000 free queries/month).
2. **Option 2**: Configure [SerpAPI](https://serpapi.com/) for Google web and image search.
3. **Option 3 (Paid)**: DeepSeek Search uses a DeepSeek API key and is billed per successful request.

### Content filtering errors

Some providers (like Zhipu) have content filtering. Try rephrasing your query or use a different model.

### Telegram bot "Conflict: terminated by other getUpdates"

Only one `picoclaw gateway` instance should run at a time. Stop any other instances.

## API Key Comparison

| Service | Free Tier | Use Case |
| --- | --- | --- |
| **OpenRouter** | 200K tokens/month | Multiple models (Claude, GPT-5, etc.) |
| **Volcengine CodingPlan** | ¥9.9/first month | Best for Chinese users, multiple SOTA models (Doubao, DeepSeek, etc.) |
| **Zhipu** | 200K tokens/month | For Chinese users |
| [**Tavily**](https://tavily.com) | 1000 queries/month | AI Agent optimized search |
| [**DeepSeek Search**](https://api-docs.deepseek.com/zh-cn/guides/search/) | Paid per request | High-quality ranked results |
| **Groq** | Free tier | Fast inference (Llama, Mixtral) |
| **Cerebras** | Free tier | Fast inference (Llama, Qwen) |
