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

This documentation follows the **`wenyinos/picoclaw` fork** at release **0.8.10**. The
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

## What's new in 0.8.10

- **Voice replies on intent**: explicit requests such as “讲个笑话” or
  “sing a song” call `send_tts`; the voice message is the whole reply and is not
  duplicated as text.
- **Stop generation**: the chat composer can send a silent control frame that
  aborts the current turn without creating a `/stop` message or a stop confirmation.
- **Custom or auto-generated direction**: MiMo design and Qwen style modes use a
  fixed backend preset or one concise sentence generated from `voice_request`;
  custom presets are authoritative and cannot be empty.
- **Channel delivery**: QQ inbound voice uses platform `asr_refer_text` only; missing
  text gets “没听清，再说一遍”. WeChat sends native `VoiceItem` MP3.
- **Five-language dashboard**: the Voice and Memory pages are localized in English,
  Simplified Chinese, Brazilian Portuguese, Bengali, and Czech.

The 0.8.0 voice foundation remains: global Voice page, independent MiMo/Qwen-Audio-TTS
profiles, per-channel opt-in, QQ MP3 voice messages, and TTS cache cleanup. The 0.7.26
one-time Database repair wizard remains available. See the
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
