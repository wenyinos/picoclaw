<p align="center">
  <img src="assets/logo.webp" alt="PicoClaw" width="360">
</p>

<p align="center">
  <strong>Ultra-lightweight personal AI assistant, written in Go.</strong><br>
  Long-term memory, a companion-oriented dashboard, and a single portable workspace.
</p>

<p align="center">
  <a href="docs/project/README.zh.md">简体中文</a> ·
  <a href="https://wenyinos.github.io/picoclaw/">Online docs</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go&logoColor=white" alt="Go">
  <img src="https://img.shields.io/github/v/release/wenyinos/picoclaw?label=Version&color=blue" alt="Version">
  <img src="https://img.shields.io/badge/Arch-x86__64%20%7C%20ARM64%20%7C%20RISC--V%20%7C%20LoongArch-blue" alt="Architectures">
  <img src="https://img.shields.io/badge/License-MIT-green" alt="License">
</p>

---

> **Fork notice:** This repository is the `wenyinos/picoclaw` fork of
> [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw). The fork was created in
> September 2026 from the upstream `main` branch, after upstream's latest tagged
> release (v0.3.1). Version numbers in this repository (0.7 through 1.3.5) are this
> fork's own release line and do not correspond to upstream tags. The fork keeps the
> upstream Go module path (`github.com/sipeed/picoclaw`) so existing imports continue
> to resolve; as a result, `go install github.com/wenyinos/picoclaw/...@<version>` is
> not supported. Use a release binary or build from a checkout with `make build`.

## A personal assistant that remembers

PicoClaw is a small, self-hosted AI assistant that runs on a laptop, a home server, or a $10 board. It connects to the chat apps and model providers you already use, executes tools, and keeps a workspace you own.

**1.3.5 is the current stable release.** Based on `v1.3.1` (`81d9795b`), it delivers the complete **Phase 1 → Phase 6** roadmap (commit `957b6645`): native Anthropic streaming, prompt caching, media, thinking and unified `protocol == "anthropic"` routing (Decision 1B, with `alibaba-coding-anthropic` defaulting `DisablePromptCache: true`), Gemini `CachedContentTokenCount`, persisted streaming cooldown state, non-UTF-8 `web_fetch` decoding, zero-dependency OOXML `read_office`, Whisper ASR and OpenAI TTS; Seahorse `ContextManagerConfig` and async `sessionKey` fix, Evolution cleaner with `resourcelock`, `/incognito` no-memory sessions, zero-migration multi-domain `relationship_state` and `capsule`, ledger multi-key rotation (`ledger_keys`) and `origin_retractions` in `forget-ledger.db`; persistent `MemoryUseManifest` (`memory_dependencies`), LLM/deterministic event-time extraction, Phase B topic cluster suggestions, timeline view, wired `summary_enabled` external summaries and `allow_tool_forwarding` egress guards (Decision 2A); Cron `gronx`/IANA timezone validation, `RunJobNow` and 20-entry ring history, persisted `TodoTool`, Outbox `resourcelock`/backoff replay/`/outbox`, 4-channel `MediaResultSender`, unified `IdentityLinks` and `/whoami`, shared validation/probe packages and headless ops CLI; independent `token-usage.db` (`0600`) with 15 wired LLM call sites and budget circuit breakers, authenticated Gateway SSE streams and Launcher proxy/observability UI, updater rollback (preserving S-4 without signature checks; audit item `X-7` fixed), backup archive download/upload and filtered `/api/memory/export`, dynamic `/ready` and `POST /api/gateway/reload`, `bwrap` isolation status, MCP `ToolListChangedHandler` refresh and `.artifacts/mcp/` TTL cleanup, Pico Web non-image uploads/session search/rename/export/fork/reset and native `ApprovalPrompter`/`ApprovalCleaner` buttons; quiet hours, `propose_commitment`/`list_commitments`, annual anniversary scans, multi-target proactive care, communication-preference approval plans, pure-image/reply-media routing fixes (`HasReplyMedia`), and opt-in emotional/complex intent routing. The main database stays on Schema v4 and config on Schema v3 with zero migrations and zero new dependencies. See the [1.3.5 release notes (Chinese)](docs/releases/v1.3.5.md), [1.3.1 release notes (Chinese)](docs/releases/v1.3.1.md), [1.3.0 release notes (Chinese)](docs/releases/v1.3.0.md), [1.2.7 release notes (Chinese)](docs/releases/v1.2.7.md), and `CHANGELOG.md`.

### Release progress

This table tracks this fork's independent release line. Upstream `sipeed/picoclaw`
has its own tags and release notes; upstream's latest release is v0.3.1.

| Version | Status | Main work |
|---|---|---|
| 1.3.5 | current stable | Complete Phase 1–6 delivery (`957b6645`): native Anthropic streaming/routing (1B), persisted cooldown, `web_fetch` non-UTF-8, `read_office`, Whisper/OpenAI TTS; Seahorse/Evolution isolation, `/incognito`, zero-migration multi-domain `relationship_state`/`capsule`, `forget-ledger.db` `ledger_keys` + `origin_retractions`; persistent `MemoryUseManifest`, event-time extraction, topic suggestions/timeline, `summary_enabled` + `allow_tool_forwarding` (2A); Cron validation/history/`RunJobNow`, persistent `TodoTool`, Outbox replay/`MediaResultSender`, `IdentityLinks`/`/whoami`, headless ops CLI; `token-usage.db` + Gateway SSE, updater rollback (S-4, X-7 fixed), backup download/upload, MCP dynamic refresh, Pico Web uploads/session ops/native approval buttons; quiet hours, commitments/anniversaries, preference plans, media routing & intent routing. Schema v4/v3 unchanged, 0 new deps |
| 1.3.1 | previous stable | DeepSeek `send_image` image search and reverse image search (`image` accepts URL, `media://` or workspace path; local Base64; DeepSeek text_to_image/image_to_image), unified quoted-message context across QQ native, WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu (images downloaded; files/voice/video summarized); no schema/config changes, no new dependencies |
| 1.3.0 | previous stable | Per-channel DM pairing (`dm_policy`, default `pairing`), `DirectOnly` command scope (14 commands + scoped menus), redacted approval summaries + Telegram/Feishu/QQ native buttons, pre-trigger group-history archiving + multi-bot/WeCom isolation + audit fixes (`C-2`/`C-4`/`G-4`/`G-5`/`G-10`), WebP/BMP decoding (`golang.org/x/image v0.49.0`), refined image-prompt preview before generation |
| 1.2.7 | previous stable | Agnes Image 2.5 Flash image provider (`apihub.agnes-ai.cn`, selectable with TeleAI), LLM prompt refinement before `generate_image`, separate `generate-image-*` cache with manual cleanup, TeleAI short ASR + MiMo ASR, code-audit remediation, virtualized chat list (`@tanstack/react-virtual`), 5-locale strings, docs/site sync |
| 1.2.6 | previous stable | Optional `generate_image` (TeleAI Xing-Image2.0) and `transcribe_audio` (TeleAI Xing-Audio4.0) tools, disabled by default and private-only: editable provider config in dashboard Media & Speech settings, `.security.yml` credentials with redacted GET, 600s default timeout, ffmpeg-based local PCM decoding with 60-second chunks (no public URL), 5-locale strings, docs/site sync |
| 1.2.5 | previous stable | Optional `bilibili`/`xiaohongshu` CLI tools (disabled by default, install `uv tool install bilibili-cli` / `xiaohongshu-cli`; optional `bilibili-cli[audio]` for `av`): group read-only, private login/write, confirm-gated deletes, workspace-only paths, QR PNG + background polling fixed notice, cookie login to CLI credential files; backend cards/status/signature and 5-locale strings |
| 1.2.0 | previous stable | Repository-wide remediation (17 commits, Phase 1–5): security/CSRF/XSS/SSRF/egress hardening, deadlock/race/lifecycle fixes, fail-closed `resourcelock` fallback, 1.1.6 compliance closure, performance & 41% smaller main frontend bundle, 19→61 Go module splits, `go vet`/linter cleanup, upgraded CI gates, Node-native frontend tests (34 cases) |
| 1.1.7 | previous stable | Web-chat boundary proposal approval: Pico-type allow-list, pending `memory_change_plans`, Dashboard approve/reject, supersedes-boundary bypass closed; Cron Start/Stop race fix; full Prettier and hooks cleanup |
| 1.1.6 | previous stable | 2026-12 cross-process config/Cron concurrency fixes: config writes decoupled from gateway shared locks, config-pair read lock and safe publish, Cron jobs.json cross-process lock |
| 1.1.5 | previous stable | 2026-12 security and reliability hardening: strict backup/restore proof, channel/MQTT/WeComApp/MaixCam/Email auth, setup-token sessions, updater checksum enforcement without publisher signatures, media/config/tool limits, release and installer hardening |
| 1.1.3 | previous stable | Verified memory backups and full-installation migration, queued/cancellable restores with health reports, cross-process lock, configurable retention and optional scheduled memory backups |
| 1.1.2 | previous stable | Removes SILK outbound; QQ sends MP3 as voice (`file_type=3`), Weixin sends MP3 as a file; deprecated SILK config fields ignored |
| 1.1.1 | previous stable | Brief SILK conversion fix; superseded by 1.1.2 removal |
| 1.1.0 | previous stable | SILK (removed in 1.1.2), five-language bot text, outbound guard/outbox, Telegram scoped allowlists, Feishu topics/command panel, DingTalk card/text, WhatsApp LID, per-bot agent_id/alias and connection tests; 1.0.1 Matrix E2EE retained |
| 1.0.1 | previous stable | Matrix E2EE encrypted media (AES-256-CTR, SHA-256 verification, plaintext-media rejection); 1.0.0 IM surface retained |
| 1.0.0 | previous stable | Full dsh-im IM parity: WeCom App, Email, Matrix goolm E2EE, iMessage attachments, Feishu live COT, DingTalk AI Card, QQ native menu, Slack/Discord streaming, Discord approvals, WhatsApp native modes, WeChat quota queue, group history, proactive delivery, multi-instance dashboard |

<details>
<summary>Earlier releases (0.7.0–0.9.31)</summary>

| Version | Status | Main work |
|---|---|---|
| 0.9.35 | released | Retrieval evidence gate, `semantic_min_similarity` default 0.50, temporal quantity queries, chunk snippets, whole-entry fallback weighting, profile/realm ordering; Database maintenance tab and restart button |
| 0.9.33 | released | Chunked semantic index (`entry_embedding_chunks`), query-type routing with BM25, similarity/final-score floors, MMR and realm/profile quotas |
| 0.9.32 | released | Dashboard Max Parallel Turns (1–8), manual semantic index backfill button with `entry_embeddings` guard, `embedding_model` alias resolution fix |
| 0.9.31 | released | Voice Studio (Aliyun LingQue) third voice provider: origin-only Base URL mapped to `/v1/tts/synthesize`, platform voice IDs, preset/style modes, voice cloning by platform voice ID |
| 0.9.30 | released | Opt-in companion state (mood/stage/milestones), Zhihu site search/hotlist/Zhida/knowledge-base/PDF-PPT tools sharing one Access Secret, per-tool private/group switches, all tools default on except hardware |
| 0.9.21 | released | Global agent temperature setting in the dashboard, `memory` search `limit` support, gofmt sweep, 0.9.20 QQ deployment verification |
| 0.9.20 | released | QQ transport replaced with GoQQBot v0.3.0 (built-in token refresh and WebSocket reconnect), fixing repeated 4004 authentication failures after session timeouts |
| 0.9.16 | released | Semantic search through the `memory` tool (shared LRU, lexical fallback), per-domain personas (`personas.domain_id`, required migrate), vector-scale documentation |
| 0.9.15 | released | Opt-in model-based extraction with rule fallback, proactive outreach (commitments/scheduled/mood/silence), semantic retrieval channel over local vectors, per-channel memory-domain routing, optional `entry_embeddings` migration |
| 0.9.6 | released | Zhihu global search provider, workspace-wide `rm`/`chmod` with workspace-only path guards, protected `workspace/memory`, persistent web stop button |
| 0.8.21 | released | Telegram MP3 native voice notes without transcoding, MediaStore voice tagging, WeCom AMR/file fallback, optional Telegram rich messages with standard-message fallback |
| 0.8.11 | released | Logs page 2,000-line cap, hidden-tab polling, memoized log lines, plain-text streaming reasoning, deferred Markdown, workspace TTS cache with manual cleanup, WeChat MP3 file fallback |
| 0.8.10 | released | Intent-based voice replies without duplicate text, stop generation, MiMo/Qwen custom-auto sources, official voice lists, QQ platform ASR, 5-language Voice/Memory pages; WeChat MP3 voice claim corrected in 0.8.11 |
| 0.8.0 | released | Global Voice page, MiMo preset/style/design, independent Qwen-Audio-TTS, per-channel opt-in, QQ MP3 voice messages up to 60 seconds, TTS cache cleanup, DeepSeek web search |
| 0.7.30 | released | QQ group full messages, buttons/interactions, recall and structured send, lifecycle notifications, optional webhook mode; bilingual Docusaurus documentation site and Launcher docs links |
| 0.7.26 | released | One-time repair wizard in Database repair: preview/confirm, mandatory main+ledger backup, safe default-domain restoration, legacy cleanup closure with residual audit, and recovery recheck; test side-effect cleanup |
| 0.7.25 | released | Replay blocked/revision gates, recovery readiness gate, per-locator ledger receipts, successor cleanup jobs, origin-event production wiring, durable extraction references, realm/import isolation, Seahorse race fix, budget/LIKE/egress corrections, OpenAPI 3.1 |
| 0.7.20 | released | Correct tombstone enforcement, owner-only model governance, strict write DTOs, audit actors/request IDs, atomic fresh bootstrap and repair backup, Seahorse conversation isolation and per-message cleanup, evidence roots, full egress send-point coverage, pre-`LIMIT` TTL/layer filtering |
| 0.7.10 | released | Chat-kind enforcement across prompts/tools, tool governance, storage-level secret rejection, single-provider egress, ledger backup/verify, FTS/LIKE permission before `LIMIT`, Correct/summary/cleanup consistency |
| 0.7.4 | released | Deprecated `private_channels` compatibility; fixes the 0.7.3 startup block |
| 0.7.3 | released | Private-channel opt-out semantics; group/public chats skipped by extraction |
| 0.7.2 | released | Explicit migration; v3/missing-object v4 databases open fail-closed |
| 0.7.1 | released | Initial egress gate for fallback/streaming, JSONL forget cleanup, governance dashboard |
| 0.7.0 | released | Schema v4, domains/bindings/grants, independent forget ledger, source events, summary evidence, commitments/recalls, durable jobs |

</details>

1.3.5 delivers the full Phase 1–6 roadmap (`957b6645`, CI `51950761571` 6/6 green, `build` `51950761153` green, `Deploy Pages` `51948965326` green); 1.3.1 adds DeepSeek `send_image` image search/reverse image search and unified quoted-message context; 1.3.0 delivers Wave 1 security, channel UX, concurrency and media fixes; see the [1.3.5 release notes (Chinese)](docs/releases/v1.3.5.md), [1.3.1 release notes (Chinese)](docs/releases/v1.3.1.md), [1.3.0 release notes (Chinese)](docs/releases/v1.3.0.md) and `CHANGELOG.md` for details. It keeps main schema v4, config schema v3, all published JSON config fields intact and adds zero new dependencies (retaining `golang.org/x/image v0.49.0` from 1.3.0), while adding only two out-of-main-DB stores: `ledger_keys`/`origin_retractions` in `forget-ledger.db` and `<PICOCLAW_HOME>/state/token-usage.db`.

There is no main-database schema change after v4. 1.3.5 completes Phase 1–6 on top of 1.3.1 with zero migrations and zero new dependencies (native Anthropic streaming/routing, `read_office`, Whisper/OpenAI TTS, `/incognito`, zero-migration multi-domain `relationship_state`/`capsule`, `ledger_keys`/`origin_retractions`, persistent `MemoryUseManifest`, event-time extraction, topic suggestions/timeline, `summary_enabled`/`allow_tool_forwarding`, Cron/Todo/Outbox/`IdentityLinks`/ops CLI, `token-usage.db`/SSE, updater rollback without signatures, backup upload/download, MCP dynamic refresh, Pico Web uploads/session ops/native approval buttons, quiet hours, commitments/anniversaries, preference approval plans, pure-image/reply-media routing and opt-in intent routing). 1.3.1 adds DeepSeek `send_image` image search/reverse image search and unified quoted-message context across QQ native, WeCom AI Bot, Weixin, WhatsApp Native, Telegram, Discord and Feishu; 1.3.0 adds per-channel DM pairing, `DirectOnly` command scopes, approval summaries with Telegram/Feishu/QQ native buttons, pre-trigger group history, WeCom instance isolation, concurrency audit fixes (`C-2`, `C-4`, `G-4`, `G-5`, `G-10`), WebP/BMP decoding and image-prompt preview notices without touching either schema; 1.2.7 adds the Agnes provider, prompt refinement, image cache cleanup, short TeleAI ASR + MiMo ASR, audit remediation and chat virtualization without touching either schema; 1.2.6 adds optional image-generation and speech-recognition tools (`generate_image`, `transcribe_audio`) without touching either schema; 1.2.5 adds optional local CLI tools (`bilibili` and `xiaohongshu`) without touching either schema; 1.2.0 completes the Phase 1–5 security, concurrency, performance, refactoring, and CI remediation without touching either schema; 1.1.7 adds boundary proposal approval without touching either schema; 1.1.6 fixes config/Cron cross-process concurrency without touching either schema; 1.1.5 applies the security/reliability remediation without touching either schema; 1.1.3 adds memory/full backups and restore without touching any schema; 1.1.2 removed SILK outbound; 1.1.0 added IM reliability and channel features without touching the memory schema. 1.0.1 added Matrix E2EE encrypted media (AES-256-CTR, SHA-256 verification, plaintext-media rejection). 1.0.0 added IM channels and shared capabilities without touching the memory schema: WeCom App, Email, Matrix (goolm text E2EE), iMessage attachments, group history and `group_history`/`group_file` tools, optional group-context injection, queue/steer persistence with restart notices, proactive delivery plus `/delivery` session sync, context enhancement, inbound image limits, tool approvals with Discord/Telegram/Feishu/QQ native buttons, multi-instance dashboard management, and Feishu/DingTalk/QQ/Slack/Discord/WhatsApp/WeChat native updates. It retains the 0.9.35 retrieval evidence gate and the 0.9.33 chunked semantic index, query routing, MMR and realm/profile quotas. Schema-adjacent additions remain optional (`entry_embeddings`, `entry_embedding_chunks`; explicit `picoclaw memory migrate` or the settings-page button) or the required `personas.domain_id` repair column (older v4 databases fail closed until an explicit migrate adds it; existing rows default to `legacy_unassigned`). Explicit boundaries remain: scripts are private-chat-only; `preferred` isolation falls back without bwrap; MCP arguments are not covered by `restrict_to_workspace`; OAuth credentials are not migrated; Copilot is not registered; 1.0.1 Matrix E2EE supports encrypted text/notice and encrypted media, but device verification, key backup/SSSS and cross-signing UI are not provided; Office Connector is not an IM channel; real-account validation is still required for each platform; Slack, OneBot, Matrix, DingTalk, WeCom App, Email and LINE still lack inbound reply references; Wave 4.3 long-term extensions remain unplanned/unimplemented; animated WebP decoding is unsupported and falls back; `question` pending answers expire after 15 minutes; stickers are ordinary images; Sogou and Bing Image Search are not used; SILK outbound remains banned and updater signature checks remain omitted (S-4); voice cloning, Qwen3-TTS, automatic voice for every reply and long-audio splitting remain unimplemented.

### Memory that lasts

- **SQLite memory store** at `workspace/memory/memory.db`, with exact and near-duplicate detection, conflict superseding, and an evidence chain for every write.
- **Layered memory**: user profile, relationship state (names, stage, anniversaries, boundaries), episodic events, procedural knowledge, and versioned personas.
- **Real vs. fictional isolation**: role-play and story settings are stored separately and are never mixed into the user's real profile. A write firewall keeps dialogue and setting documents out of `real/profile`.
- **Human review queue**: uncertain memories wait in `pending_review` and are not injected until approved.
- **Governance loop**: `inspect / confirm / correct / archive / restore / forget`. Content changes create a new version, pinned core memories refuse silent overwrites, and forgetting also removes the relationship-state copies (nicknames, birthdays) that feed the prompt block.
- **Forget ledger**: `forget` journals the obligation to an independent `forget-ledger.db` before touching the database. Restoring an older backup does not resurrect forgotten content; `replay-forget` now follows manifest entry IDs plus permission domains instead of a database-wide hash scan. A missing or damaged ledger keeps reads available but fails `forget` closed, and migration/repair backups include both the database and the ledger. `memory forget-audit` reports historical operations without deleting anything.
- **Permission domains and chat kinds**: entries carry a `domain_id`; dedupe, auto-replace and capsule reads never merge different domains. Group/public chats only see audience `""`/`all` in prompts and the `memory` tool, even on channels that are otherwise private.
- **Governed model tools**: models keep a controlled allowlist (`add / search / inspect / non-core correct / legacy capsule / forget preview`) governed by `MemoryService`. Confirmation, archive/restore, relationship updates and any force/pinned change are owner-only. Boundary changes are the exception: from an allowed Pico-type Web chat in `memory.boundary_proposal_channels`, the model may create pending `boundary_add` / `boundary_correct` plans; nothing enters prompts until the owner approves them in the memory dashboard, and IM/CLI/model approval is not available. Passwords, verification codes, API keys and private keys are rejected at `Store.Add`, not at one caller.
- **Evidence-bound summaries**: manual topic/stage clusters, one claim per source, a generation + membership check before publishing, and invalidate-on-change. Summaries are revocable views, never authoritative facts.
- **Time semantics**: today/yesterday/last week/last summer are parsed deterministically into `date / range / approximate / planned`; approximate phrases never get a fabricated day.
- **Hybrid retrieval**: anchor (facet/predicate/title), FTS5, LIKE, temporal overlap, and one-hop relation expansion. Visibility is applied in SQL before `LIMIT`, including the FTS and LIKE channels, so an invisible row cannot starve a visible one.
- **Scene capsules**: `load_capsule` returns the T0 writing rules in one call (full or compact); capsules use the real request channel and return empty for public/group chats.
- **Real budget accounting**: fixed, boundary and retrieval blocks are counted separately, and `memory audit` prints the measured tokens.
- **Schema v4 migration**: one explicit segment from v3 to v4 with `VACUUM INTO` snapshots of both the database and the ledger. Databases older than v3 must be upgraded with 0.6.x first; see [Memory schema v4](docs/reference/memory-schema-v4.md).
- **Backup and migration**: the memory page creates verified `memory-backup-*.tar.gz` archives (same-logical-point database + forget ledger pairing proof, configurable retention and optional automatic backups) and owner-confirmed restores applied before the store opens. Restores validate structural and ledger equivalence first and roll back on failure; an unverified ledger replacement requires the explicit disaster confirmation phrase. A full-installation archive additionally covers `config.json`, `.security.yml`, launcher auth, workspace sessions, personality files, cron state and consistent SQLite snapshots for machine-to-machine migration; logs, caches and media are excluded. Full archives contain plaintext secrets and are not encrypted.
- **Egress gate**: when `memory.allowed_chat_recipients` is non-empty, every actual provider call that can carry memory or session-derived content — primary, fallback, retry, streaming, `/btw`, subagent loops and background summaries — must match the list or return the non-retryable `memory egress denied`. A policy denial stops the chain instead of silently switching providers.
- **Cross-store forget cleanup**: JSONL and Seahorse both verify complete source roots before deletion; duplicate messages, tool-call text and summaries derived from a forgotten message are covered. Unverifiable fragments remain `unavailable/partial` rather than being guessed.
- **Channel visibility (opt-out)**: private memories are visible in every channel by default; exclude the ones you do not want in the settings page (checkboxes, all checked by default). Group/public chats never see them in prompts or tools.

### A dashboard for the relationship

The launcher includes a dedicated **Memory** page at `/memory`:

- Overview of entry counts, database size, relationship state, and pending reviews.
- Database maintenance → Migration: schema version, empty predicates, relationship count, FTS rows and tokenizer, one-click backup and upgrade.
- Settings → Backup and restore: memory or full-installation archives, retention and automatic backup policy, pending-restore details/cancel, last restore report and post-restore health.
- Search and edit memories by realm, layer, and status.
- Review queue to confirm real facts, mark fiction, or archive noise.
- Relationship and persona editor with version history.
- Settings for budget, auto-extraction, private channels, and retention.
- One-shot import of a 0.3.x workspace.

### Workspace you can move anywhere

- The workspace contains no machine-specific absolute paths.
- `agents.defaults.workspace` accepts a relative value such as `"workspace"`, resolved against `PICOCLAW_HOME`.
- `memory.db` and `forget-ledger.db` are self-contained; stop the process, copy the memory directory, and start it on another machine. Restore the pair together.
- Sessions are append-only JSONL and are written asynchronously, so saving history stays off the response path.

### Faster, quieter responses

The 0.5 streaming work also tightened the streaming path: intermediate Pico frames are throttled, the final frame is published before session persistence and compaction, WebSocket writes have deadlines, provider connections are pooled, and session appends are batched. On a local Pico WebSocket test the first visible frame arrives in under a millisecond; model time dominates.

### Runs almost anywhere

- x86_64, ARM64, ARMv7, RISC-V, LoongArch.
- Linux/mipsle is not published: the pure-Go SQLite driver does not support MIPS32.
- Linux, macOS, Windows, Android/Termux, Docker.
- OpenAI-compatible APIs, Anthropic, Gemini, Bedrock, Azure, local models, and more.
- Telegram, Discord, Slack, Feishu, WeCom, QQ, IRC, MQTT, and a native Pico WebSocket UI.

---

## Core capabilities

The 0.7 memory work sits alongside PicoClaw's original assistant features:

- **Chat channels** — Telegram, Discord, Slack, Feishu/Lark, WeCom, WeChat, QQ, DingTalk, LINE, IRC, MQTT, VK, and the native Pico WebSocket UI. See [Chat apps](docs/guides/chat-apps.md).
- **Model providers** — OpenAI-compatible APIs, Anthropic, Gemini, Bedrock, Azure, and local runtimes; fallback chains and a light model for side questions. See [Providers](docs/guides/providers.md).
- **Tools** — file read/write/edit, shell execution, web search/fetch, messaging, media and image handling, scheduling, and sub-agents. See [Tools](docs/reference/tools_configuration.md).
- **MCP** — connect external Model Context Protocol servers and expose their tools to the agent. See [MCP CLI](docs/reference/mcp-cli.md).
- **Skills** — workspace, global, and builtin skill sources; search, install, and use skills from chat. See [Configuration](docs/guides/configuration.md).
- **Automation** — cron jobs with live CLI reload, direct delivery, shell commands, and visible failure state; heartbeat tasks, hooks, and optional agent self-evolution. See [Cron](docs/reference/cron.md), [Hooks](docs/architecture/hooks/README.md), and [Agent evolution](docs/architecture/agent-self-evolution.md).
- **Sub-agents** — async background work and long-running task orchestration. See [Spawn and async tasks](docs/guides/spawn-tasks.md).
- **Interfaces** — CLI (`onboard`, `agent`, `gateway`), desktop launcher, Docker, and Android/Termux. See [Docker](docs/guides/docker.md) and [Termux](docs/guides/android-termux.md).
- **Memory** — SQLite long-term memory, relationship/persona state, review queue, cross-layer search, repair dashboard, and CLI. See [Long-term memory](docs/guides/memory.md).
- **System prompt** — a global operator instruction layer managed from the launcher and applied to every channel without a restart. See [Configuration](docs/guides/configuration.md).

---

## Quick start

### Use a release binary

```bash
picoclaw onboard
picoclaw gateway
# optional desktop UI
picoclaw-launcher
```

Open `http://localhost:18800` for the launcher. The memory page is at `/memory`.

### Build from source

Requirements: Go 1.27+, Node.js 20+, pnpm, make.

```bash
git clone https://github.com/wenyinos/picoclaw.git
cd picoclaw

make build              # terminal/gateway binary
make build-launcher     # desktop launcher with embedded Web UI
```

Artifacts are written to `build/`.

`go install github.com/wenyinos/picoclaw/cmd/picoclaw@<version>` does not work for
this fork: `go.mod` intentionally declares the upstream module path
(`github.com/sipeed/picoclaw`) and keeps upstream `replace` directives, so Go rejects
the remote install. Build from this checkout or use a release binary.

If you invoke Go directly, include the project build tags:

```bash
CGO_ENABLED=0 go build -tags stdjson ./...
```

`stdjson` selects the standard-library JSON backend.

---

## Memory configuration

```json
{
  "agents": {
    "defaults": {
      "workspace": "workspace"
    }
  },
  "memory": {
    "enabled": true,
    "db_path": "memory/memory.db",
    "budget_tokens": 1200,
    "auto_extract": true,
    "private_channel_exclusions": [],
    "inject_fictional": false,
    "review_required": true,
    "episodic_retention_days": 365
  }
}
```

Older 0.3.x configs do not need a `memory` section: loading them applies these defaults automatically. Use `"workspace": "workspace"` to keep the configuration portable across machines and users.

The SQLite database is the only runtime memory source. PicoClaw never reads `MEMORY.md` or daily notes at runtime, including when `memory.enabled` is `false`; disabling memory means no long-term memory is injected, not a Markdown fallback.

### Memory CLI

```bash
picoclaw memory migrate
picoclaw memory repair --dry-run
picoclaw memory inspect <id>
picoclaw memory rebuild-fts
picoclaw memory forget <id> --yes
picoclaw memory replay-forget
picoclaw memory cleanup
picoclaw memory ledger-verify --backup <path>
picoclaw memory capsule --preset t0_compact
picoclaw memory import --from /path/to/old-workspace
picoclaw memory audit
picoclaw memory stats
picoclaw memory compact --retention-days 365
picoclaw memory export --out memories.jsonl
picoclaw memory render
```

See [Long-term memory](docs/guides/memory.md) for the data model, deduplication rules, review workflow, and API.

---

## Migrating to 1.3.1

1.3.1 keeps the same main memory schema (v4) and config schema (v3) as 1.2.7, 1.2.6, 1.2.5, 1.2.0, 1.1.7, 1.1.6, 1.1.5 and 1.1.3: a current v4 database and an existing `config.json` load as-is; no database migration is required. **Behavior change:** controlled IM channels without an explicit `dm_policy` now default to `"pairing"`, so unknown DM senders receive a pairing code prompt until approved in the Dashboard channel page (senders already listed in `allow_from` are unaffected; set `dm_policy` to `"allowlist"` or `"open"` per channel if needed). `generate_image` sends the refined prompt back to the originating chat before invoking the image provider. If you are upgrading from 1.1.3 or earlier, review the [1.1.5 release notes](docs/releases/v1.1.5.md) (Email, MaixCam, WeComApp, MQTT, USB notifications and the Dashboard first-setup token), the [1.1.7 release notes](docs/releases/v1.1.7.md) (boundary proposal controls), and the [1.2.0 release notes](docs/releases/v1.2.0.md) for the remediation summary. The steps below are the one-time **v3 → v4 memory migration introduced in the 0.7 line**; they are only needed when the workspace predates schema v4, or when an older v4 database is missing the required `personas.domain_id` column. If `picoclaw memory stats` already reports schema v4 with the column present, skip to step 5.

The memory database remains `workspace/memory/memory.db`. **0.7.2 and later never
migrate on startup**: an existing v3 database opens in fail-closed mode (`schema
migration required` on reads/writes) until you run `picoclaw memory migrate` or use
`/memory` → “Database maintenance → Migration”. Databases older than v3 are rejected:
open them once with a 0.6.x build to reach v3 first. See [Memory schema
v4](docs/reference/memory-schema-v4.md) for the full matrix.

1. **Stop the services**

   ```bash
   systemctl --user stop picoclaw picoclaw-launcher
   ```

2. **Back up the workspace**

   ```bash
   cp -a ~/.picoclaw/workspace ~/.picoclaw/workspace.backup-$(date +%F)
   ```

3. **Start 1.3.1 and run the memory migration if needed**

   For a pre-v4 database, memory reads and writes stay disabled until the explicit migration runs. Open `http://localhost:18800/memory` → “Database maintenance → Migration” and run it.

   ```bash
   systemctl --user start picoclaw picoclaw-launcher
   ```

   Open `http://localhost:18800/memory` → “Database maintenance → Migration” and run the migration. The CLI equivalent is:

   ```bash
   picoclaw memory migrate
   ```

   1.3.1 keeps the main schema at v4: an existing v4 database that predates `personas.domain_id` opens fail-closed until the explicit migration adds the required column; a current v4 database opens normally. The same migration also creates the optional `entry_embeddings` and `entry_embedding_chunks` tables used by semantic retrieval (the migration page and the memory settings page both show when they are pending; the settings page also provides the manual **Create index** backfill). The migration is idempotent and backs up first. It adds the v4 governance columns and tables, rebuilds `sources` field by field, creates the isolated `legacy_unassigned` domain, replaces the exact-fingerprint index with a per-domain one, rebuilds FTS when missing, and writes rotated `memory/backups/memory.db.bak-*` and `forget-ledger.db.bak-*` snapshots (the newest two of each are kept). The removed v1/v2/v3 repairs are not replayed.

4. **Verify**

   ```bash
   sqlite3 ~/.picoclaw/workspace/memory/memory.db "PRAGMA integrity_check;"
   ```

   Also check the entry counts and that a public channel cannot see a `fictional/private` persona.

5. **0.3.x workspaces only**

   Run `picoclaw memory import --from ~/.picoclaw/workspace` once before or after the upgrade. The old `MEMORY.md` is never read at runtime.

Notes:

- The v0.4.6 tag remains available; install 1.3.1 to get DeepSeek `send_image` image search/reverse image search, unified quoted-message context, per-channel DM pairing (`dm_policy`), `DirectOnly` command scopes, redacted approval summaries with Discord/Telegram/Feishu/QQ native buttons, pre-trigger group history, WeCom multi-instance fixes, WebP/BMP decoding and refined image-prompt previews, plus all 1.2.7 and earlier capabilities (Agnes/TeleAI `generate_image`, TeleAI short ASR / MiMo `transcribe_audio`, `bilibili`/`xiaohongshu` CLI tools, Phase 1–5 review remediation, owner-approved Web boundary proposals, cross-process config/Cron fixes, verified memory/full backups, MP3 voice delivery, five-language bot text, governed memory, evidence-gated retrieval, companion state, Zhihu tools, per-tool private/group switches and Voice Studio).
- After restoring a database backup, verify the ledger pair with `picoclaw memory ledger-verify --backup <forget-ledger snapshot>` before replaying forgets. Check `picoclaw memory recovery-status` before enabling long-term memory again.
- If an upgraded database shows `default_domain_missing`, `entries_without_domain`, or historical `cancelled_cleanup_jobs`, use `/memory` → “Database maintenance → Repair” → “One-time upgrade wizard”. It previews, backs up, repairs the default domain, closes unverifiable legacy cleanup obligations as `legacy_closed`, and rechecks readiness. `legacy_closed` is not a verified deletion.
- Historical 0.3.x → 0.4.0 guide: [migration/0.4.0.md](docs/migration/0.4.0.md).
- The old `MEMORY.md` is only an import source; raw session history stays in `workspace/sessions/*.jsonl`.
- `memory.db` is WAL-mode SQLite; stop the process before copying the workspace, or run `picoclaw memory audit` once to checkpoint an idle store.
- `memory forget` is a hard delete. Run it without `--yes` first to see the cascade preview; `memory replay-forget` re-applies tombstones after restoring a backup.


## Providers and channels

PicoClaw supports OpenAI-compatible endpoints plus Anthropic, Gemini, Bedrock, Azure, and local runtimes. Configure models in `model_list`; the launcher's Models page can add and test them.

Chat channels include Telegram, Discord, Slack, Feishu/Lark, WeCom, WeChat, QQ, DingTalk, LINE, IRC, MQTT, VK, and the native Pico WebSocket UI.

- [Provider guide](docs/guides/providers.md)
- [Chat apps guide](docs/guides/chat-apps.md)
- [Configuration reference](docs/guides/configuration.md)

---

## Documentation

- [Online documentation](https://wenyinos.github.io/picoclaw/)
- [1.3.1 release notes (Chinese)](docs/releases/v1.3.1.md)
- [1.3.0 release notes (Chinese)](docs/releases/v1.3.0.md)
- [1.2.7 release notes (Chinese)](docs/releases/v1.2.7.md)
- [1.2.6 release notes (Chinese)](docs/releases/v1.2.6.md)
- [1.2.5 release notes (Chinese)](docs/releases/v1.2.5.md)
- [1.2.0 release notes (Chinese)](docs/releases/v1.2.0.md)
- [1.1.7 release notes (Chinese)](docs/releases/v1.1.7.md)
- [1.1.6 release notes (Chinese)](docs/releases/v1.1.6.md)
- [1.1.5 release notes (Chinese)](docs/releases/v1.1.5.md)
- [1.1.3 release notes (Chinese)](docs/releases/v1.1.3.md)
- [1.1.2 release notes (Chinese)](docs/releases/v1.1.2.md)
- [1.1.1 release notes (Chinese)](docs/releases/v1.1.1.md)
- [1.1.0 release notes (Chinese)](docs/releases/v1.1.0.md)
- [1.0.1 release notes (Chinese)](docs/releases/v1.0.1.md)
- [1.0.0 release notes (Chinese)](docs/releases/v1.0.0.md)
- [Project poster](docs/assets/picoclaw-poster.png)
- [Long-term memory](docs/guides/memory.md) · [中文](docs/guides/memory.zh.md)
- [Memory schema v4 migration (v3 → v4)](docs/reference/memory-schema-v4.md)
- [Historical 0.5.x migration](docs/migration/0.5.10.md)
- [Changelog](CHANGELOG.md)
- [Configuration](docs/guides/configuration.md)
- [Routing and sessions](docs/guides/routing-guide.md)
- [Session system](docs/architecture/session-system.md)
- [Agent evolution](docs/architecture/agent-self-evolution.md)
- [Documentation index](docs/README.md)

---

## About this repository

This is the `wenyinos/picoclaw` fork, not the upstream `sipeed/picoclaw` project. It
starts from an upstream `main` snapshot taken after the v0.3.1 release and uses its own
version line; the fork notice at the top and the release-progress table above explain
the module-path and `go install` constraints.

The main differences from upstream are:

- **Governed long-term memory (schema v4)** — permission domains, review queue,
  versioned personas, an independent HMAC forget ledger, fail-closed recovery,
  evidence-bound summaries, send-point egress checks, hybrid retrieval with
  whole-entry/chunk vectors, MMR and scene capsules.
- **Companion features** — relationship/persona state, opt-in mood, stage and
  milestone tracking, and the `/memory` dashboard.
- **Broader IM surface** — the 1.0.x dsh-im parity work (WeCom App, Email, Matrix
  goolm text E2EE and encrypted media, iMessage, group history, queue/steer
  persistence, proactive delivery, Discord approvals, multi-instance dashboard)
  plus the earlier Feishu/DingTalk/QQ/Slack/Discord/WhatsApp/WeChat updates listed
  above.
- **Execution and workspace safety** — private-chat-only `exec`, bwrap isolation,
  workspace path guards, and `workspace/memory` deletion protection.
- **Voice and search** — multi-provider TTS (MiMo, Qwen-Audio-TTS, Voice Studio),
  Telegram native MP3 voice notes, Tavily/SerpAPI/Zhihu search, and image sending.

Release binaries are built and published from this repository. Upstream documentation
does not describe these fork-specific behaviours.

## License

MIT. See [LICENSE](LICENSE).
