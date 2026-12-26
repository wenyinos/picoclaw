---
id: roadmap
title: Roadmap and boundaries
---

# Roadmap and boundaries

This page separates what is shipped in 1.3.5 from what is explicitly not wired. A
config field or database table is not proof that a capability is active; every memory
capability added since 0.9.15 is opt-in and off by default. `dsh-im` is the IM channel
plugin for DeepSeek Harness (DSH), an external project; its 5.13.0 channel surface is
the parity target, not a runtime dependency.

## Shipped in 1.3.5

- **Phase 1 — Provider & Multimodal**: Anthropic native streaming and prompt caching, Gemini cache token usage, persistent streaming cooldowns, non-UTF-8 `web_fetch` decoding, OOXML `read_office`, and Whisper/OpenAI TTS providers.
- **Phase 2 — Memory & Governance**: Seahorse config/`sessionKey` fixes, Evolution cleaner, `/incognito` ephemeral no-memory sessions, zero-migration multi-domain relationship state and capsules, ledger HMAC key rotation (`ledger_keys`), cross-backup `origin_retractions` sync, persistent `MemoryUseManifest`, LLM + deterministic event-time extraction, B-stage topic suggestions/timeline, communication preference proposals, and enforced `summary_enabled` / `allow_tool_forwarding` guards.
- **Phase 3 — Cron, Todo, Channels & CLI**: persistent `todo` store, cron `gronx`/timezone validation, `run_now` and run history, outbox backoff and `/outbox`, 4-channel `MediaResultSender`, `IdentityLinks`, `/whoami`, and headless ops CLI commands with shared validators/probes.
- **Phase 4 — Usage, Observability & Ops**: standalone token usage ledger with budget breaker (`UsageBudgetConfig`), Gateway SSE observability, dynamic `/ready`, updater rollback, backup upload/download, memory export filtering, and MCP dynamic refresh.
- **Phase 5 — Pico Web**: session search/rename/export/fork, non-image file uploads, and native Pico Web approval cards.
- **Phase 6 — Proactive Care & Routing**: quiet hours, commitment proposals, birthday/anniversary scans, multi-target private proactive recall, multimodal routing fixes, and opt-in intent weights.
- Memory schema **v4** and config schema **v3** unchanged; no migration and **0 new dependencies**.

## Shipped in 1.3.1

- **DeepSeek image search / reverse image search**: `send_image` adds `text_to_image` and `image_to_image` through `tools.web.deepseek_search`; the new `image` argument accepts a public URL, `media://` reference or workspace-local path (local images as Base64). Text image search supports Tavily, SerpAPI and DeepSeek; reverse image search uses DeepSeek only.
- **Unified quoted-message context**: QQ native (group/C2C), WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu attach a one-level quoted snapshot to the current turn. Quoted images are downloaded and processed through normal image limits; quoted files/audio/video are type/name summaries and are not downloaded.
- **Command-safe prompt**: quoted content stays in a separate `<im_reply_to>` block and never enters `msg.Content`; it cannot affect command, approval, question-answer or batch-input decisions. Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE remain unsupported (see `docs/design/im-reply-reference-followup.zh.md`).
- Schema v4 and config schema v3 unchanged; no migration, no new JSON config fields and no new dependencies.

## Shipped in 1.3.0

- **Per-channel DM pairing**: optional `dm_policy` (default `pairing`, also `allowlist`/`open`; exempts `pico`, `pico_client`, `maixcam`, `mqtt`, `slack_webhook`, `teams_webhook`) with `PICOCLAW_HOME/state/pairing.json` (`0600`), 5-language prompt and Dashboard approval.
- **Command scope protection**: 14 `DirectOnly` commands blocked fail-closed in group/public chats (`/status` and `/reasoning` stay allowed), Telegram scoped menus, and group-menu filtering on Feishu/QQ/DingTalk/WeCom.
- **Safer approvals & IM native buttons**: redacted parameter summaries, per-chat FIFO queues, context/placeholder/WeCom/Discord leak fixes, and native Approve/Reject buttons on Telegram, Feishu and QQ alongside Discord (Pico Web deferred to Wave 3.4).
- **Group history, WeCom isolation & concurrency fixes**: pre-trigger archiving across 6 channels + `whatsapp_native`, DingTalk/multi-bot support, `weixin` claim removed, `wecom`/`wecom_app` isolation, and audit fixes `C-2`, `C-4`, `G-4`, `G-5`, `G-10`.
- **Media decoding & prompt preview**: `golang.org/x/image v0.49.0` static WebP/BMP decoding (BMP to JPEG; animated WebP falls back) and refined image-prompt previews sent back before generation.
- Schema v4 and config schema v3 unchanged; no migration.

## Shipped in 1.2.7

- **Agnes image provider & prompt refinement**: `generate_image` selects between `teleai` (Xing-Image2.0) and `agnes` (`agnes-image-2.5-flash`, synchronous `POST https://apihub.agnes-ai.cn/v1/images/generations`, size `1K`–`4K`), and asks the agent text model to resolve entities and expand the prompt before generating (fallback to the original prompt on failure).
- **Image cache cleanup**: generated images use `generate-image-*`; **Tools → Image Generation → Image cache** (`POST /api/tools/image-cache/clean`) removes regular files older than one minute without touching `send-image-*` or `tts-*.mp3`.
- **Speech recognition**: TeleAI short ASR (2202011, ffmpeg-decoded 60s PCM chunks, no public media bridge) plus selectable MiMo ASR (`mimo-v2.5-asr`), configured on **Voice → Speech recognition**.
- **Code-audit remediation & frontend**: pinned_core realm/layer guard, boundary supersede fail-closed, `/reload` fail-closed, `/health` PID only for authenticated requests, strict config/security validation, non-root Docker, CI fixes, virtualized chat list (`@tanstack/react-virtual`) and five-locale strings.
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
- **Modular refactor & 5-locale parity**: 19 oversized Go files (1,000+ lines each) split into 61 cohesive same-package modules; large frontend pages modularized with zero `window.confirm` calls, a shared `<LanguageSwitcher />`, and `check-i18n.mjs` validating 1,442 keys across 5 locales.
- **Strict CI, lint & native tests**: zero `go vet` warnings (7 `copylocks` fixed), high-value `golangci-lint` issues cleared with `ineffassign` enabled, CI hardened with `-race`/format/audit/release gates, plus new `pkg/tokenizer` and zero-dependency Node native frontend unit tests (34 cases).
- Memory schema **v4** and config schema **v3** remain unchanged; no migration is required, existing `config.json` files load directly, and no published JSON config fields were removed or renamed.

## Shipped in 1.1.7

- **Web-chat boundary proposals**: models may create pending `boundary_add` / `boundary_correct` plans only from Pico-type Web chats listed in `memory.boundary_proposal_channels` (default `["pico"]`). Pending plans never enter prompts.
- **Owner approval**: the memory Governance tab shows target, current/proposed text, realm, importance and expiry. Approval rechecks payload digest and target `row_revision`; rejection discards the plan. Models, IM channels and the CLI cannot approve.
- **Closed supersedes bypass**: `supersedes_id` aimed at a boundary entry also goes through the proposal path.
- Schema v4 and config schema v3 remain unchanged; no migration is required. Full frontend Prettier and React hooks warning cleanup are included.

## Shipped in 1.1.6

- **Config save lock decoupling**: config writers use a dedicated `config-write` lock namespace and a `.locks` directory beside the config file, so dashboard/CLI saves no longer block behind the gateway's long-lived shared data lock. Full backups take a shared config read lock; full restores hold the exclusive config write lock.
- **Consistent config pair**: `config.json` and `.security.yml` are backed up before atomic rename-over publishing with rollback, and `LoadConfig` takes a shared read lock so readers do not observe missing files or mixed generations.
- **Cron cross-process serialization**: `CronService` mutations of `<workspace>/cron/jobs.json` take a cross-process lock under `<workspace>/cron/.locks`, reload disk state before merging, and preserve newer runtime state; full backups exclude the lock directory.
- Schema v4 and config schema v3 remain unchanged; no migration is required.

## Shipped in 1.1.5

- **Security and reliability hardening**: memory backup pairing proof, strict ledger restore and rollback, cleanup lease fencing, channel authentication/delivery outcomes, Dashboard setup token and server-side sessions, official-source updater with strict SHA-256 and no publisher-signature requirement, media/image/TTS limits, atomic config writes and candidate-based reload, frontend race fixes, five-language parity, and release/Docker/installer hardening.
- Main schema remains v4 and config schema v3; existing configs load with optional new fields.

## Shipped in 1.1.3

- **Verified memory backups**: WAL checkpoint, `VACUUM INTO` snapshots of
  `memory.db` and `forget-ledger.db`, read-back verification, manifest checksums
  and configurable retention.
- **Full installation migration**: config, secrets, launcher auth, model
  catalogs, home state/skills and workspace, with SQLite snapshots; logs, caches,
  media and nested backups are excluded.
- **Safe restore lifecycle**: queued restores applied before store/config open,
  cancellation, SHA-256/details, rollback copies, stale-ledger refusal,
  cross-process locking and post-restore recovery health.
- **Backup policy**: optional scheduled memory-only backups, retention, CLI
  backup/list/restore/cancel and owner-only dashboard restore.
- Main schema remains v4 and config schema v3; no migration is required.

## Shipped in 1.1.2

- **SILK outbound removed**: the go-silk encoder was not playable in QQ; the
  dsh-im/QQ SDK reference uses silk-wasm. The package, conversion code and UI
  switches are deleted.
- **MP3 delivery restored**: QQ sends the original MP3 as a `file_type=3` voice
  message; Weixin sends MP3 as a file because iLink drops bot-direction
  `voice_item`.
- Deprecated `voice_silk_enabled` / `voice_max_seconds` fields are ignored; old
  configs still load. Schema v4 and config schema v3 are unchanged.

## Shipped in 1.1.1

- **SILK voice-type fix (superseded)**: 1.1.1 adjusted conversion gates; 1.1.2 removed the feature.
- QQ maps `voice` to the voice upload type; Weixin emits `voice_item` with
  `encode_type=6`.
- Skip reasons (over limit, non-24 kHz mono, encoder failure) are logged.
- Main schema remains v4 and config schema v3; no migration is required.

## Shipped in 1.1.0

- **Five-language bot text**: `agents.defaults.bot_language` localizes fixed
  commands, menus, help, usage and errors; model replies are not forced.
- **SILK voice bubbles (removed in 1.1.2)**: the go-silk encoder was not playable in QQ; MP3 delivery was restored.
- **Outbound reliability**: raw tool-call markup guard and a bounded persisted
  outbox for final-send failures.
- **Channel features**: Telegram scoped allowlists; Feishu topics, command panel
  and assistant-center card; DingTalk reply format and card menu; WhatsApp LID
  self-chat handling; per-bot `agent_id`/`alias`; channel connection tests.
- Main schema remains v4 and config schema v3; no migration is required.

## Shipped in 1.0.1

- **Matrix E2EE encrypted media**: images, files, audio and video are encrypted
  with AES-256-CTR before upload, sent as `file` objects, verified against their
  SHA-256 digest on receive and decrypted into the media store; plaintext media is
  rejected in encrypted rooms.
- Main schema remains v4 and config schema v3; no migration is required.

## Shipped in 1.0.0 (retained)

- Full dsh-im IM parity: WeCom App, Email, Matrix (goolm text E2EE), iMessage
  (all platforms, text and attachments), group history, queue/steer persistence,
  proactive delivery, context enhancement, image input limits, Discord approval
  buttons, multi-instance dashboard and an expanded bot command set.
- Native updates: Feishu live COT/cards/threads/merged-forward, DingTalk AI
  Card/media, QQ native menu, Slack/Discord streaming, WhatsApp native modes and
  a WeChat quota queue.
- Main schema remains v4 and config schema v3; new capabilities are opt-in.

## Shipped in 0.9.35 (retained)

- **Evidence-gated retrieval**: entries without lexical, anchor, temporal or meaningful
  semantic evidence no longer pass on importance/recency alone; no-answer queries can
  return an empty list.
- **Calibrated floors**: `semantic_min_similarity` defaults to `0.50`;
  `retrieval_min_score` stays at `0.12` with a higher internal `0.15` floor for short
  keyword queries.
- **Temporal quantity queries**: `几天`/`多少天`/`多久`/`多长时间`/`7天` style queries
  give explicit duration facts direct evidence so they outrank generic topic matches.
- **Chunk snippets**: a semantic hit returns the best matching chunk with its entry ID;
  prompt injection labels it `layer/realm/chunk`. Whole-entry vectors are only a
  lower-weighted fallback for entries without chunks.
- **Profile/realm ordering**: short English profile facts no longer outrank topic
  memories; fictional interleaving starts with the actual top-scoring realm.
- **Memory dashboard**: database migration and repair are merged into **Database
  maintenance**, tabs explain their purpose, and settings that need a restart expose a
  top-right **Restart Gateway** button.
- **Chunked semantic index**: long entries are split by headings/paragraphs into the
  optional `entry_embedding_chunks` table; retrieval uses the best matching chunk per
  entry, with whole-entry vectors as the gradual-backfill fallback.
- **Query routing and score floors**: short keyword queries are lexical-first with
  FTS/BM25 and anchors; long/interrogative queries are semantic-first.
  `semantic_min_similarity` (0.50) and `retrieval_min_score` (0.12) reject weak
  candidates, and no-answer queries can return empty.
- **MMR and quotas**: MMR (λ=0.75), a two-profile cap for `memory` tool searches, and
  real/fictional interleaving reduce duplicate and short-profile flooding.
- **Max Parallel Turns**: dashboard setting `agents.defaults.max_parallel_turns` (1–8,
  default 1); `1` is sequential, `2–8` allows different sessions to run in parallel,
  and same-session messages stay serialized.
- **Manual semantic index**: the memory settings page exposes a **Create index** button
  that backfills pending whole-entry and chunk vectors and reports processed/remaining
  plus chunk counts; it refuses to run when either optional table is missing.
- **Embedding alias resolution**: `memory.embedding_model` aliases resolve to the real
  provider model ID for `/embeddings` requests and vector keys.
- **Voice Studio provider**: Aliyun LingQue as the third TTS provider with an
  origin-only Base URL mapped to the single `/v1/tts/synthesize` endpoint, platform
  voice IDs entered from the console, `preset`/`style` modes and MP3 download validation.
- **Companion state (opt-in, default off)**: assistant mood with half-life decay,
  owner-confirmed relationship stages and relationship milestones in the fixed block;
  `dependent_risk` is a protective mode, not a closer stage.
- **Zhihu content and tools**: on-site search, hot list, Zhida, knowledge-base
  list/search/upload and PDF/PPT small tools sharing one
  `tools.web.zhihu_search.access_secret`; knowledge base and small tools are
  private-chat only.
- **Per-tool chat scope**: Private/Group switches on every tool card; all tools default
  on except hardware; `skills`, MCP, `exec`, `run_program`, `zhihu_knowledge` and
  `zhihu_tools` are private-chat only.
- Global agent temperature setting on the dashboard config page
  (`agents.defaults.temperature`, 0–2, empty uses the provider default) and
  `memory` search `limit` support (1–50, clamped).
- QQ transport replaced with GoQQBot v0.3.0 (built-in token refresh and WebSocket
  reconnect), fixing repeated `4004 Authentication fail` disconnects after session
  timeouts.
- Semantic search through the `memory` tool (`search` supplies the query vector and
  shares one LRU cache with prompt retrieval; failures fall back to lexical channels).
- Per-domain personas (`personas.domain_id`, required repair column with explicit
  migrate; domain-first selection with a `legacy_unassigned` fallback).
- Model-based memory extraction (opt-in, `llm_extraction_enabled` + `extract_model`):
  structured candidates with rule fallback on failure, layer whitelist, clamped scores,
  review queue and `extraction_model`/`prompt_version` provenance.
- Proactive outreach (opt-in, `proactive_recall_enabled`): due commitments, scheduled
  memories, extraction-noted mood check-ins and a silence greeting; one candidate per
  heartbeat, shared daily cap and topic cooldown, group/public chats skipped,
  fail-closed delivery states.
- Semantic retrieval (opt-in, `semantic_retrieval_enabled` + `embedding_model`): sixth
  channel over locally stored vectors with SQL permission filters, content-hash
  freshness, model isolation, query-vector LRU cache and lexical fallback.
- Memory domains (opt-in, `domain_routes`): per-channel (or per-chat) routing of
  extraction, the `memory` tool, retrieval, relationship state and proactive outreach.
- Optional `entry_embeddings` migration with `optional_migrations` discovery in the
  dashboard and an inline migration button on the memory settings page.
- Zhihu global search provider `tools.web.zhihu_search`: Access Secret authentication,
  `publish_time` range filters, text-only results, dashboard card and five-language UI.
- Workspace-wide file management: `rm -rf` and `chmod` are allowed inside the workspace;
  the guard rejects `/`, `..`, `~`, `$HOME`, `$PWD`, `cd` escapes and `-C` directory
  options, and resolves symlinks before the boundary check.
- `workspace/memory` and a custom `memory.db_path` directory are protected from direct
  deletion or replacement. `sqlite3` updates remain available.
- The web chat stop-generation button stays visible through thinking, tool calls and
  tool feedback; typing ends only on a normal/final outbound message.
- Private-chat-only `exec`: Pico Web, Telegram DM, QQ C2C and other private chats
  are enabled; group/public are permanently denied, including cron command jobs.
- `tools.exec.isolation=preferred|required|off` with a strict bwrap profile:
  read-only `PICOCLAW_HOME`, writable workspace, read-only `sessions/`, PID isolation
  and capability drops.
- Network stays enabled by default (`allow_network=true`); web search, image search
  and voice keep working. `--unshare-net` is opt-in via `allow_network=false`.
- Direct SQLite maintenance for the default `memory/memory.db`; outside paths require
  `tools.exec.maintenance_paths`.
- Optional `run_program` with structured argv and program/subcommand allowlists.
- Path allowlists use directory-root matching; symlink new-file and `file://` checks fixed.
- Approval hooks fail closed after reload failures; approved cwd is bound to execution.
- The 0.9.0 Go 1.27 runtime, API-key authentication, QQ routing and `/cron` dashboard remain available.

- Go 1.27.4 minimum toolchain and refreshed direct dependencies; `stdjson`/`goolm`
  build tags and pure-Go SQLite remain.
- API-key-only authentication. OAuth/token login, the credentials page and local token
  storage are removed; Copilot and Matrix/mautrix runtimes are no longer registered.
- Legacy `matrix` configuration fields still load so an existing `config.json` does not
  fail strict validation; the channel itself is unavailable. (Matrix goolm E2EE was later restored in 1.0.0/1.0.1.)
- QQ sends, media, typing, recall and structured messages use the bare
  `group_openid`; session-scope prefixes are normalized before delivery.
- QQ `allowed_groups` and cron `chat_type`; the `message` tool cannot redirect a reply
  to another conversation on remote channels.
- `/cron` dashboard and `/api/cron/jobs` for persisted scheduled jobs, sharing
  `<workspace>/cron/jobs.json` with the CLI and gateway.
- The 0.8.21 voice/Telegram surface and the governed V4 memory system remain available.
- Telegram `send_tts` MP3 delivery through `SendVoice` as a native voice note, without
  transcoding; ordinary audio remains an audio attachment.
- MediaStore `tool:send_tts` tagging so only synthesized voice becomes a voice message.
- WeCom keeps its AMR-only voice-message limit; TTS MP3 falls back to a file attachment.
- Optional Telegram rich messages (`use_rich_messages`) for final and streamed replies,
  with automatic fallback to standard messages.
- Bot API 10.5 audit; the adapter uses the 10.1 Rich Messages feature supported by the
  pinned telego. Ephemeral messages, widgets, TON and `setMySettings` are not enabled.
- `send_image` intent detection and image/sticker sending with Tavily/SerpAPI,
  concurrent candidate downloads, workspace media cache and scheduled cleanup.
- `search_files` (glob/grep), `download_file`, numbered-text `question` and
  session-level `todo`, all exposed as dashboard tool-library cards.
- Shared Tavily/SerpAPI configuration for `web_search` and `send_image`; Sogou removed
  from runtime and Bing Image Search not included.
- Bounded Logs page (2,000 lines), memoized log rendering, hidden-tab polling reduction,
  plain-text streaming reasoning and deferred Markdown. The 0.8.10 voice and memory
  surface remains.
- TTS audio stored under `<workspace>/media`; the Voice page can remove cached files
  older than one minute without touching other media.
- Intent-based voice replies for explicit requests (joke, song, story, voice reply),
  with no duplicate text and negative-instruction priority.
- Silent stop-generation control over `message.stop`; the current turn aborts without a
  `/stop` message or stop confirmation.
- MiMo design and Qwen style modes with `custom` / `auto` sources; custom presets are
  authoritative and non-empty, auto mode generates one sentence from `voice_request`.
- Official searchable MiMo/Qwen voice lists.
- QQ platform-ASR-only inbound voice for groups and C2C. WeChat TTS MP3 is sent as a
  file attachment; iLink drops bot-direction `voice_item` and native WeChat voice bubbles are
  not shipped.
- Voice and Memory dashboard pages localized in five languages.
- MiMo TTS with preset, style and voice-design modes; independent Qwen-Audio-TTS
  native protocol; editable provider settings and write-only API keys.
- Global Voice page, per-channel opt-in (all channels default off) and MP3 delivery
  through capable channels. QQ sends up to 60 seconds as a native voice message.
- TTS cache cleanup through the shared media TTL and expired orphan MP3 removal.
- SQLite long-term memory at schema v4 with ownership domains, review queue and
  versioned personas.
- Explicit v3 → v4 migration with `VACUUM INTO` backups of the database and ledger.
- Independent forget ledger with HMAC selectors, per-backend receipts and
  `recovery-status`.
- Fail-closed recovery gate and ordinary chat without memory.
- Send-point egress checks for primary, fallback, retry, streaming, `/btw`, subagents
  and background summaries.
- Hybrid retrieval with SQL-level status/domain/realm/audience/TTL filtering before
  `LIMIT`.
- Owner dashboard at `/memory`: overview, search, review, relationship/persona,
  settings, migration, repair and the 0.7.26 upgrade wizard.
- QQ group full messages, button/keyboard interactions, message recall, structured
  sends, lifecycle notifications and optional webhook mode.
- 40 model provider IDs, 20+ channel types, tools, MCP, skills, cron, hooks, heartbeat
  and subagents.
- A bilingual Docusaurus documentation site at
  [wenyinos.github.io/picoclaw](https://wenyinos.github.io/picoclaw/).

### Boundaries for the new tools

- `question` pending answers expire after 15 minutes and do not resume automatically.
- `todo` is persisted across restarts in 1.3.5 (still separate from governed long-term memory).
- Stickers are ordinary GIF/PNG/WebP images; no native sticker API is used.
- Sogou is not used; `tools.web.sogou` remains only for legacy config loading.
- Bing Image Search is not included.
- WeCom native voice needs MP3 → AMR transcoding; this patch does not transcode.
- Telegram rich messages fall back to standard messages when the Bot API or client
  rejects them.
- Bot API 10.2–10.5 features (ephemeral messages, widgets, TON, `setMySettings`) are not
  enabled; the pinned telego supports Bot API 10.1.

## IM channel parity follow-ups

1.3.5 retains these capabilities; the items below are the remaining follow-ups.

Deferred:

- Matrix encryption UX: device verification, key backup/SSSS and cross-signing
  UI. 1.0.1 introduced encrypted text, notice and media events, which remain active in 1.3.5.
- Real-account acceptance for the channels above; current tests use mock
  transports.
- Native approval buttons beyond Discord/Telegram/Feishu/QQ/Pico Web (other IM channels use text fallback).
- Quoted-message context for Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE (see `docs/design/im-reply-reference-followup.zh.md`).
- Office Connector is explicitly out of scope: it is an AI Office cloud
  connector, not an IM channel.

## Reserved but not wired

The following exist as configuration fields, tables or APIs, but are not active
production capabilities in 1.3.5:

- Reference-audio voice cloning inside PicoClaw (Voice Studio clones are created in its
  console and referenced by voice ID), Qwen3-TTS and Qwen inline voice design.
- Automatic voice conversion of every assistant reply and automatic long-audio
  splitting.
- **Contextual group auto-reply**: group replies still use `mention_only`, `prefixes`,
  or the permissive "reply to every full group message" default. A recent-context
  buffer with a rule/model reply gate, per-group rate limits, quiet hours and
  text-only defaults is not implemented.
- `sensitivity_capture` defaults to `explicit_only`. (In 1.3.5, `todo` persistence, Pico Web native approval cards, persistent `MemoryUseManifest`, `/incognito` no-memory sessions, LLM + deterministic event-time extraction, `summary_enabled` and `allow_tool_forwarding` are all implemented.)

## Explicit boundaries

- Memory is not a security boundary. A process with the same UID and filesystem access
  can bypass the application layer.
- `applied` in the ledger means the main-database stage, not that every external copy
  was deleted.
- `legacy_closed` means the obligation no longer blocks memory, not that deletion was
  verified.
- Group and public chats never see private memories, but a channel's `allow_from` list
  is access control, not memory permission.
- `budget_tokens=0` is not a reliable way to disable memory; use explicit enablement
  and permission controls.
- An empty `allowed_chat_recipients` list is compatibility mode, not strict default-deny.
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
  global default. The 0.9.20 QQ transport (GoQQBot) was verified on 2026-12-07: a
  10-hour post-deploy window had zero 4004/9005 errors (pre-deploy 12-06: 19× 4004,
  42× 9005) with QQ API connections established.
- **Updater trust**: updates only target the official `wenyinos/picoclaw` repository
  (`stable`/`nightly`; the dashboard API always replaces `picoclaw-launcher` and
  rejects custom `url`/`binary`). Verification requires a matching SHA-256 checksum
  and a matching platform/architecture asset. Publisher signature verification is
  not implemented. CLI custom HTTPS sources still require `--allow-custom-source`
  and a checksum.
- **Dashboard exposure**: the launcher binds loopback by default; `-public`/`-host`
  or `PICOCLAW_LAUNCHER_HOST` is an explicit exposure. First password setup requires
  the local one-time token (`$PICOCLAW_HOME/launcher-setup-token` or
  `PICOCLAW_LAUNCHER_SETUP_TOKEN`), not `PICOCLAW_LAUNCHER_TOKEN`.
- **Docker chain**: Compose builds local `picoclaw-local:agent/gateway/launcher`
  images from this repository; there is no upstream image pull. Build arguments
  `VERSION`/`GIT_COMMIT`/`BUILD_TIME` can be injected through
  `PICOCLAW_VERSION`/`PICOCLAW_GIT_COMMIT`/`PICOCLAW_BUILD_TIME` and checked with
  `picoclaw version` or the launcher version display.
- **Image input**: unknown/unrecognized image formats, corrupt images and images whose
  headers exceed 16384 px per edge, 40 MP per image or 80 MP per turn are rejected
  before full decode rather than falling back to the original.
- **Channel hardening boundaries**: Email requires a trusted `authserv_id` plus aligned
  DMARC/DKIM/SPF; MQTT always validates TLS chains and hostnames; WeCom App accepts
  only encrypted callbacks; MaixCam requires HMAC device authentication with targeted
  replies; LINE is outbound text-only and explicitly rejects image/voice calls.
- **Toolchain / docs**: the Docusaurus site requires Node.js >=22; the dashboard
  frontend uses pnpm per `web/frontend/package.json`.

## How to track changes

- [Changelog](./changelog.md) — release-level changes.
- [GitHub Releases](https://github.com/wenyinos/picoclaw/releases) — binaries and notes.
- [Long-term memory](./memory.md) — the memory contract.
- Post-Wave-1 enhancement plan (Wave 2–4): tracked in `docs/design/enhancement-roadmap-followup.zh.md` in the repository.
