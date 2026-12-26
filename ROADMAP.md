# 🦐 PicoClaw Roadmap

> **Vision**: a self-hosted personal AI assistant and companion runtime that remembers,
> acts and stays private — one Go binary, a portable workspace, and a governed SQLite
> memory system.

This page separates what ships in **1.3.1** from what is explicitly not wired. A
config field or database table is not proof that a capability is active; every memory
capability added since 0.9.15 is opt-in and off by default. `dsh-im` is the IM channel
plugin for DeepSeek Harness (DSH), an external project; its 5.13.0 channel surface is
the parity target, not a runtime dependency.

## Shipped in 1.3.1

- **DeepSeek image search / reverse image search**: `send_image` adds `text_to_image` and `image_to_image` through `tools.web.deepseek_search`; the new `image` argument accepts a public URL, `media://` reference or workspace-local path (local images as Base64). Text image search supports Tavily, SerpAPI and DeepSeek; reverse image search uses DeepSeek only.
- **Unified quoted-message context**: QQ native (group/C2C), WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu attach a one-level quoted snapshot to the current turn. Quoted images are downloaded and processed through normal image limits; quoted files/audio/video are type/name summaries and are not downloaded.
- **Command-safe prompt**: quoted content stays in a separate `<im_reply_to>` block and never enters `msg.Content`; it cannot affect command, approval, question-answer or batch-input decisions. Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE remain unsupported (see [`docs/design/im-reply-reference-followup.zh.md`](./docs/design/im-reply-reference-followup.zh.md)).
- Schema v4 and config schema v3 unchanged; no migration, no new JSON config fields and no new dependencies.

## Shipped in 1.3.0

- **Per-channel DM pairing (Wave 1.0)**: optional `dm_policy` (default `pairing`, also `allowlist`/`open`; exempts `pico`, `pico_client`, `maixcam`, `mqtt`, `slack_webhook`, `teams_webhook`) with `PICOCLAW_HOME/state/pairing.json` (`0600`), 5-language prompt and Dashboard approval.
- **Command scope protection (Wave 1.1)**: 14 `DirectOnly` commands blocked fail-closed in group/public chats (`/status` and `/reasoning` stay allowed), Telegram scoped menus, and group-menu filtering on Feishu/QQ/DingTalk/WeCom.
- **Safer approvals & IM native buttons (Wave 1.2)**: redacted parameter summaries, per-chat FIFO queues, context/placeholder/WeCom/Discord leak fixes, and native Approve/Reject buttons on Telegram, Feishu and QQ alongside Discord (Pico Web deferred to Wave 3.4).
- **Group history, WeCom isolation & concurrency fixes (Wave 1.3)**: pre-trigger archiving across 6 channels + `whatsapp_native`, DingTalk/multi-bot support, `weixin` claim removed, `wecom`/`wecom_app` isolation, and audit fixes `C-2`, `C-4`, `G-4`, `G-5`, `G-10`.
- **Media decoding & prompt preview (Wave 1.4)**: `golang.org/x/image v0.49.0` static WebP/BMP decoding (BMP to JPEG; animated WebP falls back) and refined image-prompt previews sent back before generation.
- Schema v4 and config schema v3 unchanged; no migration.

## Shipped in 1.2.7

- **Agnes image provider & prompt refinement**: `generate_image` selects between `teleai` (Xing-Image2.0) and `agnes` (`agnes-image-2.5-flash`, synchronous `POST https://apihub.agnes-ai.cn/v1/images/generations`, size `1K`–`4K`), and asks the agent text model to resolve entities and expand the prompt before generating (fallback to the original prompt on failure).
- **Image cache cleanup**: generated images use `generate-image-*`; **Tools → Image Generation → Image cache** (`POST /api/tools/image-cache/clean`) removes regular files older than one minute without touching `send-image-*` or `tts-*.mp3`.
- **Speech recognition**: TeleAI short ASR (2202011, ffmpeg-decoded 60s PCM chunks, no public media bridge) plus selectable MiMo ASR (`mimo-v2.5-asr`), configured on **Voice → Speech recognition**.
- **Code-audit remediation & frontend**: `pinned_core` realm/layer guard, boundary supersede fail-closed, `/reload` fail-closed, `/health` PID only for authenticated requests, strict config/security validation, non-root Docker, CI fixes, virtualized chat list (`@tanstack/react-virtual`) and five-locale strings.
- Schema v4 and config schema v3 unchanged; no migration.

## Shipped in 1.2.6

- **Optional media tools**: `generate_image` (TeleAI Xing-Image2.0, 1–4 images, 7 aspect ratios, 4 quality tiers) and `transcribe_audio` (TeleAI short speech recognition 2202011 for public URLs or workspace files), disabled by default and private-only with `requires_image_provider` / `requires_asr_provider` blocked states.
- **Editable provider config**: image generation under **Tools → Image Generation**, speech recognition under **Voice → Speech recognition**; `.security.yml` credentials, redacted GET (`api_key_set`/`app_id_set`), default 600s total timeout.
- **Local audio decoding**: `ffmpeg` converts local audio to 16 kHz/16-bit/mono PCM and 60-second chunks are submitted as Base64; no public URL is required. Streaming ASR is not wired.
- Schema v4 and config schema v3 unchanged; no new Go/frontend dependencies and no database migration.

## Shipped in 1.2.5

- **Optional CLI integrations**: `bilibili` (`bili`, `uv tool install bilibili-cli`) and `xiaohongshu` (`xhs`, `uv tool install xiaohongshu-cli`) tools, disabled by default, with `requires_bili_cli` / `requires_xhs_cli` blocked state and tool cards.
- **Access boundary**: reads in private and group chats; login/logout and writes private-chat only; deletes require `confirm=true`; local paths restricted to the workspace; `bilibili audio` writes under `<workspace>/media/bilibili-audio-*` (default split also needs optional `bilibili-cli[audio]` PyAV).
- **Login**: QR PNG sent to chat with background polling and a fixed completion notice (no model wake-up; one global login process), or pasted cookies written to CLI-owned credential files and verified with `status`.
- Schema v4 and config schema v3 unchanged; no new Go/frontend dependencies and no database migration.

## Shipped in 1.2.0

- **Security & concurrency hardening**: multi-bot redaction, `IPAllowlist` ordering, `ExecTool` auth and process-group timeouts, proxy DNS SSRF protection, Seahorse summary DAG fixes, unified Memory API governance, zero deadlocks/closed-channel panics, and fail-closed `resourcelock`.
- **Performance & smaller bundle**: zero-allocation vector cosine scanning, lower-complexity `applyMMR`, single-pass `LoadConfig` parsing, and YAML-free `ContextBuilder` hot path. Frontend lazy-loads 5 locales and trims highlighting, shrinking the entry bundle from `956.26 kB` to `561.73 kB` (gzip `173.26 kB`, ~41% smaller).
- **Modular refactor & 5-locale parity**: 19 oversized Go files split into 61 cohesive same-package modules; large frontend pages modularized with zero `window.confirm` calls, shared `<LanguageSwitcher />`, and `check-i18n.mjs` validating 1,442 keys across 5 locales.
- **Strict CI, lint & native tests**: zero `go vet` warnings (7 `copylocks` fixed), high-value `golangci-lint` issues cleared, CI hardened with `-race`/format/audit/release gates, plus `pkg/tokenizer` and zero-dependency Node native frontend unit tests (34 cases).
- Memory schema v4 and config schema v3 unchanged; no migration required.

## Shipped in 1.1.7

- **Web-chat boundary proposals**: models may create pending `boundary_add` / `boundary_correct` plans only from Pico-type Web chats listed in `memory.boundary_proposal_channels` (default `["pico"]`). Pending plans never enter prompts.
- **Owner approval**: the memory Governance tab shows target, current/proposed text, realm, importance and expiry. Approval rechecks payload digest and target `row_revision`; rejection discards the plan. Models, IM channels and the CLI cannot approve.
- **Closed supersedes bypass**: `supersedes_id` aimed at a boundary entry also goes through the proposal path.
- Schema v4 and config schema v3 unchanged; no migration required.

## Shipped in 1.1.6

- **Config save lock decoupling**: config writers use a dedicated `config-write` lock namespace and a `.locks` directory beside the config file, so dashboard/CLI saves no longer block behind the gateway's long-lived shared data lock. Full backups take a shared config read lock; full restores hold the exclusive config write lock.
- **Consistent config pair & Cron serialization**: `config.json` and `.security.yml` are backed up before atomic rename-over publishing with rollback; `CronService` mutations of `<workspace>/cron/jobs.json` take a cross-process lock under `<workspace>/cron/.locks`.
- Schema v4 and config schema v3 unchanged; no migration required.

## Shipped in 1.1.5

- **Security and reliability hardening**: 66 audit fixes covering memory backup pairing proof, strict ledger restore and rollback, cleanup lease fencing, channel authentication/delivery outcomes, Dashboard setup token and server-side sessions, official-source updater with strict SHA-256 and no publisher-signature requirement, media/image/TTS limits, atomic config writes and candidate-based reload, frontend race fixes, five-language parity, and release/Docker/installer hardening.
- Main schema remains v4 and config schema v3; existing configs load with optional new fields.

## Shipped in 1.1.3

- **Verified memory backups & full installation migration**: WAL checkpoint, `VACUUM INTO` snapshots of `memory.db` and `forget-ledger.db`, read-back verification, manifest checksums, configurable retention and optional scheduled memory-only backups.
- **Safe restore lifecycle**: queued restores applied before store/config open, cancellation, SHA-256/details, rollback copies, stale-ledger refusal, cross-process locking and post-restore recovery health.
- Main schema remains v4 and config schema v3; no migration required.

## Shipped in 1.1.2

- **SILK outbound removed (superseding 1.1.1)**: the go-silk encoder was not playable in QQ and Weixin iLink drops bot-direction `voice_item`. The package, conversion code and UI switches were deleted; QQ sends original MP3 as `file_type=3` voice and Weixin sends MP3 as a file.
- Deprecated `voice_silk_enabled` / `voice_max_seconds` fields are ignored so old configs still load. Schema v4 and config schema v3 unchanged.

## Shipped in 1.1.0

- **Five-language bot text**: `agents.defaults.bot_language` localizes fixed commands, menus, help, usage and errors; model replies are not forced.
- **Outbound reliability**: raw tool-call markup guard and a bounded persisted outbox for final-send failures.
- **Channel features**: Telegram scoped allowlists; Feishu topics, command panel and assistant-center card; DingTalk reply format and card menu; WhatsApp LID self-chat handling; per-bot `agent_id`/`alias`; channel connection tests.
- Main schema remains v4 and config schema v3; no migration required.

## Shipped in 1.0.1

- **Matrix E2EE encrypted media**: images, files, audio and video are encrypted with AES-256-CTR before upload, sent as `file` objects, verified against their SHA-256 digest on receive and decrypted into the media store; plaintext media is rejected in encrypted rooms.
- Main schema remains v4 and config schema v3; no database or config migration.

## Shipped in 1.0.0 (retained)

- **Full dsh-im IM parity**: WeCom App, Email, Matrix (goolm text E2EE), iMessage (all platforms, text and attachments), group history, queue/steer persistence, proactive delivery, context enhancement, inbound image limits, Discord approval buttons, multi-instance dashboard and an expanded bot command set.
- **Native updates**: Feishu live COT/cards/threads/merged-forward, DingTalk AI Card/media, QQ native menu, Slack/Discord streaming, WhatsApp native modes and a WeChat quota queue.
- Main schema remains v4 and config schema v3; new capabilities are opt-in.

## Shipped in 0.9.35 and earlier (retained)

- **Memory retrieval & governance (0.7.0–0.9.35)**: governed SQLite memory at schema v4 with ownership domains, review queue, versioned personas, independent HMAC forget ledger, fail-closed recovery gate, send-point egress checks, hybrid retrieval with SQL-level permission filtering before `LIMIT`, explicit v3 → v4 migration and the 0.7.26 upgrade wizard.
- **Opt-in memory extensions (0.9.15–0.9.35)**: model-based extraction (`llm_extraction_enabled`), proactive outreach (`proactive_recall_enabled`), local vector semantic retrieval (`semantic_retrieval_enabled`, optional `entry_embeddings` and `entry_embedding_chunks` tables, manual index backfill, alias resolution, MMR λ=0.75, evidence gates and calibrated score floors), domain routing (`domain_routes`), per-domain personas (`personas.domain_id`), and companion state (mood half-life decay, owner-confirmed stages, milestones).
- **Dashboard, tools & channels (0.8.0–0.9.32)**: `agents.defaults.max_parallel_turns` (1–8), global `agents.defaults.temperature`, GoQQBot v0.3.0 QQ transport, Voice Studio (Aliyun LingQue) alongside MiMo and Qwen-Audio-TTS, Zhihu web/on-site search and knowledge-base/PDF-PPT tools, per-tool Private/Group switches, Tavily/SerpAPI shared search, `search_files`, `download_file`, `question`, in-memory `todo`, bounded Logs page, `/cron` dashboard, and private-chat-only `exec` with strict `bwrap` isolation.
- **Runtime & platform**: Go 1.27 toolchain, API-key-only authentication, 40 model provider IDs, 20+ channel types, MCP, skills, cron, heartbeat, hooks, subagents, desktop launcher, Docker, Android/Termux, and the bilingual Docusaurus site at [wenyinos.github.io/picoclaw](https://wenyinos.github.io/picoclaw/).

## Upcoming enhancement waves

The active post-Wave-1 plan lives in [`docs/design/enhancement-roadmap-followup.zh.md`](./docs/design/enhancement-roadmap-followup.zh.md) (Wave 1 shipped in 1.3.0):

- **Wave 2 — Efficiency, privacy & tooling**: Anthropic native streaming / cross-provider prompt cache / streaming failure circuit-breaker with persisted billing cooldown; `/incognito` sessions, Evolution forget cleanup, Seahorse multi-agent isolation & summary model, zero-migration multi-domain `relationship_state`; Cron/Todo persistence, outbox retry & `IdentityLinks` wiring; zero-dependency non-UTF-8 `web_fetch`, OOXML text extraction, and unified Whisper/OpenAI TTS config.
- **Wave 3 — Self-hosted ops, observability & Pico Web**: CLI `config validate`/`show`/`doctor` and subcommands; Dashboard `/api/update` rollback, backup upload/download, dynamic `/ready`, `/api/memory/ops` & export UI, MCP dynamic refresh & artifact TTL cleanup; standalone SQLite token-usage ledger with budget circuit-breaker and Gateway-proxied SSE logs/events; Pico Web session search/export/fork, inbound non-image uploads and native approval cards.
- **Wave 4 — Opt-in product pool**: quiet hours + commitments/anniversary outreach, communication-preference proposals via `memstore` + `memory_change_plans` (never Evolution), sentiment/intent-aware model routing, and standalone optional modules (independent RAG, RSS, video frame/audio transcription, S3/WebDAV backup, contextual group auto-reply, multi-agent UI, Matrix E2EE UX).

## IM channel parity follow-ups

1.3.1 retains the IM capabilities above; the remaining follow-ups are:

- **Matrix encryption UX**: interactive device verification, key backup/SSSS, and cross-signing management. Encrypted text, notice and media events shipped in 1.0.1 and remain active in 1.3.1.
- **Real-account acceptance**: automated tests use `httptest`/mock transports; real-tenant acceptance for each platform remains a deployment step.
- **Native approval buttons beyond Discord/Telegram/Feishu/QQ**: Pico Web native buttons are planned for Wave 3.4; other channels use the text fallback.
- **Quoted-message context gaps**: Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE remain unsupported (see [`docs/design/im-reply-reference-followup.zh.md`](./docs/design/im-reply-reference-followup.zh.md)).
- **Office Connector** is explicitly out of the IM parity scope: it is an AI Office cloud connector, not an instant-messaging channel.

## Reserved but not wired

The following exist as configuration fields, tables or APIs, but are not active production capabilities in **1.3.1**:

- Reference-audio voice cloning inside PicoClaw (Voice Studio clones are created in its console and referenced by voice ID), Qwen3-TTS and Qwen inline voice design.
- Automatic voice conversion of every assistant reply and automatic long-audio splitting.
- Full persistent `MemoryUseManifest`.
- Temporary no-memory sessions (`/incognito` planned in Wave 2.2).
- Event-time extraction beyond the deterministic relative-time parser.
- `summary_enabled` (external summarisation) and `allow_tool_forwarding` remain non-enforcing fields; `sensitivity_capture` defaults to `explicit_only`.
- **Contextual group auto-reply**: group replies are still driven by `mention_only`, `prefixes`, or the permissive "reply to every full group message" default. A context buffer plus rule/model reply gate, per-group rate limits, quiet hours and text-only defaults are not implemented.

## Explicit boundaries

- Memory is not a security boundary. A process with the same UID and filesystem access can bypass the application layer.
- `applied` in the forget ledger means the main-database stage, not that every external copy was deleted; `legacy_closed` means the obligation no longer blocks memory, not that deletion was verified.
- Group and public chats never see private memories; a channel's `allow_from` list is access control, not memory permission.
- `budget_tokens=0` is not a reliable way to disable memory; use explicit enablement and permission controls.
- An empty `allowed_chat_recipients` list is compatibility mode, not strict default-deny.
- Model extraction, semantic retrieval, proactive outreach and domain routing are opt-in and off by default; enabling semantic retrieval sends memory text to the configured embeddings provider. Unrouted chats keep the isolated `legacy_unassigned` domain, and an unregistered routed domain stays isolated rather than falling back to a whole-database view.
- Model extraction only writes `profile`/`episodic` layers and sends every candidate to review when `review_required` is set; semantic retrieval scans all stored vectors once enabled (negligible at ten-thousand scale, evaluate host memory at hundred-thousand scale); proactive outreach shares one per-day cap and topic cooldown, skips group/public chats, and never turns a due date into a breach verdict.
- A memory domain without its own active persona falls back to the `legacy_unassigned` global default. The 0.9.20 QQ transport (GoQQBot) was verified on 2026-12-07: a 10-hour post-deploy window had zero 4004/9005 errors (pre-deploy 12-06: 19× 4004, 42× 9005) with QQ API connections established.
- **Updater trust**: updates only target the official `wenyinos/picoclaw` repository (`stable`/`nightly`; dashboard API always replaces `picoclaw-launcher`, rejecting custom `url`/`binary`) with strict SHA-256 verification and no publisher-signature verification (intentional S-4 decision). CLI custom HTTPS sources still require `--allow-custom-source` and a checksum.
- **Dashboard exposure**: the launcher binds loopback by default; `-public`/`-host` or `PICOCLAW_LAUNCHER_HOST` is an explicit exposure. First password setup requires the local one-time token (`$PICOCLAW_HOME/launcher-setup-token` or `PICOCLAW_LAUNCHER_SETUP_TOKEN`).
- **Docker chain**: Compose builds local `picoclaw-local:agent/gateway/launcher` images from this repository; there is no upstream image pull.
- **Image input**: unknown/unsupported formats, corrupt images and images exceeding 16384 px per edge, 40 MP per image or 80 MP per turn are rejected before full decode. Animated WebP is not decoded and falls back to other candidates.
- **Channel hardening boundaries**: Email requires a trusted `authserv_id` plus aligned DMARC/DKIM/SPF; MQTT always validates TLS chains and hostnames; WeCom App accepts only encrypted callbacks; MaixCam requires HMAC device authentication with targeted replies; LINE is outbound text-only and explicitly rejects image/voice calls.
- **Tool boundaries**: `question` pending answers expire after 15 minutes; `todo` is in-memory and cleared on restart; Sogou is not used; Bing Image Search is not included; WeCom native voice needs MP3 → AMR transcoding and is not converted; Telegram rich messages fall back to standard messages; Bot API 10.2–10.5 features (ephemeral messages, widgets, TON, `setMySettings`) are not enabled.
- **Toolchain / docs**: the Docusaurus site requires Node.js >=22; the dashboard frontend uses pnpm per `web/frontend/package.json`.

## How to track changes

- [Changelog](./CHANGELOG.md) — release-level changes.
- [GitHub Releases](https://github.com/wenyinos/picoclaw/releases) — binaries and notes.
- [Long-term memory](./docs/guides/memory.md) — the memory contract.
- [Enhancement roadmap (Wave 2–4)](./docs/design/enhancement-roadmap-followup.zh.md) — planned follow-up waves.
- [IM reply-reference follow-ups](./docs/design/im-reply-reference-followup.zh.md) — remaining 7 channels.
- [Code audit follow-ups](./docs/design/code-audit-remediation-followup.zh.md) — 13 remaining minor items.
- [Documentation site](https://wenyinos.github.io/picoclaw/) — full guides and reference.

PicoClaw is maintained in the [`wenyinos/picoclaw`](https://github.com/wenyinos/picoclaw)
fork; the upstream project is [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw).
