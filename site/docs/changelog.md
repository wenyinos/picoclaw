---
id: changelog
title: Changelog
---

# Changelog

## 1.3.5 — current stable

1.3.5 completes Phases 1–6 spanning provider streaming/caching, multimodal tools, memory governance, operations/observability, Pico Web UX, proactive care and routing. Memory schema stays **v4**, config schema stays **v3**, existing `config.json` files load directly, no migration is required, and **0 new dependencies** were added.

- **Phase 1 — Provider & Multimodal**: Anthropic native streaming and prompt caching, Gemini cache token usage reporting, persistent streaming cooldowns, non-UTF-8 `web_fetch` decoding, OOXML `read_office` document reader, and Whisper/OpenAI TTS providers.
- **Phase 2 — Memory & Governance**: Seahorse config/`sessionKey` fixes, Evolution cleaner, `/incognito` ephemeral no-memory sessions, zero-migration multi-domain relationship state and capsules, ledger HMAC key rotation (`ledger_keys`) and cross-backup `origin_retractions` sync, persistent `MemoryUseManifest` across turns and summaries, LLM + deterministic event-time extraction, B-stage topic suggestions/timeline, communication preference proposals, and enforced `summary_enabled` / `allow_tool_forwarding` guards.
- **Phase 3 — Reliability, Cron, Todo & Channels**: persistent `todo` store, cron `gronx`/timezone validation with `run_now` and run history, outbox exponential backoff and `/outbox` command, 4-channel `MediaResultSender`, `IdentityLinks`, `/whoami`, and headless ops CLI commands backed by shared validators/probes.
- **Phase 4 — Usage, Observability & Ops**: standalone token usage ledger with budget breaker (`UsageBudgetConfig`), Gateway SSE observability, dynamic `/ready`, updater rollback, backup upload/download, memory export filtering, and MCP dynamic refresh.
- **Phase 5 — Pico Web**: session search/rename/export/fork, non-image file uploads, and native Pico Web approval cards.
- **Phase 6 — Proactive Care & Routing**: quiet hours, commitment proposals, birthday/anniversary scans, multi-target private proactive recall, multimodal routing fixes, and opt-in intent weights.

## 1.3.1 — previous stable

1.3.1 adds DeepSeek image search and reverse image search to `send_image` and a unified quoted-message context across QQ native, WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu. Memory schema stays **v4**, config schema stays **v3**, existing `config.json` files load directly, and no published JSON config fields or dependencies changed.

- **DeepSeek image search / reverse image search**: `send_image` uses `tools.web.deepseek_search` for `text_to_image` and `image_to_image`; the new `image` argument accepts a public URL, `media://` reference or workspace-local path, with local images submitted as Base64. Tavily and SerpAPI remain text image-search providers; Tavily has no reverse search and SerpAPI reverse search is not wired.
- **Unified quoted-message context**: one-level quoted snapshots are converted into a command-safe `<im_reply_to>` prompt block. Quoted images are downloaded and processed through the normal image limits; quoted files/audio/video remain type/name summaries. Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE remain unsupported; see `docs/design/im-reply-reference-followup.zh.md`.

## 1.3.0 — previous stable

1.3.0 completes Wave 1 (1.0–1.4) and adds refined image-prompt previews sent back to the originating chat before generation. Memory schema stays **v4**, config schema stays **v3**, existing `config.json` files load directly, and no published JSON config fields were removed or renamed. One optional channel field (`dm_policy`, default `pairing`) and one official Go dependency (`golang.org/x/image v0.49.0`) are added; no new frontend dependencies.

- **Per-channel DM pairing**: optional `dm_policy` (`pairing`, `allowlist`, `open`; default `pairing`; exempts `pico`, `pico_client`, `maixcam`, `mqtt`, `slack_webhook`, `teams_webhook`). Unknown DM senders are intercepted before attachment download or session writes and receive a 5-language pairing prompt; approve, reject or revoke in the Dashboard channel page (`PICOCLAW_HOME/state/pairing.json`, `0600`).
- **Command scope protection**: 14 sensitive/cross-session commands (`reload`, `model`, `switch`, `workspace`, `delivery`, `session`, `subagents`, `list`, `show`, `check`, `use`, `batch`, `send`, `cancel`) are marked `DirectOnly` and blocked fail-closed in group/public chats (`/status` and `/reasoning` remain available). Telegram registers scoped menus; Feishu, QQ, DingTalk and WeCom hide `DirectOnly` commands in group menus.
- **Safer approvals & native buttons**: `ApprovalPrompter.SendApproval` carries redacted parameter summaries and per-chat FIFO queues prevent blind approvals. Fixes lost `InboundContext`, swallowed placeholders, premature WeCom turn completion and Discord requester leaks; adds native Approve/Reject buttons on Telegram, Feishu and QQ alongside Discord (Pico Web buttons deferred to Wave 3.4).
- **Group history, WeCom isolation & concurrency fixes**: 6 channels + `whatsapp_native` archive group history before `ShouldRespondInGroup` early returns; removes the 7-channel hard-coded limit (supports DingTalk and multi-bot instances) and drops the unsupported `weixin` claim; fixes `wecom`/`wecom_app` instance naming, group trigger filtering and `reqid_store` isolation; closes audit items `C-2`, `C-4`, `G-4`, `G-5` and `G-10`.
- **WebP/BMP decoding & image-prompt previews**: `golang.org/x/image v0.49.0` enables static WebP/BMP decoding (BMP transcoded to JPEG before model input; animated WebP unsupported and falls back), and `generate_image` sends the refined prompt back to the originating chat before calling the provider (10s timeout, non-blocking warning on failure).

## 1.2.7 — previous stable

1.2.7 adds the Agnes Image 2.5 Flash provider, LLM prompt refinement before image generation, a separate generated-image cache with manual cleanup, TeleAI short ASR plus MiMo ASR, code-audit remediation and virtualized chat rendering. Memory schema stays **v4**, config schema stays **v3**, existing `config.json` files load directly, and the only new dependency is the frontend `@tanstack/react-virtual@^3.15.4`.

- `generate_image` now supports two selectable providers: `teleai` (Xing-Image2.0, async poll) and `agnes` (`agnes-image-2.5-flash`, synchronous `POST https://apihub.agnes-ai.cn/v1/images/generations` with size tiers `1K`–`4K`, default `2K`, and `extra_body.response_format` URL or Base64). The dashboard **Tools → Image Generation** page adds a provider selector and size field.
- Before calling the image provider, `generate_image` asks the current agent text model for a fast, tool-free prompt refinement that resolves unfamiliar entities and expands brief requests into visual detail (20s timeout, 600 tokens, normalized and capped at 2000 characters), falling back to the original prompt on failure.
- Generated images use their own `generate-image-*` cache prefix. **Tools → Image Generation → Image cache → Clean image cache** (`POST /api/tools/image-cache/clean`) removes regular `generate-image-*` images older than one minute without touching `send-image-*`, `tts-*.mp3`, directories or symlinks.
- `transcribe_audio` now uses TeleAI short speech recognition (2202011) with `ffmpeg`-decoded 16 kHz/16-bit/mono PCM in 60-second chunks and no public media bridge, and adds selectable MiMo ASR (`mimo-v2.5-asr`, OpenAI-compatible `input_audio` data URL with wav/mp3 passthrough and `language` `auto`/`zh`/`en`). Speech settings live on **Voice → Speech recognition**; the Tools media tab now only configures image generation.
- Code-audit remediation: `pinned_core` realm/layer guard and fail-closed boundary supersede, `/reload` returns 503 without a configured token, `/health` exposes PID only to authenticated callers, strict unknown-field validation for config updates and `.security.yml`, `sanitizeSessionKey` rejects `.`/`..`, log directory/file mode hardening, normalized archive modes, non-root Docker compose runtime, CI audit/permission fixes, Cron save-failure schedule restore, unique PID temp files, request-safe HTTP retries, and logging of previously swallowed errors.
- Frontend: the chat message list is virtualized with `@tanstack/react-virtual` (filtering before virtualization, measured dynamic heights, index-anchored older-message prepend) and remaining hardcoded strings are localized across all five UI locales.

## 1.2.6 — previous stable

1.2.6 adds two opt-in media tools backed by TeleAI: `generate_image` (Xing-Image2.0) and `transcribe_audio` (Xing-Audio4.0). Memory schema stays **v4**, config schema stays **v3**, existing `config.json` files load directly, and no Go/frontend dependencies were added.

- Both tools are disabled by default and default to private-only. The dashboard **Tools → Media & Speech** page exposes editable provider settings (base URL, submission/query/file paths, model, task ID, timeouts, API key/App ID); the active provider is pre-filled with TeleAI.
- Credentials are written only to `.security.yml` (0600); GET responses report only `api_key_set` / `app_id_set` and support explicit clears. Cards show `requires_image_provider` / `requires_asr_provider` until a key is configured.
- Default total timeout is 600s (60–1800) counted from submission; poll intervals default to 3s (images) and 2s (ASR). Verified smoke: 1 image normal ≈25s, 4 images 16:9 highres ≈89s.
- `transcribe_audio` accepts a public URL or a workspace file; local audio is exposed through a random, 30-minute `/api/asr-media/{token}` route when `public_base_url` is set. Streaming ASR is not wired yet.
- 5-locale UI strings, tool configuration docs, voice guides and site pages are synced. `reflect.Ptr` aliases in `pkg/config/security.go` were updated to `reflect.Pointer`.

## 1.2.5 — previous stable


1.2.5 adds two opt-in tools that wrap locally installed command-line programs: `bilibili` (`uv tool install bilibili-cli`, command `bili`) and `xiaohongshu` (`uv tool install xiaohongshu-cli`, command `xhs`). Memory schema stays **v4**, config schema stays **v3**, existing `config.json` files load directly, and no Go/frontend dependencies were added.

- Both tools are disabled by default and appear as blocked (`requires_bili_cli` / `requires_xhs_cli`) until their CLI is on the gateway `PATH`; their cards state the install commands and manage private/group scope.
- The tools run the CLI directly with fixed argv (no shell, not through `exec`). Read actions work in private and group chats; login/logout and all write/delete actions are private-chat only; destructive actions require `confirm=true`. Local file arguments must stay inside the workspace, and `bilibili audio` writes under `<workspace>/media/bilibili-audio-*`.
- `login` supports `method=qrcode` (sends a QR PNG to the active chat, polls in the background for up to ~4 minutes and posts a fixed notice without waking the model; one login process globally) or `method=cookies` (writes the pasted cookie to the CLI-owned credential file and verifies with `status`).
- The gateway host must install `bili` and `xhs`; `uv tool install 'bilibili-cli[audio]'` adds PyAV only for `bilibili audio` default splitting. No browser, Camoufox, Xvfb or ffmpeg is required; confirmed read-only smoke passed for `bili hot`/`bili search` and unauthenticated `xhs` paths.

## 1.2.0 — previous stable

1.2.0 hardens security and concurrency, optimizes hot paths and frontend bundle size, refactors oversized Go and React files with 5-locale parity, and tightens CI, lint and native unit tests. Memory schema remains **v4** and config schema remains **v3**; no database migration is required, existing `config.json` files load directly, and no published JSON config fields were removed or renamed.

- **Security & concurrency hardening**: multi-bot redaction, `IPAllowlist` ordering, `ExecTool` auth and process-group timeouts, proxy DNS SSRF protection, Seahorse summary DAG fixes, unified Memory API governance, zero deadlocks/closed-channel panics, and fail-closed `resourcelock`.
- **Performance & smaller bundle**: zero-allocation vector cosine scanning, lower-complexity `applyMMR`, single-pass `LoadConfig` parsing, and YAML-free `ContextBuilder` hot path. Frontend lazy-loads 5 locales and trims highlighting, reducing the entry bundle from `956.26 kB` to `561.73 kB` (gzip `173.26 kB`, ~41% smaller).
- **Modular refactor & 5-locale parity**: 19 oversized Go files (1,000+ lines each) split into 61 cohesive same-package modules; large frontend pages modularized with zero `window.confirm` calls, a shared `<LanguageSwitcher />`, and `check-i18n.mjs` validating 1,442 keys across 5 locales.
- **Strict CI, lint & native tests**: zero `go vet` warnings (7 `copylocks` fixed), high-value `golangci-lint` issues cleared with `ineffassign` enabled, CI hardened with `-race`/format/audit/release gates, plus new `pkg/tokenizer` and zero-dependency Node native frontend unit tests (34 cases).

## 1.1.7 — previous stable

1.1.7 adds owner-approved Web-chat boundary proposals without changing schema v4 or config schema v3. Models may create `boundary_add` / `boundary_correct` plans only from Pico-type Web chats in `memory.boundary_proposal_channels` (default `["pico"]`); plans stay pending in `memory_change_plans` and never enter prompts until an authenticated owner approves them in the memory dashboard. Approval rechecks the payload digest and target row revision, rejection discards the plan, and `supersedes_id` targeting a boundary rule also goes through the proposal path. IM channels, models and the CLI cannot approve. It also fixes a Cron `Start`/`Stop` race where an immediate stop could leave the run loop blocked, adds a regression test, and includes a full frontend Prettier pass plus cleanup of the memory page's React hooks dependency warnings.

## 1.1.6 — previous stable

1.1.6 fixes cross-process configuration and Cron concurrency without changing schema v4 or config schema v3. Config writers now use a separate `config-write` lock namespace so dashboard/CLI saves work while the gateway holds its long-lived shared data lock; config writes take an exclusive lock beside the config file, while `LoadConfig` takes a shared read lock. `config.json` and `.security.yml` are backed up before atomic rename-over publishing with rollback, avoiding missing-file or mixed-generation reads. Cron `jobs.json` read-modify-write operations serialize across gateway, dashboard and CLI through a cross-process lock under `<workspace>/cron/.locks` and reload fresh disk state before merging changes.

## 1.1.5 — previous stable

1.1.5 is the security and reliability hardening release from the 2026-12 code review (66 P1/P2/P3 items). It adds strict memory backup pairing proof and ledger restore validation, cleanup lease fencing, channel authentication and delivery outcomes, Dashboard setup token/server sessions, official-source checksum-verified updater without publisher signatures, config atomic writes and candidate reload, frontend race fixes, five-language parity, and release/Docker/installer hardening. Main schema remains v4 and config schema v3; existing configs load.

## 1.1.3 — previous stable

1.1.3 adds verified memory backups and full-installation migration without
changing schema v4 or config schema v3. Memory archives checkpoint the WAL,
snapshot `memory.db` and `forget-ledger.db` with `VACUUM INTO`, verify the
archive by reading it back and rotate `memory.backup_retention` copies (default
2). Full archives add config, `.security.yml`, launcher auth, model catalogs,
home state/skills and the workspace; logs, caches, media and nested backups are
excluded.

Restores are queued and applied before the store or configuration opens.
Pending restores show size/SHA-256 and can be cancelled; current files move to
`pre-*-restore-*` and failed installs/migrations roll back. A cross-process lock
serializes launcher, gateway and CLI operations, and the dashboard shows the
last restore health (schema, ledger, intents and cleanup). CLI commands cover
backup, list, restore and cancel; automatic memory-only backups are opt-in.

The full archive contains plaintext secrets and is not encrypted. Full migration
requires `memory.db_path` inside the workspace; automatic backups cover only the
memory database.

## 1.1.2 — previous stable

1.1.2 removes SILK outbound and restores MP3 delivery without changing schema v4 or
config schema v3. QQ uploads the original `send_tts` MP3 as a `file_type=3` voice
message; Weixin sends it as a complete file attachment. SILK was not playable in
production: go-silk output failed in QQ (the dsh-im/QQ SDK reference uses
silk-wasm), and iLink silently drops bot-direction `voice_item` messages. The
legacy `voice_silk_enabled` / `voice_max_seconds` fields are accepted but ignored,
so old configs still load.

## 1.1.1 — previous stable

1.1.1 fixes QQ/Weixin SILK voice bubbles without changing schema v4 or config
schema v3. `send_tts` marks outbound media as `voice`, while the 1.1.0 conversion
gate only accepted `audio`, so MP3 was sent as a file. Both types now convert;
QQ classifies `voice` as a voice upload and Weixin emits a `voice_item` with
`encode_type=6`. Skip reasons are logged, and the fix is covered by a mocked
WeChat upload/send test plus the real 22.968s 24 kHz mono sample.

## 1.1.0 — previous stable

1.1.0 completes the P0 outbound reliability work, SILK voice bubbles, five-language
bot text and the P1 channel features without changing schema v4 or config schema v3.
Existing `config.json` files load unchanged.

### Added

- `agents.defaults.bot_language` (default `zh`; `en`, `pt-BR`, `bn-IN`, `cs`) localizes fixed command, menu, help, usage and error text. Model replies are not forced.
- QQ/Weixin SILK voice bubbles: `voice_silk_enabled` and `voice_max_seconds` (5/15/30/60). Only 24 kHz mono TTS is encoded; over-limit or encoder failures send the full file. riscv64/loong64 and `-race` builds report unsupported.
- Raw tool-call guard for final replies, streaming updates and the message tool.
- Outbound failure outbox at `<workspace>/state/outbound-failed.json` (0600, atomic writes): up to 4 entries per chat, 3 retries, and `delivery_unknown` is never retried.
- Telegram `dm_allow_from`, `group_allow_from` and `command_allow_from`.
- Feishu `auto_topic_on_mention`, `native_command_panel`, `assistant_center_card` and automatic voice replies for transcribed voice input.
- DingTalk `reply_format=card|text` and `card_menu`.
- WhatsApp native LID self-chat detection; edits are disabled and the full answer is sent as a new message.
- Per-bot `agent_id` and console `alias`, plus a channel connection test API and dashboard diagnostics.
- Five-language dashboard strings for the new settings.

### Known boundaries

- Feishu, DingTalk and WhatsApp P1 behavior is covered by unit/protocol tests, not live tenant verification.
- The connection test probes credentials and connectivity; it does not send a chat message.
- SILK does not accept 44.1 kHz input.

## 1.0.1 — previous stable


1.0.1 adds Matrix E2EE encrypted media without changing schema v4 or config
schema v3. Images, files, audio and video are encrypted with AES-256-CTR before
upload and sent as a `file` object; inbound ciphertext is verified against its
SHA-256 digest and decrypted. Plaintext media in an encrypted room is rejected.
Device verification, key backup/SSSS and cross-signing UI remain unavailable.

## 1.0.0 — previous stable

1.0.0 adds the full dsh-im IM capability surface without changing the main
schema (v4) or config schema (v3). `dsh-im` is the IM channel plugin for DeepSeek
Harness (DSH), an external project; its 5.13.0 channel surface is the parity target,
not a runtime dependency. Existing `config.json` files load unchanged; new
capabilities are opt-in.

### Channels and shared capabilities

- New channels: WeCom App (`wecom_app`), Email (`email`), Matrix (`matrix`,
  goolm text E2EE) and iMessage (`imessage`, all platforms, text plus image/file
  attachments).
- Optional group history for Telegram, Discord, Slack, Feishu, QQ and WhatsApp
  with `group_history` / `group_file`; optional bounded context injection is a
  separate switch and defaults off.
- Per-channel `message_mode=steer|queue`, persisted queues and a one-time
  restart notice for interrupted turns.
- Proactive delivery targets, authenticated `/api/proactive/send`, dashboard
  management and `/delivery` session sync.
- `tools.approval` with Discord Approve/Reject buttons (requester-only) and a
  text fallback; context enhancement and inbound image limits.
- Expanded bot commands: `/new`, `/status`, `/version`, `/model`, `/reasoning`,
  `/compact`, `/session`, `/workspace`, `/history`, `/steer`, `/batch`, `/send`,
  `/cancel`, `/menu`, `/delivery`.

### Platform updates

- Feishu live COT/cards/threads/merged-forward, DingTalk AI Card/media, QQ
  native menu, Slack/Discord streaming, WhatsApp native modes, WeChat quota
  queue, and a dashboard that can add/delete channel instances.

### Upgrade

- No database migration; schema stays v4. Keep using `picoclaw memory migrate`
  only for an older v4 database that still lacks `personas.domain_id`.
- Matrix E2EE needs the default `goolm` build tag; encrypted rooms support
  text/notice only and reject encrypted media.

## 0.9.35 — released

### Retrieval quality

- Added an evidence gate: entries without lexical, anchor, temporal or meaningful
  semantic evidence no longer pass on importance/recency alone. No-answer queries can
  return an empty list.
- `semantic_min_similarity` now defaults to `0.50`; `retrieval_min_score` stays at
  `0.12`, with a higher internal `0.15` floor for short keyword queries.
- Quantity/duration queries (`几天`, `多少天`, `多久`, `多长时间`, `7天`) use a
  temporal profile so an entry that states an explicit duration outranks one that only
  mentions the topic.
- Semantic hits return the best matching chunk snippet with the entry ID; prompt
  injection labels it `layer/realm/chunk` instead of dumping the full long entry.
- Whole-entry vectors are only a fallback for entries without chunks and receive a
  lower weight. Profile and realm ordering no longer lets a short English profile
  outrank a topic memory; fictional interleaving starts with the actual top-scoring
  realm.

### Memory dashboard

- **Database maintenance** merges the former migration and repair tabs, including the
  0.7.26 one-time upgrade wizard.
- Each memory tab now explains its purpose; the database page states its confirmation
  and backup behavior.
- Saving memory settings refreshes Gateway state and shows a **Restart Gateway** button
  in the top-right when a restart is required.

## 0.9.33 — previous stable

### Chunked retrieval

- Long entries are split by headings/paragraphs into the optional
  `entry_embedding_chunks` table; retrieval uses the best matching chunk per entry.
- Entries without chunks keep using whole-entry vectors during gradual backfill.
- The manual **Create index** action reports `chunks_processed`/`chunks_remaining`.

### Query routing and scores

- Short keyword queries are lexical-first (FTS/BM25 plus anchors); long or
  interrogative queries are semantic-first. A single late mention no longer gets a full
  keyword score.
- `semantic_min_similarity` (default 0.40) and `retrieval_min_score` (default 0.12)
  filter weak candidates; no-answer queries can return empty.
- MMR (λ=0.75), a two-profile cap for tool searches and realm interleaving reduce
  duplicate and short-profile flooding.

## 0.9.32 — previous stable

### Session concurrency

- Dashboard **Config → Agent** adds **Max Parallel Turns** (1–8, default 1). `1` is
  sequential; `2–8` allows different sessions to run in parallel, while messages from
  the same session remain serialized. Saved as `agents.defaults.max_parallel_turns`;
  a gateway restart applies it.
- API validation rejects values outside 0–8 (`0` remains compatible and means sequential).

### Manual semantic index

- Memory settings adds a **Create index** button that calls
  `POST /api/memory/embeddings/backfill` and processes all pending vectors in batches
  of 16, returning `model`, `processed` and `remaining`.
- The endpoint checks `entry_embeddings` first: when the optional table is missing it
  returns a clear error and does not call the embedding API. The button stays disabled
  until the optional migration runs; concurrent clicks return 409.

### Fixes

- `memory.embedding_model` aliases from `model_list` are resolved to the real provider
  model ID for the `/embeddings` request and for the local vector key, fixing alias
  requests that previously failed at the provider.

## 0.9.31 — earlier stable

### Voice Studio provider

- Third TTS provider for Aliyun LingQue: an origin-only Base URL maps to the single
  `/v1/tts/synthesize` endpoint with Bearer auth; paths are rejected.
- Default model `cosyvoice-v3-flash`; requests fix `format=mp3`, `sample_rate=24000`,
  `volume=50`, `rate=1.0` and `pitch=1.0`.
- Returned audio URLs are downloaded, size-limited, validated as MP3 and stored in
  MediaStore before delivery.
- `preset` and `style` modes; style instructions come from a custom preset or
  auto-generation through `voice_request`.

### Voice IDs and cloning

- Platform voice IDs (UUID): system voices or cloned voices from the console; no built-in list.
- Cloning stays in the Voice Studio console: PicoClaw does not upload reference audio
  and does not call the clone API. The Voice page explains this next to the voice field.
- No new required config; API keys still go to `.security.yml` only.

## 0.9.30 — older stable

### Companion state (opt-in)

- Assistant mood driven by relationship events with half-life decay (default off).
- Relationship stages: the system writes candidates and the owner confirms; gates only
  tighten proactive caps, silence thresholds and topic cooldowns.
- Relationship milestones in the fixed block, capped at three; model/rule candidates
  stay pending until owner review.
- No schema change; companion state uses internal `relationship_state` keys and
  supports only the single legacy domain.

### Zhihu content and tools

- On-site search, hot list and Zhida.
- Knowledge-base list/pagination/RAG search/single-file upload.
- PDF parsing and PPTX generation with resumable task status.
- All five reuse `tools.web.zhihu_search.access_secret`; no separate credential.
  Knowledge base and small tools are private-chat only; public content tools work in
  private/group/public chats.

### Tool chat scope

- Every tool card has separate Private and Group switches; `enabled` is derived.
- All tools default on except hardware (`i2c`/`spi`/`serial`).
- `exec`, `run_program`, `find_skills`, `install_skill`, MCP/discovery,
  `zhihu_knowledge` and `zhihu_tools` are private-chat only.

## 0.9.21 — previous stable

### Dashboard and tools

- Global agent temperature setting on the config page (`agents.defaults.temperature`,
  0–2, empty uses the provider default).
- `memory` tool `search` accepts `limit` (1–50, default 20, clamped).

### Engineering

- Full-repository `gofmt` sweep (no behaviour change) and the recorded 0.9.20 QQ
  deployment verification (zero 4004/9005 over 10 hours).

## 0.9.20 — previous stable

### QQ channel

- Transport replaced with GoQQBot v0.3.0: built-in access-token refresh and
  WebSocket reconnect, fixing repeated `4004 Authentication fail` disconnects after
  the platform's ~30-minute session timeouts.
- Message, voice, ASR, button, webhook and cron behaviour unchanged; botgo remains
  only as a pure `dto`/`options` type dependency.

## 0.9.16 — previous stable

### Memory

- The `memory` tool's `search` action now supplies a query vector and shares the
  prompt-retrieval LRU cache; failures fall back to the lexical/temporal channels.
- Personas are per memory domain (`personas.domain_id`, a required repair column with
  an explicit migrate; domain-first selection with a `legacy_unassigned` fallback).
- Documentation now states the semantic-retrieval scale boundary (off by default;
  full vector scan once enabled).

## 0.9.15 — previous stable

### Memory: multi-domain routing (opt-in)

- `memory.domain_routes` maps a channel (optionally one chat) to a memory domain;
  routing covers extraction, the `memory` tool, retrieval, relationship state and
  proactive outreach. Domains are created by the owner via `POST /api/memory/domains`.
  Persona stays chat-bound; unrouted chats keep the isolated legacy domain.

### Memory: model-based extraction (opt-in)

- `memory.llm_extraction_enabled` + `memory.extract_model`: the model proposes
  structured memories and falls back to rule extraction on failure. Candidates keep
  the same governance (dedup, evidence, origin events, review); layers are
  whitelisted and numbers clamped.

### Memory: proactive outreach (opt-in)

- `memory.proactive_recall_enabled` with due commitments, scheduled candidates, mood
  checks (from extraction) and a silence greeting (`proactive_silence_hours`, default
  72). One candidate per heartbeat, shared daily cap (default 3) and topic cooldown
  (default 3 days), group/public chats skipped, fail-closed delivery states.

### Memory: semantic retrieval (opt-in)

- `memory.semantic_retrieval_enabled` + `memory.embedding_model` add a sixth retrieval
  channel using cosine similarity over local vectors (`entry_embeddings`), with SQL
  permission filters, content-hash freshness, model isolation, a query-vector LRU
  cache and automatic lexical fallback. Older v4 databases need an explicit
  `picoclaw memory migrate` to create the optional table; the migration page lists
  pending add-ons via `optional_migrations` and optional migrations never block
  startup.

## 0.9.6 — previous stable

### Search

- New Zhihu global search provider `tools.web.zhihu_search`:
  `GET https://developer.zhihu.com/api/v1/content/global_search` with an Access Secret
  and `X-Request-Timestamp`. `range` maps to a `publish_time` filter; it joins
  `web_search` only, not `send_image`, and is disabled by default.
- The Web Search dashboard gains a Zhihu Search card and five-language UI text; `auto`
  order is DeepSeek → Tavily → SerpAPI → Zhihu.

### Execution security and workspace

- Workspace file management is restored: `rm -r/-f`, chained `rm -rf` and `chmod NNN`
  are no longer globally denied. Root wipe, disk, privilege, process, package,
  container, egress and command-substitution patterns remain blocked.
- Boundary checks expand `~`/`$HOME`/`$PWD`, reject bare `/` and `..`, validate
  `cd`/`pushd`/`popd` and `-C` directory options, and resolve symlinks first.
- `workspace/memory` and a custom `memory.db_path` directory are protected: `sqlite3`
  updates remain allowed, while rm/mv/truncate/overwrite/`find -delete`/`rsync`/embedded
  `sh -c`/Python `rmtree` deletion or replacement is rejected. Parent directories and
  the workspace root are protected too.

### Web chat

- The stop-generation button stays visible through thinking, tool calls and tool
  feedback. Typing ends only on a normal/final outbound message; the frontend no longer
  clears `isTyping` on intermediate messages.

### Compatibility

- Main schema remains v4, config schema remains v3; no migration.
- Old `config.json` files still load; the Zhihu provider is optional and off by default.
- The 0.9.5 private-only scripts, strict isolation, `allow_network=true`, direct SQLite
  maintenance and `run_program` are unchanged.

## 0.9.5 — released

### Execution security

- Scripts are private-chat-only: Pico Web, Telegram DM, QQ C2C and other private
  chats are enabled; group and public chats are permanently denied.
- Cron command jobs inherit `payload.chat_type`; group/public and legacy jobs
  without `chat_type` fail closed.
- `tools.exec.allow_network` and `tools.run_program.allow_network` default to `true`;
  web search, image search and voice remain unaffected. Set `false` only for scripts
  that need `--unshare-net`.
- `tools.exec.isolation=preferred|required|off` adds a strict bwrap profile with a
  read-only `PICOCLAW_HOME`, writable workspace, read-only `sessions/`, PID isolation
  and capability drops.
- Path allowlists use directory-root matching by default; `re:` enables regex. Symlink
  new-file and `file://` checks are fixed.
- Approval hooks fail closed after reload failures; approved cwd is bound to execution.

### Scripts and SQLite

- The default `memory/memory.db` is writable by private exec; outside paths require
  `tools.exec.maintenance_paths`.
- New optional `run_program` executes allowlisted programs with an argv array, never a shell.
- Keep the existing `.backup` / `VACUUM INTO` and `memory audit` / `recovery-status` flow.

### Upgrade

- No main-database schema change (v4) and no config migration (schema v3).
- Existing configs still load; new fields are optional.
- Group scripts stop by design; network remains enabled by default.

## 0.9.0 — released

### Runtime and dependencies

- Minimum toolchain is Go 1.27.4; direct dependencies are refreshed. The
  `stdjson` and `goolm` build tags remain and SQLite uses a pure-Go driver.
- Core, Launcher, frontend and documentation site are rebuilt and tested with Go 1.27.4.

### Authentication and channels

- OAuth/token login, the credentials page, device-code flow and local token storage are
  removed; model, voice and search providers use API keys only.
- Copilot, Antigravity, Codex OAuth, Claude OAuth and the Matrix/mautrix runtime are
  removed. Legacy `matrix` config fields still load, but the channel is not registered.

### QQ routing and scheduled tasks

- QQ sends, media, typing, recall and structured messages use the bare
  `group_openid`; session-scope `group:` / `direct:` prefixes are stripped before send.
- Inbound logs include `group_openid`; a missing field and legacy `group_id` fallback
  are logged.
- Cron jobs persist the bare chat ID and `payload.chat_type`, and agent turns preserve
  group/direct/channel semantics.
- The `message` tool can only target the current conversation on remote channels.
- QQ `settings.allowed_groups` validates inbound messages, interactions and cron
  creation; an empty list allows every group.
- New `/cron` dashboard and `/api/cron/jobs` API list, create, edit, enable/disable and
  delete jobs in `<workspace>/cron/jobs.json`; the running gateway reloads changes.

### Upgrade

- No main-database schema change (v4) and no config migration (schema v3).
- `allowed_groups` is optional and empty preserves the old allow-all behavior; old
  configuration files still load.
- OAuth credentials are not migrated to API keys. Matrix users must move to a
  supported channel.
- Existing cron jobs keep running; missing `chat_type` falls back to the old behavior.
  A previously lowercased OpenID cannot recover its original case; recreate that job.

## 0.8.21 — previous stable

### Voice delivery

- **Telegram native voice notes**: `send_tts` MP3 output is uploaded through
  `SendVoice` and shown as a native voice note. No audio transcoding is performed.
- **Voice tagging**: outbound media from `tool:send_tts` is marked as `voice`; ordinary
  music and forwarded audio stay on `SendAudio`.
- **WeCom fallback**: WeCom voice messages accept AMR only (2 MB, 60 seconds). MP3
  continues as a file attachment; no implicit transcoding.

### Telegram rich messages

- New `use_rich_messages` channel option and dashboard switch, disabled by default.
- Final replies use Bot API `sendRichMessage`; streaming uses
  `sendRichMessageDraft`. Rejections fall back to standard messages.
- The adapter was audited against Bot API 10.5. The pinned telego supports 10.1, so
  Rich Messages is included; 10.2–10.5 ephemeral messages, widgets, TON and
  `setMySettings` are not enabled.

### Upgrade

- No main-database schema change (v4) and no config migration (schema v3).
- The new field is optional and old configuration files still load.
- Restart the gateway or launcher after changing channel settings.

## 0.8.20 — previous stable

### Agent tools

- **`send_image`**: detects explicit picture/sticker requests, searches Tavily or
  SerpAPI, downloads up to five candidates concurrently, and sends the first usable
  image as the reply. Cache files use `send-image-*` under `<workspace>/media`.
- **`search_files`**: glob path matching and grep content search without a shell,
  respecting workspace restrictions and skipping binary files, symlinks and common
  dependency/build directories.
- **`download_file`**: saves public http(s) URLs into the workspace with SSRF,
  redirect, size and overwrite protections.
- **`question`**: numbered plain text on every channel; the next matching reply is
  mapped back to the selected option. Pending questions expire after 15 minutes.
- **`todo`**: session-scoped task list with four states and at most one `in_progress`;
  in-memory only, not long-term memory.

### Search providers

- Sogou was removed from runtime for both `web_search` and `send_image` because its
  anti-bot controls blocked frequent use. `tools.web.sogou` remains only for legacy
  config compatibility and is ignored after loading.
- SerpAPI is now available for both Google web search and Google Images. Tavily and
  SerpAPI keys are shared between `web_search` and `send_image`; there are no
  image-specific API keys.
- Bing Image Search is not included.
- `web_search` auto order is DeepSeek Search → Tavily → SerpAPI; `send_image` randomly
  tries Tavily or SerpAPI and falls back on failure.

### Tool library

- `search_files`, `download_file`, `question`, `todo` and `send_image` have dashboard
  tool-library cards and independent switches.
- Without a configured search provider, `web_search` is not registered and its card
  reports `requires_search_provider`.

### Upgrade

- No main-database schema change (v4) and no required config migration (schema v3).
- Existing configuration files still load; deprecated Sogou settings are ignored.
- Restart the gateway or launcher after changing search providers.

## 0.8.11 — previous stable

### Web console stability

- **Bounded Logs page**: keeps the newest 2,000 lines, including after a Gateway run
  change, so long dashboard sessions no longer grow an unbounded array and DOM.
- **Lower background load**: log lines are memoized, unchanged lines skip ANSI parsing,
  and hidden tabs poll every two seconds instead of every second.
- **Cheaper streaming reasoning**: thought blocks render as plain text instead of
  re-parsing Markdown, rehype and syntax highlighting on every frame; normal Markdown
  uses a deferred value.

### Audio cache

- TTS audio now lives under `<workspace>/media` instead of the system temporary
  directory, so it travels with the workspace.
- The Voice page adds a **Clean audio cache** action backed by
  `POST /api/voice/cache/clean`; it removes only `tts-*.mp3` files older than one
  minute and never touches other media, directories or symlinks.

### WeChat audio correction

- iLink `voice_item` is SILK-only. An MP3 `VoiceItem` is accepted by the API but not
  rendered by the WeChat client; this was reproduced with both a 10.8-second and an
  83.5-second clip.
- PicoClaw now sends TTS MP3 to WeChat as a file attachment instead of a native voice
  bubble. Native SILK voice messages require an encoder and 60-second splitting and
  remain a future task.
- The 0.8.10 “WeChat native voice” claim is corrected; QQ MP3 voice messages are
  unaffected.

### Upgrade

- No main-database schema change (v4) and no required config migration (schema v3).
- The 0.8.10 voice and memory feature set remains; rollback to 0.8.10 does not require
  removing configuration fields.

## 0.8.10 — previous stable

### Voice interaction

- **Intent-based voice replies**: explicit requests such as “讲个笑话”, “唱个歌”,
  “用语音回复”, “tell me a joke” and “sing a song” call `send_tts`; the voice message
  is the whole reply and is not duplicated as text. Negative instructions win.
- **Custom or auto sources**: MiMo design uses `voice_design_mode`; Qwen style uses
  `instruction_mode`. `custom` keeps the backend preset authoritative and rejects an
  empty preset; `auto` generates one concise sentence from `voice_request`.
- **Fast generation**: 5-second text-model timeout, 96 output tokens, low temperature,
  thinking disabled when supported; the tool falls back to the raw request on failure.
- **Official voice lists**: searchable MiMo/Qwen preset voices with custom-value fallback.

### Chat and channels

- **Stop generation**: the composer sends `message.stop`; Pico converts it into a silent
  `/stop` and aborts the current turn without a `/stop` message or stop confirmation.
- **QQ inbound voice**: group and C2C voice use platform `asr_refer_text` only. Missing
  text replies “没听清，再说一遍”; no SILK/WAV download and no local ASR.
- **WeChat outbound voice**: native iLink `VoiceItem` with MP3 `encode_type=7`, not a
  file attachment.

### Dashboard and localization

- The Tools page lists `send_tts`; the Voice page adds configuration testing and a
  restart Gateway action.
- Voice and Memory pages are localized in English, Simplified Chinese, Brazilian
  Portuguese, Bengali and Czech, including default-mode options and navigation.
- AGENTS.md now requires all user-visible dashboard text to use i18n and every new key
  to exist in all five locale files with matching interpolation placeholders.

### Upgrade

- No main-database schema change (v4) and no required config migration (schema v3).
- New fields are optional; missing `voice_design_mode` / `instruction_mode` defaults to
  `custom`.
- Remove the new fields before rolling back to 0.8.0; the older binary rejects unknown
  JSON fields.

## 0.8.0 — previous stable

### Voice synthesis

- **Global Voice page**: independent MiMo and Qwen-Audio-TTS profiles, editable Base
  URL/model/voice, write-only API keys, and shared audio cache settings.
- **MiMo modes**: preset voice, natural-language style instruction and text-described
  voice design, including optional design text preview.
- **Independent Qwen-Audio-TTS**: native non-streaming `SpeechSynthesizer` endpoint,
  public `/compatible-mode/v1` base mapping, immediate MP3 download and validation.
- **Per-channel authorization**: all channels default to voice disabled; QQ is manually
  enabled. Unsupported channels remain disabled.
- **QQ MP3**: pure Go CBR/VBR duration parsing sends audio up to 60 seconds as a voice
  message and falls back to a file beyond that boundary.
- **Cache cleanup**: shared MediaStore TTL plus expired unregistered TTS MP3 cleanup.

### Tools and search

- Added the DeepSeek search provider.
- Web search is now limited to Tavily, Sogou and DeepSeek. Deprecated configuration
  fields remain for safe loading of older `config.json` files.

### Upgrade

- No main-database schema change (v4) and no required config migration (schema v3).
- Existing `voice.tts_model_name` and `model_list` TTS configurations remain supported.
- Voice is disabled by default globally and on every channel.

## 0.7.30 — previous stable

### QQ group and C2C capabilities

- **Group full messages**: `GROUP_MESSAGE_CREATE` is opt-in through
  `receive_all_group_messages`, follows `group_trigger`, and shares dedup with @
  messages. Group routing uses the official `group_openid` / `member_openid` fields.
- **Message actions**: recall for groups and C2C; structured sends with keyboards,
  message references, Markdown templates, Ark and Embed.
- **Interactions**: `INTERACTION_CREATE` for buttons and quick menus is acknowledged with
  `PUT /interactions/{id}`; message feedback is audit-only.
- **Lifecycle events**: optional notices for bot join/leave, member changes, join
  requests, friends and C2C receive switches. Notices never enter memory extraction.
- **Webhook mode**: `transport=webhook` with `op=13` validation, `X-Bot-Appid` and
  Ed25519 signature checks. WebSocket remains the default.

### Documentation

- New bilingual Docusaurus site at [wenyinos.github.io/picoclaw](https://wenyinos.github.io/picoclaw/); Portuguese is
  removed.
- Homepage and all current-version pages updated; Launcher docs links point to the new
  site.

### Upgrade

- No main-database Schema change (v4) and no required config migration (schema v3). New
  QQ settings are optional and default to the previous behavior.

## 0.7.26

### One-time repair wizard

- **Database repair → One-time upgrade wizard** for the common 0.7.20 → 0.7.25
  blockers: `default_domain_missing`, `entries_without_domain` and historical
  `cancelled_cleanup_jobs`.
- Read-only preview of Schema state, the default domain, orphan entries, legacy
  cleanup jobs and every remaining blocker before anything changes.
- Explicit owner confirmation (`confirm=true`) before the operation.
- Mandatory `VACUUM INTO` backup of `memory.db` and `forget-ledger.db`. A backup
  failure stops the repair.
- Applies v3 → v4 when needed and restores only the known `legacy_unassigned` default
  domain. No owner is guessed.
- Closes `cancelled`, `blocked` and `failed` cleanup jobs as `legacy_closed` with a
  `legacy_cleanup_close` operation and `legacy_cleanup_unverified` reason code. The
  report keeps `residual_risk`; it never claims the copies were verified deleted.
- Refuses to finish while pending/running cleanup, pending/blocked ledger intents, an
  unsupported Schema or an unavailable ledger remain.
- Recomputes the recovery gate and returns `restart_required=true`.

### Runtime and UI fixes

- `/memory` shows the wizard steps, blockers, backup path, legacy closure count and
  residual risk, and prompts for a gateway/launcher restart.
- `runRecoveryPreflight` no longer closes the process-wide cached Store returned by
  `OpenForWorkspace`, fixing `sql: database is closed` after preflight.
- Settings save no longer round-trips the read-only `available_channels` field, fixing
  `json: unknown field "available_channels"`. Saved settings still need `/reload` or a
  restart because `gateway.hot_reload` is off by default.
- New `GET /api/memory/upgrade/preview` and `POST /api/memory/upgrade/apply`.
- Task status adds `legacy_closed`; the recovery view reports historical closures
  without treating them as blockers.

## 0.7.25

- **Recovery gate**: pending/blocked intents, unresolved cleanup, missing domains or an
  unavailable ledger make long-term memory fail closed; ordinary chat can run without
  memory.
- **Ledger receipts**: `forget_receipts` per `backend + locator_key` with
  `removed/verified_absent/unavailable/outcome_unknown`; a missing receipt or
  `removed=0` is not completion.
- **Replay gates**: manifest v2 stores domain and `expected_revision`; blocked,
  unsupported and unapproved intents never execute.
- **Requeue**: `memory requeue-job` creates a successor for blocked/failed/cancelled
  jobs and marks the old row `superseded`.
- **Realm and import isolation**: group/public chats accept only `realm=real`; HTTP
  import returns `410` and CLI import defaults to private/pending/legacy.
- **Origin events**: host-generated `origin_event_id` for inbound extraction and the
  `memory` tool; multiple sources are preserved.
- **Cleanup and runtime**: Seahorse race fix, channel stop deadlock fix, LIKE escaping,
  real `FixedUsage` values and complete egress checks.

## 0.7.20

- Correct tombstone enforcement; `Update` cannot change text, lifecycle state or
  promote pinned core.
- Owner-only model governance, strict write DTOs, actor/request/reason audits.
- Seahorse conversation isolation and per-message cleanup.
- Full egress coverage for `/btw`, summaries and subagent loops.
- Evidence roots and pre-`LIMIT` TTL/layer filtering.

## 0.7.10

- Chat-kind enforcement across prompts and tools.
- Secret rejection at `Store.Add`.
- Ledger backup and `ledger-verify`.
- Single-provider egress fix.
- `Correct`, summary and cleanup consistency.

## 0.7.4

- Restores the deprecated `private_channels` field so 0.7.2 configs still load, and
  fixes the 0.7.3 startup block.

## 0.7.3

- Private-channel visibility becomes opt-out through `private_channel_exclusions`.
- Group and public chats are skipped by automatic extraction.

## 0.7.2

- Explicit v3 → v4 migration; v3 or incomplete v4 databases open fail-closed.
- v1/v2 databases must be upgraded with a 0.6.x build first.

## 0.7.1

- Initial egress gate for fallback and streaming calls.
- JSONL forget cleanup and the governance dashboard.

## 0.7.0

- Memory schema v4: ownership domains, actor bindings, processing grants, independent
  forget ledger, source events, summary evidence, commitments/recalls and durable jobs.

Older releases are listed on
[GitHub Releases](https://github.com/wenyinos/picoclaw/releases).
