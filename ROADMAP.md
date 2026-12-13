# 🦐 PicoClaw Roadmap

> **Vision**: a self-hosted personal AI assistant and companion runtime that remembers,
> acts and stays private — one Go binary, a portable workspace, and a governed SQLite
> memory system.

This page separates what ships in **1.0.1** from what is explicitly not wired. A
config field or database table is not proof that a capability is active; every memory
capability added since 0.9.15 is opt-in and off by default. `dsh-im` is the IM channel
plugin for DeepSeek Harness (DSH), an external project; its 5.13.0 channel surface is
the parity target, not a runtime dependency.

## Shipped in 1.0.1

- **Matrix E2EE encrypted media**: images, files, audio and video are encrypted
  with AES-256-CTR before upload, sent as `file` objects, verified against their
  SHA-256 digest on receive and decrypted into the media store; plaintext media
  is rejected in encrypted rooms.
- Main schema remains v4, config schema v3; no database or config migration.

## Shipped in 1.0.0 (retained)

- **Full dsh-im IM parity**: WeCom App, Email, Matrix (goolm text E2EE),
  iMessage (all platforms, text and attachments), group history,
  queue/steer persistence, proactive delivery, context enhancement, inbound
  image limits, Discord approval buttons, multi-instance dashboard and an
  expanded bot command set.
- **Native updates**: Feishu live COT/cards/threads/merged-forward, DingTalk AI
  Card/media, QQ native menu, Slack/Discord streaming, WhatsApp native modes and
  a WeChat quota queue.
- Main schema remains v4, config schema v3; new capabilities are opt-in.

## Shipped in 0.9.30 (retained)

### Companion state and Zhihu tools (0.9.30)

- **Companion state (opt-in, default off)**: assistant mood with half-life decay,
  owner-confirmed relationship stage candidates, and relationship milestones in the
  fixed block. No schema change; `dependent_risk` is a protective mode, not a closer
  stage.
- **Zhihu content and tools**: on-site search, hot list, Zhida, knowledge-base
  list/search/upload and PDF/PPT small tools, all sharing
  `tools.web.zhihu_search.access_secret`. Knowledge base and small tools are
  private-chat only; public content tools work in private/group/public chats.
- **Tool chat scope**: per-tool Private/Group switches; every tool defaults on except
  hardware (`i2c`/`spi`/`serial`); `skills`, MCP, `exec`, `run_program`,
  `zhihu_knowledge` and `zhihu_tools` are private-chat only.

### Dashboard and tools (0.9.21)

- Global agent temperature setting on the dashboard config page
  (`agents.defaults.temperature`, range 0–2, empty uses the provider default).
- `memory` tool `search` accepts `limit` (1–50, default 20, clamped); previously a
  model-supplied `limit` was rejected by strict argument validation.
- Full-repository `gofmt` sweep (no behaviour change) and the recorded 0.9.20 QQ
  deployment verification (10 hours with zero 4004/9005).

### QQ channel reliability (0.9.20)

- The QQ transport is GoQQBot v0.3.0: built-in access-token refresh and WebSocket
  reconnect replace botgo v0.2.1's stale-session resume and token-refresh failures,
  fixing repeated `4004 Authentication fail` disconnects after session timeouts.
  Message construction, voice, ASR, buttons, webhook mode and cron sending keep their
  behaviour; botgo remains only as a pure `dto`/`options` type dependency.

### Long-term memory (0.9.16 follow-ups)

- **Semantic search through the `memory` tool**: tool `search` now supplies the query
  vector and shares one LRU cache with prompt retrieval; failures fall back to the
  lexical/temporal channels.
- **Per-domain personas**: `personas.domain_id` (required repair column, explicit
  migrate) with domain-first selection and a `legacy_unassigned` global fallback;
  activating a persona only affects its own scope and domain.

### Long-term memory (0.9.15 opt-in additions)

- **Model-based extraction** (`llm_extraction_enabled`, `extract_model`): structured
  candidates with automatic rule fallback, layer whitelist, clamped scores, review
  queue and `extraction_model`/`prompt_version` provenance.
- **Proactive outreach** (`proactive_recall_enabled`): due commitments, scheduled
  memories, extraction-noted mood check-ins and a silence greeting
  (`proactive_silence_hours`); one candidate per heartbeat, shared daily cap and topic
  cooldown, group/public chats skipped, fail-closed delivery states.
- **Semantic retrieval** (`semantic_retrieval_enabled`, `embedding_model`): sixth
  channel over locally stored vectors with SQL permission filters, content-hash
  freshness, model isolation, query-vector LRU cache and lexical fallback.
- **Memory domains** (`domain_routes`): per-channel (or per-chat) routing of
  extraction, the `memory` tool, retrieval, relationship state and proactive outreach.
- **Optional `entry_embeddings` migration** with `optional_migrations` discovery in the
  dashboard and an inline migration button on the memory settings page.
- **Governed memory base**: schema v4 with ownership domains, review queue, versioned
  personas; independent forget ledger with HMAC selectors, per-backend receipts and
  `recovery-status`; fail-closed recovery gate; send-point egress checks; hybrid
  retrieval with SQL-level filtering before `LIMIT`; owner-only governance.

### Search, tools and interfaces

- Zhihu global search provider `tools.web.zhihu_search` (text-only, default off).
- Shared Tavily/SerpAPI configuration for `web_search` and `send_image`; Sogou removed
  from runtime, Bing Image Search not included.
- `send_image` intent detection, `search_files`, `download_file`, numbered-text
  `question`, session `todo`, image/sticker sending through workspace media cache.
- Multi-provider voice synthesis (MiMo, Qwen-Audio-TTS), per-channel opt-in, Telegram
  native MP3 voice notes, optional rich messages with standard fallback, WeCom media
  fallback.
- 40 model provider IDs, 20+ channel types, MCP, skills, cron, heartbeat, hooks,
  subagents, desktop launcher, Docker and Android/Termux.

### Execution security and platform

- Private-chat-only `exec`; group/public permanently denied, including cron jobs.
- `tools.exec.isolation=preferred|required|off` with a strict bwrap profile.
- Workspace-wide `rm -rf`/`chmod` with workspace-only path guards; `workspace/memory`
  and a custom `memory.db_path` directory protected from direct deletion or replacement
  while `sqlite3` updates remain available.
- Go 1.27.4 minimum toolchain, API-key-only authentication, QQ bare `group_openid`
  routing and `allowed_groups`, `/cron` dashboard, persistent web stop button.
- Bilingual Docusaurus documentation site at
  [wenyinos.github.io/picoclaw](https://wenyinos.github.io/picoclaw/).

## IM channel parity follow-ups

1.0.1 retains the 1.0.0 WeCom App, Email, Matrix (goolm text E2EE and encrypted
media), iMessage attachments, Feishu live COT, DingTalk AI Card/media, QQ native
menu, Slack/Discord/Telegram streaming, WhatsApp native modes, WeChat quota
queue, group history, queue/steer persistence, proactive delivery, context
enhancement, multi-instance dashboard and Discord Approve/Reject approval
buttons with text fallback.

Follow-ups reserved for a later release:

- Matrix encryption UX: interactive device verification, key backup/SSSS, and
  cross-signing management.
- Real-account acceptance for Feishu live COT, DingTalk AI Card, Slack streaming,
  Discord approval buttons, WhatsApp native, WeCom App, Email, iMessage and
  Matrix E2EE. All current tests use httptest/mock transports.
- IM approval for channels other than Discord uses the text fallback; native
  buttons for Telegram/Slack/QQ/Feishu remain optional follow-ups.
- Office Connector is explicitly out of the IM parity scope: it is an AI Office
  cloud connector, not an instant-messaging channel.

## Reserved but not wired

The following exist as configuration fields, tables or APIs, but are not active
production capabilities in 1.0.1:

- Voice cloning, Qwen3-TTS and Qwen inline voice design.
- Automatic voice conversion of every assistant reply and automatic long-audio
  splitting.
- Full persistent `MemoryUseManifest`.
- Temporary no-memory sessions.
- Event-time extraction beyond the deterministic time parser.
- `summary_enabled` (external summarisation) and `allow_tool_forwarding` remain
  non-enforcing fields; `sensitivity_capture` defaults to `explicit_only`.
- **Contextual group auto-reply** is not implemented. Group replies are still driven by
  `mention_only`, `prefixes`, or the permissive "reply to every full group message"
  default. A context buffer plus rule/model reply gate, per-group rate limits, quiet
  hours and text-only defaults are roadmap only; see the explicit boundaries below.

## Explicit boundaries

- Memory is not a security boundary. A process with the same UID and filesystem access
  can bypass the application layer.
- `applied` in the forget ledger means the main-database stage, not that every external
  copy was deleted; `legacy_closed` means the obligation no longer blocks memory, not
  that deletion was verified.
- Group and public chats never see private memories; a channel's `allow_from` list is
  access control, not memory permission.
- `budget_tokens=0` is not a reliable way to disable memory; use explicit enablement
  and permission controls.
- An empty `allowed_chat_recipients` list is compatibility mode, not strict
  default-deny.
- Model extraction, semantic retrieval, proactive outreach and domain routing are
  opt-in and off by default; enabling semantic retrieval sends memory text to the
  configured embeddings provider. Unrouted chats keep the isolated
  `legacy_unassigned` domain, and a routed domain that was not registered stays
  isolated rather than falling back to a whole-database view.
- Model extraction only writes `profile`/`episodic` layers and sends every candidate
  to review when `review_required` is set; semantic retrieval scans all stored vectors
  once enabled (negligible at ten-thousand scale, but evaluate host memory at
  hundred-thousand scale); proactive outreach shares one per-day cap and topic cooldown,
  skips group/public chats, and never turns a due date into a breach verdict.
- A memory domain without its own active persona falls back to the `legacy_unassigned`
  global default. The QQ transport (GoQQBot since 0.9.20) was verified on 2026-12-07:
  a 10-hour post-deploy window had zero 4004/9005 errors (pre-deploy 12-06: 19× 4004,
  42× 9005) with QQ API connections established.
- WeCom native voice needs MP3 → AMR transcoding and is not converted; Telegram rich
  messages fall back to standard messages; Bot API 10.2–10.5 features (ephemeral
  messages, widgets, TON, `setMySettings`) are not enabled.

## How to track changes

- [Changelog](./CHANGELOG.md) — release-level changes.
- [GitHub Releases](https://github.com/wenyinos/picoclaw/releases) — binaries and notes.
- [Long-term memory](./docs/guides/memory.md) — the memory contract.
- [Documentation site](https://wenyinos.github.io/picoclaw/) — full guides and reference.

PicoClaw is maintained in the [`wenyinos/picoclaw`](https://github.com/wenyinos/picoclaw)
fork; the upstream project is [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw).