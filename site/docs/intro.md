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

This documentation follows the **`wenyinos/picoclaw` fork** at release **0.7.30**. The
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

## What's new in 0.7.30

- **QQ group full messages** via `GROUP_MESSAGE_CREATE`, opt-in and filtered by
  `group_trigger`, with correct `group_openid` / `member_openid` routing.
- **Buttons and interactions**: keyboards, message references, Markdown templates,
  Ark/Embed sends, and `INTERACTION_CREATE` callbacks acknowledged with
  `PUT /interactions/{id}`.
- **Lifecycle notifications** for group membership, join requests, friends and C2C
  receive changes, without entering memory extraction.
- **Optional QQ webhook mode** with `op=13` validation, `X-Bot-Appid` and Ed25519
  signature checks; WebSocket remains the default.
- A bilingual Docusaurus documentation site at
  [wenyinos.github.io/picoclaw](https://wenyinos.github.io/picoclaw/).

The 0.7.26 one-time Database repair wizard remains available. See the
[changelog](./changelog.md) for the full 0.7 line.

## Core capabilities

- **Chat channels** — Telegram, Discord, Slack, Feishu/Lark, WeCom, WeChat, QQ,
  DingTalk, LINE, Matrix, IRC, MQTT, VK, DeltaChat, WhatsApp (bridge or native) and the
  Pico WebSocket UI.
- **Model providers** — 42 provider IDs, OpenAI-compatible endpoints, Anthropic,
  Gemini, Bedrock, Azure, OAuth providers, local runtimes and fallback chains.
- **Tools** — files, shell, web search/fetch, messaging, media, MCP, skills, cron,
  heartbeat, hooks and async sub-agents.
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
