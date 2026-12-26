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

This documentation follows the **`wenyinos/picoclaw` fork** at release **1.3.5**. The
upstream project is [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw). The fork's
0.7–1.3.5 version numbers are an independent release line and do not correspond to
upstream tags; upstream's latest release is v0.3.1.

`dsh-im` refers to the IM channel plugin for DeepSeek Harness (DSH), an external
project. The 1.0.0 release used its 5.13.0 channel surface as the capability-parity
target; dsh-im is not a PicoClaw runtime dependency.

## Why this fork

The 0.7–1.3.5 lines turn the memory V4 foundation into a governed, fail-closed memory
system and add the dsh-im IM capability surface:

| Area | What you get |
| --- | --- |
| 🧠 **Long-term memory** | SQLite is the only runtime source. Schema v4 with ownership domains, review queue and versioned personas. |
| 🔐 **Forgetting** | An independent HMAC ledger records the obligation before deletion; backup/restore and replay are explicit. |
| 🛡️ **Egress control** | Every actual provider call — primary, fallback, retry, streaming, `/btw`, subagents, summaries — can be checked against `allowed_chat_recipients`. |
| 🚦 **Recovery gate** | Unresolved intents or cleanup make memory fail closed instead of serving stale state. |
| 🧾 **Cleanup receipts** | JSONL and Seahorse cleanup report per-locator results; missing receipts are not treated as success. |
| 🖥️ **Companion dashboard** | `/memory` provides overview, search, review, relationship/persona editing, settings, Database maintenance and the 0.7.26 upgrade wizard. |
| 📦 **Portable workspace** | Relative paths, `memory.db` + `forget-ledger.db` as a pair, no machine-specific absolute paths. |
| 💾 **Backup and migration** | Verified memory archives and full-installation archives with queued restores, rollback copies and post-restore health. |

## What's new in 1.3.5

1.3.5 delivers Phases 1–6 across provider streaming/caching, multimodal tools, memory governance, ops/observability, Pico Web, proactive care and routing (memory schema **v4**, config schema **v3**, no migration, existing `config.json` loads directly, **0 new dependencies**).

- **Provider & Multimodal** — Anthropic native streaming and prompt caching, Gemini cache token usage, persistent streaming cooldowns, non-UTF-8 `web_fetch` decoding, the OOXML `read_office` tool, and Whisper/OpenAI TTS providers.
- **Memory & Governance** — ledger HMAC key rotation (`ledger_keys`) and cross-backup `origin_retractions` sync, `/incognito` ephemeral no-memory sessions, persistent `MemoryUseManifest`, LLM and deterministic event-time extraction, B-stage topic suggestions/timeline, communication preference proposals, and enforced `summary_enabled` / `allow_tool_forwarding` guards.
- **Ops, Observability & Pico Web** — persistent `todo` store, cron `gronx`/timezone validation with `run_now` and run history, outbox backoff and `/outbox` CLI, standalone token usage ledger with budget breaker, dynamic `/ready` and Gateway SSE, updater rollback, backup upload/download with export filters, MCP dynamic refresh, and Pico Web native approval cards, non-image uploads and session search/rename/export/fork.
- **Proactive Care & Routing** — quiet hours, commitment proposals, birthday/anniversary scans, multi-target private proactive recall, `IdentityLinks` and `/whoami`, 4-channel `MediaResultSender`, multimodal routing fixes and opt-in intent weights.

## What's new in 1.3.1

1.3.1 adds DeepSeek image search and reverse image search to `send_image`, plus a unified quoted-message context across QQ native, WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu (memory schema **v4**, config schema **v3**, no migration, existing `config.json` loads directly).

- **DeepSeek image search / reverse image search** — `send_image` gains `text_to_image` and `image_to_image` through the existing `tools.web.deepseek_search` settings. The new `image` argument accepts a public URL, a `media://` reference or a workspace-local path; local images are submitted as Base64. Text image search supports Tavily, SerpAPI and DeepSeek; reverse image search uses DeepSeek only.
- **Unified quoted-message context** — QQ native (group/C2C), WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu attach a one-level quoted-message snapshot to the current turn. Quoted text and author enter an `<im_reply_to>` prompt block; quoted images are downloaded and processed through the normal image limits, while quoted files/audio/video stay type/name summaries.
- **Command-safe by design** — quoted content never enters `msg.Content` and never participates in command, approval, question-answer or batch-input decisions. Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE remain unsupported and are tracked in `docs/design/im-reply-reference-followup.zh.md`.

## What's new in 1.3.0

1.3.0 ships Wave 1 (1.0–1.4) along with refined image-prompt previews before generation (memory schema **v4**, config schema **v3**, no migration, existing `config.json` loads directly).

- **Per-channel DM pairing** — new optional `dm_policy` (default `pairing`, also `allowlist` / `open`; exempts `pico`, `pico_client`, `maixcam`, `mqtt`, `slack_webhook`, `teams_webhook`). Unknown DM senders receive a 5-language pairing prompt instead of reaching the agent; approve, reject or revoke requests in the Dashboard channel page (`PICOCLAW_HOME/state/pairing.json`, `0600`).
- **Command scope protection** — 14 sensitive/cross-session commands are marked `DirectOnly` and blocked fail-closed in group/public chats (`/status` and `/reasoning` stay available). Telegram registers scoped menus; Feishu, QQ, DingTalk and WeCom hide `DirectOnly` commands from group menus.
- **Safer approvals & native buttons** — approval prompts include redacted parameter summaries and use per-chat FIFO queues to prevent blind approvals. Native Approve/Reject buttons now cover Discord, Telegram, Feishu and QQ (Pico Web buttons are deferred to Wave 3.4).
- **Group history, WeCom isolation & concurrency fixes** — pre-trigger group-history archiving across 6 channels + `whatsapp_native` (with DingTalk and multi-bot support; unsupported `weixin` claim removed), WeCom/WeComApp instance isolation, and audit fixes `C-2`, `C-4`, `G-4`, `G-5`, `G-10`.
- **Media decoding & prompt previews** — `golang.org/x/image v0.49.0` enables static WebP/BMP decoding (BMP forced to JPEG before model input; animated WebP falls back), and `generate_image` sends the refined prompt back to the originating chat before calling the provider.

## What's new in 1.2.7

1.2.7 adds the Agnes Image 2.5 Flash image provider, LLM prompt refinement before generation, separate generated-image cache cleanup, TeleAI short ASR plus MiMo ASR, code-audit remediation and a virtualized chat message list, while keeping the 1.2.6 media tools and 1.2.5 CLI tools (memory schema **v4**, config schema **v3**, no migration, existing `config.json` loads directly).

- **Image generation** — `generate_image` supports selectable `teleai` (Xing-Image2.0) and `agnes` (`agnes-image-2.5-flash`, synchronous `POST https://apihub.agnes-ai.cn/v1/images/generations`, size tiers `1K`–`4K`). Before generation the agent text model refines the prompt (resolving entities and expanding a brief request into a detailed visual prompt); failures fall back to the original prompt. Outputs use `generate-image-*` and can be cleaned from **Tools → Image Generation → Image cache**.
- **Speech recognition** — `transcribe_audio` uses TeleAI short ASR (2202011) with ffmpeg-decoded 60-second PCM chunks and no public media bridge, or selectable MiMo ASR (`mimo-v2.5-asr`). Both are configured on the **Voice → Speech recognition** card.
- **Code audit remediation & frontend** — pinned_core realm/layer guard, boundary supersede fail-closed, `/reload` fail-closed, `/health` PID only for authenticated requests, strict config/security validation, non-root Docker, CI gates, virtualized chat list (`@tanstack/react-virtual`) and complete five-language strings.

## What's new in 1.2.6

1.2.6 adds optional image-generation and speech-recognition tools while keeping the 1.2.5 CLI tools and 1.2.0 security, concurrency, performance and engineering-quality baseline (memory schema **v4**, config schema **v3**, no migration, existing `config.json` loads directly).

- **Image generation** — `generate_image` creates 1–4 images from a prompt via
  TeleAI Xing-Image2.0 with 7 aspect ratios (`1:1`, `9:16`, `16:9`, `4:3`, `3:4`,
  `2:3`, `3:2`) and 4 quality tiers (`normal`, `highres`, `midres`, `lowres`).
  Results are SSRF- and image-validated, stored under `<workspace>/media/send-image-*`
  and sent through the media store.
- **Speech transcription** — `transcribe_audio` converts a public audio URL or a
  workspace audio file with TeleAI short speech recognition (2202011), supporting
  hotwords (≤500) and punctuation/ITN switches. Local audio is decoded by `ffmpeg`
  to 16 kHz/16-bit/mono PCM and submitted in 60-second chunks; no public file URL
  is required.
- **Defaults and configuration** — both tools are disabled by default and
  private-only (`chat_scope.private=true`, `chat_scope.group=false`). Image
  generation is configured under **Tools → Image Generation**; speech recognition
  is configured on the **Voice → Speech recognition** card. The active provider is
  pre-filled with TeleAI and editable. Credentials stay in `.security.yml`; GET
  responses expose only `api_key_set` / `app_id_set`. Cards show
  `requires_image_provider` / `requires_asr_provider` until a key is configured.
- **Timeouts** — default total timeout is 600s (60–1800); image polling defaults
  to 3s. Streaming ASR is not wired yet.

## What's new in 1.2.5

1.2.5 adds two optional local CLI tools (disabled by default): `bilibili`
(`bili`, `uv tool install bilibili-cli`) and `xiaohongshu` (`xhs`,
`uv tool install xiaohongshu-cli`) with `requires_bili_cli` / `requires_xhs_cli`
blocked states, group read-only / private login and write gates, `confirm=true`
deletes, workspace-only paths, QR PNG login with background polling and cookie
login to CLI-owned credential files.

## What's new in 1.1.7

1.1.7 adds owner-approved Web-chat boundary proposals. Models may create
`boundary_add` / `boundary_correct` plans only from Pico-type Web chats listed in
`memory.boundary_proposal_channels` (default `["pico"]`). The plans are stored as
pending `memory_change_plans`, never enter prompts, and require an authenticated
owner approval or rejection in the memory dashboard. Approval rechecks the payload
digest and target row revision; `supersedes_id` targeting a boundary rule also goes
through the proposal path. IM channels, models and the CLI cannot approve. The release
also fixes a Cron `Start`/`Stop` race that could leave the run loop blocked after an
immediate stop. Schema v4 and config schema v3 are unchanged; no migration is required.

## What's new in 1.1.6

1.1.6 fixes cross-process configuration and Cron concurrency. Config writes use a dedicated `config-write` lock namespace and a lock directory beside the config file, so saving settings from the dashboard or CLI works while the gateway is running; `LoadConfig` takes a shared read lock and `config.json`/`.security.yml` are published with copy-backup plus atomic rename-over and rollback. Cron `CronService` mutations of `<workspace>/cron/jobs.json` serialize across the gateway, dashboard and CLI through a cross-process lock (under `<workspace>/cron/.locks`) and reload the latest disk state before merging. Schema v4 and config schema v3 are unchanged; no migration is required.

## What's new in 1.1.5

1.1.5 is the security and reliability hardening release from the 2026-12 code review. It keeps schema v4 and config schema v3 unchanged and existing `config.json` files loadable. It tightens memory backup/restore proof and fail-closed recovery, channel authentication (WeComApp, MaixCam, MQTT, Email, LINE), Dashboard setup-token and server-side session handling, updater source/checksum enforcement (no publisher signature requirement), image/ASR/TTS safeguards, configuration atomic writes and reload, frontend race fixes, five-language coverage, and release/Docker/installer hardening.

## What's new in 1.1.3

1.1.3 adds verified memory and full-installation backups. Memory backups
checkpoint the WAL, snapshot `memory.db` and `forget-ledger.db` with
`VACUUM INTO`, verify the archive by reading it back and rotate a configurable
number of copies. Full archives add config, secrets, launcher auth, home state
and the workspace for machine-to-machine migration.

Restores are queued and applied before the store or configuration opens. The
dashboard shows pending archive details and the last restore health, supports
cancellation, and keeps `pre-restore-*` rollback copies. A cross-process lock
serializes launcher, gateway and CLI operations. Schema v4 and config schema v3
are unchanged.

## What's new in 1.1.2

1.1.2 removes SILK outbound and restores MP3 delivery. QQ uploads the original
`send_tts` MP3 as a `file_type=3` voice message; Weixin sends it as a complete
file attachment. SILK was not playable in production: go-silk output failed in
QQ (the reference dsh-im/QQ SDK path uses silk-wasm), and iLink silently drops
bot-direction `voice_item` messages. Legacy SILK config fields are accepted but
ignored.

## What's new in 1.1.1

1.1.1 briefly fixed QQ/Weixin SILK conversion; it is superseded by the 1.1.2 removal. Schema v4 and config
schema v3. `send_tts` produces media typed `voice`, but the 1.1.0 conversion
gate only accepted `audio`, so the MP3 was sent as a file. Both types now
convert, QQ classifies `voice` as a voice upload, and Weixin sends a voice item
with `encode_type=6`. Skip reasons are logged; conversion is verified with the
real 22.968s 24 kHz mono sample and a mocked WeChat upload/send flow.

## What's new in 1.1.0

1.1.0 completes the IM surface while keeping schema v4 and config schema v3.
Existing configs load unchanged.

- **Robot text in five languages** — `agents.defaults.bot_language` (default
  `zh`; also `en`, `pt-BR`, `bn-IN`, `cs`) localizes fixed commands, menus,
  help, usage and errors. Model replies are not forced.
- **SILK voice bubbles (removed in 1.1.2)** — the go-silk path was not playable in QQ and iLink drops bot voice items; 1.1.2 restores MP3 delivery.
- **Outbound reliability** — raw tool-call markup is stripped from final and
  streaming replies, and failed final sends enter a bounded persisted outbox.
- **Channel features** — Telegram scoped allowlists; Feishu topics, command
  panel and assistant-center card; DingTalk card/text format and card menu;
  WhatsApp LID self-chat handling; per-bot `agent_id` and `alias`; channel
  connection tests in the dashboard.
- **Matrix E2EE media** — retained from 1.0.1.

Feishu, DingTalk and WhatsApp P1 behavior is covered by unit and protocol tests;
live tenant verification is still required. The connection test probes
credentials and connectivity rather than sending a chat message.

## 1.0.0: IM parity (retained)

1.0.0 adds the full dsh-im IM capability surface while keeping schema v4 and
config schema v3. Existing configs load unchanged; new features are opt-in.

- **New channels** — WeCom App (`wecom_app`), Email (`email`), Matrix
  (`matrix`, including goolm text E2EE) and iMessage (`imessage`, all platforms,
  text plus image/file attachments).
- **Group history** — optional per-group archive for Telegram, Discord, Slack,
  Feishu, QQ and WhatsApp, with `group_history` / `group_file` tools. Optional
  bounded context injection is a separate switch and is off by default.
- **Queue and recovery** — per-channel `message_mode=steer|queue`; queued
  messages persist across restarts, and an interrupted in-flight turn produces
  one restart notice instead of being replayed.
- **Proactive delivery** — stable `bot_id + target_id` targets, authenticated
  `/api/proactive/send`, dashboard management and `/delivery` session sync.
- **Approvals** — `tools.approval` gates selected tools; Discord renders
  Approve/Reject buttons with requester-only checks and a text fallback.
- **Context and images** — per-channel source blocks/guidance and inbound image
  size/count/model-copy limits.
- **Platform updates** — Feishu live COT/cards/threads/merged-forward, DingTalk
  AI Card/media, QQ native menu, Slack/Discord streaming, WhatsApp native modes,
  WeChat quota queue, and a multi-instance dashboard.

## 0.9.35 retained

- **Evidence-gated retrieval** — entries without lexical, anchor, temporal or
  meaningful semantic evidence no longer pass on importance/recency alone. No-answer
  queries can return an empty result instead of a fabricated top-k.
- **Calibrated score floors** — `semantic_min_similarity` now defaults to `0.50`;
  `retrieval_min_score` stays at `0.12`, with a higher internal floor for short
  keyword queries. Quantity/duration queries such as `几天`, `多少天` and `7天` get a
  temporal profile so explicit durations rank first.
- **Chunk snippets and fallback weights** — a semantic hit returns the best matching
  chunk snippet with its entry ID; prompt injection labels it `layer/realm/chunk`.
  Whole-entry vectors are only a fallback for entries without chunks and are weighted
  below chunk evidence.
- **Profile and realm ordering** — short English profile facts no longer outrank
  topic memories merely because of importance or real realm; fictional interleaving
  starts with the actual top-scoring realm.
- **Memory dashboard clarity** — Database migration and repair are merged into
  **Database maintenance**, every tab explains its purpose, and a **Restart Gateway**
  button appears in the top-right after saving settings that require a restart.

## Retained from 0.9.32

- **Max Parallel Turns** — the dashboard config page exposes
  `agents.defaults.max_parallel_turns` (1–8, default 1). `1` keeps every turn
  sequential; `2–8` lets different sessions run in parallel while same-session
  messages stay serialized. A gateway restart applies the change.
- **Manual semantic index** — Memory settings now has a **Create index** button that
  calls `POST /api/memory/embeddings/backfill` and processes pending vectors, returning
  the model, processed count and remaining count (plus chunk counts).
- **Missing-table guard** — the manual backfill first checks `entry_embeddings` and
  `entry_embedding_chunks`; when either is missing it returns a clear error and never
  calls the embedding API, and the dashboard button stays disabled until migration.
- **Embedding alias fix** — `memory.embedding_model` accepts a `model_list`
  `model_name` alias and resolves it to the real provider model ID for the
  `/embeddings` request and local vector keys.

## Retained from 0.9.31

- **Voice Studio provider** — Aliyun LingQue as the third TTS provider. The Base URL
  is the platform origin only and maps to the single `/v1/tts/synthesize` endpoint
  with Bearer auth; returned audio is downloaded and validated as MP3.
- **Platform voice IDs** — Voice IDs come from the Voice Studio console: system
  voices or cloned voices, entered as a UUID. PicoClaw ships no fixed list, never
  uploads reference audio and never calls the clone API.
- **Preset and style modes** — style instructions come from a custom preset or
  auto-generation through `voice_request`; requests fix MP3 at 24 kHz with volume 50,
  rate 1.0 and pitch 1.0. The memory schema stays v4 and existing `config.json`
  files still load.

## Retained from 0.9.30

- **Companion state (opt-in, default off)** — assistant mood driven by relationship
  events with half-life decay, owner-confirmed relationship stages, and relationship
  milestones in the fixed block. No schema change; `dependent_risk` is a protective
  mode, not a closer stage.
- **Zhihu content and tools** — on-site search, hot list, Zhida, knowledge-base
  list/search/upload and PDF/PPT small tools. All five reuse the existing
  `tools.web.zhihu_search.access_secret`; knowledge base and small tools are
  private-chat only.
- **Tool chat scope** — every tool card has Private/Group switches. All tools default
  on except hardware; `skills`, MCP, `exec`, `run_program`, `zhihu_knowledge` and
  `zhihu_tools` are private-chat only.

## Retained from 0.9.21

- **Global agent temperature** — the dashboard config page exposes
  `agents.defaults.temperature` (0–2, empty uses the provider default), applied to
  all agent model calls.
- **`memory` search `limit`** — the tool accepts `limit` (1–50, default 20, clamped)
  instead of rejecting model-supplied pagination.

## Retained from 0.9.20

- **Reliable QQ reconnects** — the GoQQBot v0.3.0 transport owns access-token refresh
  and WebSocket reconnects, with zero 4004/9005 errors over the verified 10-hour
  deployment window.

## Retained from 0.9.16

- **Semantic search through the `memory` tool** — the tool's `search` action supplies
  a query vector and shares the prompt-retrieval LRU cache, with lexical fallback.
- **Per-domain personas** — `personas.domain_id` (a required repair column with an
  explicit migrate) keeps one active persona per memory domain with a legacy fallback.

## Retained from 0.9.15

- **Model-based memory extraction (opt-in)** — `llm_extraction_enabled` plus
  `extract_model` let the model propose structured memories with automatic fallback to
  rule extraction. Candidates keep the governed write path: layer whitelist, clamped
  scores, review queue when required, and `extraction_model`/`prompt_version`
  provenance.
- **Proactive outreach (opt-in)** — `proactive_recall_enabled` evaluates due
  commitments, scheduled memories, mood check-ins noted during extraction and a silence
  greeting (`proactive_silence_hours`, default 72). One candidate per heartbeat, shared
  daily cap and topic cooldown, group/public chats skipped, fail-closed delivery states.
- **Semantic retrieval (opt-in)** — `semantic_retrieval_enabled` plus `embedding_model`
  add a sixth retrieval channel over locally stored vectors (`entry_embeddings`) with
  SQL permission filters, content-hash freshness, model isolation and a query-vector LRU
  cache; any failure falls back to the lexical channels. Older v4 databases need the
  optional `picoclaw memory migrate` (also available inline on the memory settings page).
- **Memory domains (opt-in)** — `domain_routes` maps a channel (optionally one chat) to
  a memory domain so different relationships keep separate memories; unrouted chats stay
  in the isolated legacy domain. Persona remains chat-bound.
- **Retained surface**: the 0.9.6 Zhihu search and workspace/memory file policy, 0.9.5
  private-chat execution policy, strict bwrap isolation, 0.9.0 Go 1.27.4 runtime,
  API-key authentication, QQ routing, `/cron` dashboard, V4 memory, voice/Telegram
  delivery and unified search remain available.

The 0.7.26 one-time Database repair wizard remains available. See the
[changelog](./changelog.md) for previous releases.

## Core capabilities

- **Chat channels** — Telegram, Discord, Slack, Feishu/Lark, WeCom, WeChat, QQ,
  DingTalk, LINE, IRC, MQTT, VK, DeltaChat, WhatsApp (bridge or native) and the
  Pico WebSocket UI.
- **Model providers** — 40 provider IDs, OpenAI-compatible endpoints, Anthropic,
  Gemini, Bedrock, Azure, local runtimes and fallback chains.
- **Tools** — files, shell, web search/fetch, messaging, media, MCP, skills, cron,
  heartbeat, hooks and async sub-agents.
- **Voice** — MiMo, Qwen-Audio-TTS and Voice Studio providers, MP3 output, per-channel opt-in and
  automatic audio-cache cleanup.
- **Interfaces** — CLI (`onboard`, `agent`, `gateway`), desktop launcher, Docker and
  Android/Termux.

## Current boundaries of note

- The launcher listens on loopback by default; first setup requires the local
  one-time token from `$PICOCLAW_HOME/launcher-setup-token` or
  `PICOCLAW_LAUNCHER_SETUP_TOKEN`.
- Docker Compose builds local `picoclaw-local:*` images and does not pull upstream
  images; rebuild with `docker compose ... build` or `up --build`.
- Official updates verify a matching SHA-256 checksum and update the fixed
  `picoclaw-launcher` target for `stable`/`nightly`. Publisher signature
  verification is not implemented.
- Voice TTS validates full MP3 structure, sanitizes provider errors and blocks
  private audio URL destinations unless explicitly configured; manual/background
  cleanup only removes regular `tts-*.mp3` files older than one minute.
- Image input rejects unknown/unrecognized formats and over-limit pixel headers
  instead of passing the original through. LINE is outbound text-only; Email
  requires authenticated aligned mail headers; MQTT always verifies TLS.
- The documentation site build requires Node.js >=22.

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
