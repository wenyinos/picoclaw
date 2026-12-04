---
id: intro
title: Introduction
sidebar_label: Introduction
slug: /
---

# PicoClaw: a personal AI assistant that remembers

PicoClaw is a self-hosted personal AI assistant written in Go. It runs on a laptop, a
home server or a small board, connects to the chat apps you already use, executes
tools, and keeps a workspace you own.

This documentation follows the **`wenyinos/picoclaw` fork** at release **0.8.20**. The
upstream project is [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw).

## Why this fork

The 0.7 line turns the memory V4 foundation into a governed, fail-closed memory system:

| Area | What you get |
| --- | --- |
| 🧠 **Long-term memory** | SQLite is the only runtime source. Schema v4 with ownership domains, review queue and versioned personas. |
| 🔐 **Forgetting** | An independent HMAC ledger records the obligation before deletion; backup/restore and replay are explicit. |
| 🛡️ **Egress control** | Every actual provider call — primary, fallback, retry, streaming, `/btw`, subagents, summaries — can be checked against `allowed_chat_recipients`. |
| 🚦 **Recovery gate** | Unresolved intents or cleanup make memory fail closed instead of serving stale state. |
| 🧾 **Cleanup receipts** | JSONL and Seahorse cleanup report per-locator results; missing receipts are not treated as success. |
| 🖥️ **Companion dashboard** | `/memory` provides overview, search, review, relationship/persona editing, settings, migration, repair and the 0.7.26 upgrade wizard. |
| 📦 **Portable workspace** | Relative paths, `memory.db` + `forget-ledger.db` as a pair, no machine-specific absolute paths. |

## What's new in 0.8.20

- **Picture and sticker replies**: `send_image` detects explicit picture/sticker
  requests, searches Tavily or SerpAPI, downloads up to five candidates concurrently,
  and sends the first usable image. Files are cached under `<workspace>/media`.
- **Workspace tools**: `search_files` provides glob and grep without a shell;
  `download_file` saves public URLs with SSRF, redirect and size checks.
- **Structured dialogue**: `question` sends numbered plain text on every channel and
  maps the next matching reply back to the options. `todo` keeps a session-scoped task
  list with `pending`, `in_progress`, `completed` and `cancelled`.
- **Unified search providers**: `web_search` and `send_image` share the same Tavily and
  SerpAPI keys. Sogou was removed from runtime because of anti-bot blocking; Bing Image
  Search is not included.
- **Tool-library cards**: all new tools appear in the dashboard Tools page with
  independent enable switches.
- **Voice and memory retained**: 0.8.10 intent voice replies, stop generation, MiMo/Qwen
  sources, QQ platform ASR, five-language pages, and the governed memory V4 foundation
  remain available.

The 0.7.26 one-time Database repair wizard remains available. See the
[changelog](./changelog.md) for previous releases.

## Core capabilities

- **Chat channels** — Telegram, Discord, Slack, Feishu/Lark, WeCom, WeChat, QQ,
  DingTalk, LINE, Matrix, IRC, MQTT, VK, DeltaChat, WhatsApp (bridge or native) and the
  Pico WebSocket UI.
- **Model providers** — 42 provider IDs, OpenAI-compatible endpoints, Anthropic,
  Gemini, Bedrock, Azure, OAuth providers, local runtimes and fallback chains.
- **Tools** — files, shell, web search/fetch, messaging, media, MCP, skills, cron,
  heartbeat, hooks and async sub-agents.
- **Voice** — MiMo and Qwen-Audio-TTS providers, MP3 output, per-channel opt-in and
  automatic audio-cache cleanup.
- **Interfaces** — CLI (`onboard`, `agent`, `gateway`), desktop launcher, Docker and
  Android/Termux.

## Start here

- [Getting started](./getting-started.md) — install and run PicoClaw.
- [Long-term memory](./memory.md) — the memory model and configuration.
- [Memory operations](./memory-operations.md) — forgetting, recovery and the one-time
  upgrade wizard.
- [Schema v4 and migration](./memory-schema-v4.md) — explicit database migration.
- [Chat channels](./channels/index.md) — connect a chat app.
- [Providers](./providers/index.md) — configure a model.

## Project links

- GitHub: [`wenyinos/picoclaw`](https://github.com/wenyinos/picoclaw)
- Issues: [`wenyinos/picoclaw/issues`](https://github.com/wenyinos/picoclaw/issues)
- Upstream: [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw)

The memory system stores personal data locally. Protect the workspace and backups, and
do not expose the launcher to untrusted networks.
