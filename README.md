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

## A personal assistant that remembers

PicoClaw is a small, self-hosted AI assistant that runs on a laptop, a home server, or a $10 board. It connects to the chat apps and model providers you already use, executes tools, and keeps a workspace you own.

**0.9.35 is the current stable release.** It hardens long-term memory retrieval after 0.9.33: entries without lexical, anchor, temporal or meaningful semantic evidence no longer pass on importance/recency alone; `semantic_min_similarity` now defaults to `0.50`; quantity and duration queries use a temporal profile; semantic hits return the best-matching chunk snippet; whole-entry vectors are a lower-weighted fallback; and short profile facts no longer outrank topic memories. The memory dashboard merges migration and repair into **Database maintenance**, explains each tab, and exposes a **Restart Gateway** button after settings require it. It retains the 0.9.33 chunked semantic index, query routing and MMR, the 0.9.32 Max Parallel Turns setting and manual **Create index** backfill, the 0.9.31 Voice Studio provider, the 0.9.30 opt-in companion state, Zhihu content/small tools and per-tool private/group switches; the 0.9.21 dashboard temperature setting and `memory` search `limit` support, the 0.9.20 GoQQBot QQ transport, the 0.9.16 memory-tool semantic search and per-domain personas, the 0.9.15 opt-in memory surface, the 0.9.6 search and execution-security surface, strict bwrap isolation, the Go 1.27.4 runtime, API-key authentication, QQ group routing and the `/cron` dashboard.

### Release progress

| Version | Status | Main work |
|---|---|---|
| 0.9.35 | current stable | Retrieval evidence gate, `semantic_min_similarity` default 0.50, temporal quantity queries, chunk snippets, whole-entry fallback weighting, profile/realm ordering; Database maintenance tab and restart button |
| 0.9.33 | released | Chunked semantic index (`entry_embedding_chunks`), query-type routing with BM25, similarity/final-score floors, MMR and realm/profile quotas |
| 0.9.32 | released | Dashboard Max Parallel Turns (1–8), manual semantic index backfill button with `entry_embeddings` guard, `embedding_model` alias resolution fix |
| 0.9.31 | released | Voice Studio (Aliyun LingQue) third voice provider: origin-only Base URL mapped to `/v1/tts/synthesize`, platform voice IDs, preset/style modes, voice cloning by platform voice ID |
| 0.9.30 | released | Opt-in companion state (mood/stage/milestones), Zhihu site search/hotlist/Zhida/knowledge-base/PDF-PPT tools sharing one Access Secret, per-tool private/group switches, all tools default on except hardware |

<details>
<summary>Earlier releases (0.7.0–0.9.21)</summary>

| Version | Status | Main work |
|---|---|---|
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

There is no main-database schema change after v4; 0.9.35 hardens retrieval with an evidence gate, calibrated score floors, temporal duration matching, chunk snippets and profile/realm ordering while keeping the 0.9.33 chunked semantic index, query-type routing, MMR and realm/profile quotas, the 0.9.32 Max Parallel Turns setting and manual index backfill, the 0.9.31 Voice Studio provider, the 0.9.30 opt-in companion state, Zhihu content/knowledge/small-tool surfaces and per-tool private/group switches, the 0.9.21 dashboard temperature setting and `memory` search `limit` fix, the 0.9.20 QQ connection stability fix, the 0.9.16 memory-tool semantic search and per-domain personas, the 0.9.15 opt-in capabilities, the 0.9.6 search and execution-security surface and the governed V4 memory system. Schema-adjacent changes are optional add-ons (`entry_embeddings`, `entry_embedding_chunks`; created by an explicit `picoclaw memory migrate` or the settings-page button; absence never blocks startup) and the required `personas.domain_id` repair column (older v4 databases fail closed until an explicit migrate adds it; existing rows default to `legacy_unassigned`). Remaining boundaries are explicit: scripts are private-chat-only and group/public are permanently denied; `preferred` isolation falls back without bwrap; MCP arguments are not covered by `restrict_to_workspace`; `edit_file`/`append_file` are in-process tools; OAuth credentials are not migrated and Copilot/Matrix channels are no longer registered; the `/cron` page lists persisted jobs but not per-turn execution history; an old cron target whose OpenID was already lowercased cannot recover its case; WeCom native voice messages need MP3 → AMR transcoding and are not converted; Telegram rich messages fall back to standard messages when unsupported; Bot API 10.2–10.5 features such as ephemeral messages, widgets, TON, and `setMySettings` are not enabled; `question` pending answers expire after 15 minutes and do not auto-resume; `todo` is in-memory and restart-scoped; stickers are ordinary images without native sticker APIs; Sogou and Bing Image Search are not used; reference-audio voice cloning inside PicoClaw (Voice Studio clones are created in its console and referenced by voice ID), Qwen3-TTS, Qwen inline voice design, automatic voice for every reply, long-audio splitting, the full persistent MemoryUseManifest, temporary no-memory sessions, and event-time extraction beyond the deterministic parser are not wired. Opt-in capabilities are off by default and keep explicit boundaries: model extraction sends candidates to review when `review_required` is set and only writes `profile`/`episodic` layers; semantic retrieval sends memory text to the configured embeddings provider and scans stored whole-entry and chunk vectors (negligible at ten-thousand scale, but evaluate host memory at hundred-thousand scale); proactive outreach shares one per-day cap and topic cooldown, skips group/public chats, and never turns a due date into a breach verdict; a memory domain without its own active persona falls back to the `legacy_unassigned` global default, while a routed but unregistered domain stays isolated. The 0.9.20 QQ transport (GoQQBot) was verified on 2026-12-07: a 10-hour post-deploy window showed zero `4004`/`9005` errors (pre-deploy 12-06: 19× 4004 and 42× 9005) while QQ API connections stayed established.

### Memory that lasts

- **SQLite memory store** at `workspace/memory/memory.db`, with exact and near-duplicate detection, conflict superseding, and an evidence chain for every write.
- **Layered memory**: user profile, relationship state (names, stage, anniversaries, boundaries), episodic events, procedural knowledge, and versioned personas.
- **Real vs. fictional isolation**: role-play and story settings are stored separately and are never mixed into the user's real profile. A write firewall keeps dialogue and setting documents out of `real/profile`.
- **Human review queue**: uncertain memories wait in `pending_review` and are not injected until approved.
- **Governance loop**: `inspect / confirm / correct / archive / restore / forget`. Content changes create a new version, pinned core memories refuse silent overwrites, and forgetting also removes the relationship-state copies (nicknames, birthdays) that feed the prompt block.
- **Forget ledger**: `forget` journals the obligation to an independent `forget-ledger.db` before touching the database. Restoring an older backup does not resurrect forgotten content; `replay-forget` now follows manifest entry IDs plus permission domains instead of a database-wide hash scan. A missing or damaged ledger keeps reads available but fails `forget` closed, and migration/repair backups include both the database and the ledger. `memory forget-audit` reports historical operations without deleting anything.
- **Permission domains and chat kinds**: entries carry a `domain_id`; dedupe, auto-replace and capsule reads never merge different domains. Group/public chats only see audience `""`/`all` in prompts and the `memory` tool, even on channels that are otherwise private.
- **Governed model tools**: models keep a controlled allowlist (`add / search / inspect / non-core correct / legacy capsule / forget preview`) governed by `MemoryService`. Confirmation, archive/restore, relationship updates and any force/pinned/boundary change are owner-only. Passwords, verification codes, API keys and private keys are rejected at `Store.Add`, not at one caller.
- **Evidence-bound summaries**: manual topic/stage clusters, one claim per source, a generation + membership check before publishing, and invalidate-on-change. Summaries are revocable views, never authoritative facts.
- **Time semantics**: today/yesterday/last week/last summer are parsed deterministically into `date / range / approximate / planned`; approximate phrases never get a fabricated day.
- **Hybrid retrieval**: anchor (facet/predicate/title), FTS5, LIKE, temporal overlap, and one-hop relation expansion. Visibility is applied in SQL before `LIMIT`, including the FTS and LIKE channels, so an invisible row cannot starve a visible one.
- **Scene capsules**: `load_capsule` returns the T0 writing rules in one call (full or compact); capsules use the real request channel and return empty for public/group chats.
- **Real budget accounting**: fixed, boundary and retrieval blocks are counted separately, and `memory audit` prints the measured tokens.
- **Schema v4 migration**: one explicit segment from v3 to v4 with `VACUUM INTO` snapshots of both the database and the ledger. Databases older than v3 must be upgraded with 0.6.x first; see [Memory schema v4](docs/reference/memory-schema-v4.md).
- **Egress gate**: when `memory.allowed_chat_recipients` is non-empty, every actual provider call that can carry memory or session-derived content — primary, fallback, retry, streaming, `/btw`, subagent loops and background summaries — must match the list or return the non-retryable `memory egress denied`. A policy denial stops the chain instead of silently switching providers.
- **Cross-store forget cleanup**: JSONL and Seahorse both verify complete source roots before deletion; duplicate messages, tool-call text and summaries derived from a forgotten message are covered. Unverifiable fragments remain `unavailable/partial` rather than being guessed.
- **Channel visibility (opt-out)**: private memories are visible in every channel by default; exclude the ones you do not want in the settings page (checkboxes, all checked by default). Group/public chats never see them in prompts or tools.

### A dashboard for the relationship

The launcher includes a dedicated **Memory** page at `/memory`:

- Overview of entry counts, database size, relationship state, and pending reviews.
- Database maintenance → Migration: schema version, empty predicates, relationship count, FTS rows and tokenizer, one-click backup and upgrade.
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

## Migrating to 0.9.35

0.7 keeps `workspace/memory/memory.db` as the source of truth and upgrades it from schema v3 to v4 in one segment. **0.7.2 and later never migrate on startup**: an existing v3 database opens in fail-closed mode (`schema migration required` on reads/writes) until you run `picoclaw memory migrate` or use `/memory` → “Database maintenance → Migration”. Databases older than v3 are rejected: open them once with a 0.6.x build to reach v3 first. See [Memory schema v4](docs/reference/memory-schema-v4.md) for the full matrix.

1. **Stop the services**

   ```bash
   systemctl --user stop picoclaw picoclaw-launcher
   ```

2. **Back up the workspace**

   ```bash
   cp -a ~/.picoclaw/workspace ~/.picoclaw/workspace.backup-$(date +%F)
   ```

3. **Start 0.9.35 and open the migration page**

   Memory reads and writes stay disabled until the explicit migration runs. Open `http://localhost:18800/memory` → “Database maintenance → Migration” and run it.

   ```bash
   systemctl --user start picoclaw picoclaw-launcher
   ```

   Open `http://localhost:18800/memory` → “Database maintenance → Migration” and run the migration. The CLI equivalent is:

   ```bash
   picoclaw memory migrate
   ```

   0.9.35 keeps the main schema at v4: an existing v4 database that predates `personas.domain_id` opens fail-closed until the explicit migration adds the required column; a current v4 database opens normally. The same migration also creates the optional `entry_embeddings` and `entry_embedding_chunks` tables used by semantic retrieval (the migration page and the memory settings page both show when they are pending; the settings page also provides the manual **Create index** backfill). The migration is idempotent and backs up first. It adds the v4 governance columns and tables, rebuilds `sources` field by field, creates the isolated `legacy_unassigned` domain, replaces the exact-fingerprint index with a per-domain one, rebuilds FTS when missing, and writes rotated `memory/backups/memory.db.bak-*` and `forget-ledger.db.bak-*` snapshots (the newest two of each are kept). The removed v1/v2/v3 repairs are not replayed.

4. **Verify**

   ```bash
   sqlite3 ~/.picoclaw/workspace/memory/memory.db "PRAGMA integrity_check;"
   ```

   Also check the entry counts and that a public channel cannot see a `fictional/private` persona.

5. **0.3.x workspaces only**

   Run `picoclaw memory import --from ~/.picoclaw/workspace` once before or after the upgrade. The old `MEMORY.md` is never read at runtime.

Notes:

- The v0.4.6 tag remains available; install 0.9.35 to get schema v4, the governed memory system plus the opt-in extraction/outreach/semantic-routing capabilities, evidence-gated retrieval with chunk snippets and temporal quantity matching, chunked semantic retrieval with BM25 query routing and score floors, the dashboard Max Parallel Turns setting and manual semantic index backfill, companion mood/stage/milestones, the Zhihu on-site search/hotlist/Zhida/knowledge-base/PDF-PPT tools, per-tool private/group switches, the Voice Studio third voice provider, the one-time repair wizard, the Launcher migration page, private-only script execution with permanent group/public denial, strict exec isolation, workspace-wide file management with `workspace/memory` protection, direct SQLite maintenance, `run_program`, Zhihu global search, QQ group routing fixes, the scheduled-task dashboard, Telegram native MP3 voice notes, WeCom media fallback, optional rich messages, the persistent web stop button, and the multi-provider voice pipeline.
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
- [Project poster](docs/assets/picoclaw-poster.png)
- [Long-term memory](docs/guides/memory.md) · [中文](docs/guides/memory.zh.md)
- [Migrating to 0.7.x / memory schema v4](docs/reference/memory-schema-v4.md)
- [Historical 0.5.x migration](docs/migration/0.5.10.md)
- [Changelog](CHANGELOG.md)
- [Configuration](docs/guides/configuration.md)
- [Routing and sessions](docs/guides/routing-guide.md)
- [Session system](docs/architecture/session-system.md)
- [Agent evolution](docs/architecture/agent-self-evolution.md)
- [Documentation index](docs/README.md)

---

## About this repository

This repository maintains PicoClaw 0.9.35 with the SQLite memory V4 system (permission domains, independent forget ledger and receipt backends, recovery readiness gate, one-time repair wizard, evidence-bound summaries, owner-only governance, evidence-root cleanup across JSONL and Seahorse, full send-point egress, hybrid retrieval with whole-entry/chunk vectors, MMR and scene capsules), opt-in companion mood/relationship-stage/milestone state, QQ group/C2C capabilities with bare `group_openid` routing and `allowed_groups`, private-chat-only exec with strict isolation, workspace-wide file management and `workspace/memory` deletion protection, structured `run_program`, a `/cron` scheduled-task dashboard, intent-based multi-provider voice synthesis with per-channel authorization, including the Voice Studio (Aliyun LingQue) provider with platform and cloned voice IDs, Telegram native MP3 voice notes, optional Telegram rich messages, workspace tools for image search/download and structured questions, unified Tavily/SerpAPI/Zhihu search providers plus Zhihu site search/hotlist/Zhida/knowledge-base/PDF-PPT tools sharing one Access Secret, per-tool private/group switches, a stability-fixed Web console with a persistent stop-generation button, dashboard Max Parallel Turns (1–8) and manual semantic index backfill, opt-in model-based extraction, proactive outreach, semantic retrieval (prompt + `memory` tool), per-channel/per-domain routing with per-domain personas, a GoQQBot-based QQ transport with built-in token refresh and reconnect, a dashboard-wide agent temperature setting, `memory` search `limit` support, and OpenCode Go session-header support. Release binaries are published from this repository.

## License

MIT. See [LICENSE](LICENSE).
