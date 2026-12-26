---
id: memory
title: Long-term memory
sidebar_label: Overview
slug: /memory
---

# Long-term memory

PicoClaw keeps long-term facts in a local SQLite database instead of a free-form
`MEMORY.md`. The database is the only runtime source. `MEMORY.md` is an optional,
regenerable export produced by `picoclaw memory render`; PicoClaw never reads it at
runtime, including when `memory.enabled` is `false`.

The current schema is **v4**. Schema v4 is unchanged from 0.7.25 through 1.3.5; those
releases only add tables to the independent forget ledger. In 1.3.5, memory adds
`/incognito` ephemeral no-memory sessions, persistent `MemoryUseManifest` dependencies,
LLM and deterministic event-time extraction, B-stage topic suggestions and timeline views,
communication preference proposals, zero-migration multi-domain relationship state/capsules,
and enforced `summary_enabled` / `allow_tool_forwarding` guards.

## Directory layout

```text
workspace/
├── memory/
│   ├── memory.db          # SQLite database (WAL)
│   ├── forget-ledger.db   # independent forget ledger (HMAC identity)
│   ├── backups/           # VACUUM INTO snapshots (database + ledger)
│   ├── MEMORY.md          # optional export, never read at runtime
│   └── import-report.md   # one-shot legacy import report
└── sessions/              # append-only JSONL session history
```

For a portable workspace:

- `agents.defaults.workspace` may be relative (`"workspace"`). It is resolved against
  `PICOCLAW_HOME`, not against the repository or the config file directory.
- Stop the process and keep `memory.db` and `forget-ledger.db` together. Restoring an
  older database with an older ledger can resurrect forgotten content.
- The workspace itself contains no machine-specific absolute paths.

## Configuration

```json
{
  "memory": {
    "enabled": true,
    "db_path": "memory/memory.db",
    "budget_tokens": 1200,
    "auto_extract": true,
    "private_channel_exclusions": [],
    "inject_fictional": false,
    "review_required": true,
    "boundary_proposal_channels": ["pico"],
    "episodic_retention_days": 365,
    "semantic_retrieval_enabled": false,
    "embedding_model": "",
    "semantic_min_similarity": 0.50,
    "retrieval_min_score": 0.12
  }
}
```

The `memory` block is optional. Config files written before 0.4.0 load with safe
defaults.

| Field | Default | Meaning |
| --- | --- | --- |
| `enabled` | `true` | Disables long-term memory injection and writes when `false`. There is no Markdown fallback. |
| `db_path` | `memory/memory.db` | Database path, relative to the workspace unless absolute. |
| `budget_tokens` | `1200` | Total injection budget. The fixed block normally receives 50%; base content is capped at 70% of that fixed block. The first core boundary may overflow the fixed allocation. |
| `auto_extract` | `true` | Runs rule-based extraction after a turn. Group and public chats are skipped. |
| `review_required` | `true` | Uncertain memories wait in `pending_review` and are not injected until approved. |
| `boundary_proposal_channels` | `["pico"]` | Pico-type web chat instances that may create model boundary proposals. Explicit `[]` disables; IM channel types are ignored. Proposals remain pending until the owner approves them in the memory dashboard. |
| `private_channel_exclusions` | `[]` | Every channel reads `audience=private` memories by default; list the channels to opt out. |
| `inject_fictional` | `false` | Whether role-play memories may enter real conversations. |
| `episodic_retention_days` | `365` | Retention for episodic entries. `0` keeps them. |
| `companion_mood_enabled` | `false` | Assistant mood state, event-driven and decayed on read. Private chats only. |
| `companion_mood_half_life_hours` | `12` | Mood decay half-life, 1–72. |
| `relationship_stage_enabled` | `false` | Stage candidates, owner confirmation and proactive gates. |
| `narrative_enabled` | `false` | Relationship milestones in the fixed block (max three, active only). |
| `ledger_path` | `memory/forget-ledger.db` | Independent forget ledger path. |
| `allowed_chat_recipients` | `[]` | When non-empty, every actual provider call must match a listed `provider` or `provider/model`. An empty list is compatibility mode, not strict default-deny. |
| `llm_extraction_enabled` | `false` | Uses the model for extraction with automatic fallback to rules. Model output stays untrusted: layers are whitelisted and review still applies. |
| `extract_model` | `""` | `model_list` name for extraction; empty falls back to the light model and then the primary model. |
| `proactive_recall_enabled` | `false` | Master switch for proactive outreach (due commitments, scheduled candidates, mood checks, silence greetings). Requires the heartbeat service. |
| `proactive_silence_hours` | `72` | Silence threshold for the quiet-outreach greeting. |
| `proactive_daily_limit` | `3` | Per-local-day cap shared by all proactive triggers. |
| `proactive_topic_cooldown_days` | `3` | Per-topic cooldown for proactive outreach. |
| `semantic_retrieval_enabled` | `false` | Enables the optional semantic channel; also needs `embedding_model`. The dashboard **Create index** button runs a manual backfill only when `entry_embeddings` and `entry_embedding_chunks` exist. |
| `embedding_model` | `""` | `model_list` name of an OpenAI-compatible model exposing `/embeddings`. Vectors stay local; text is sent to that provider. |
| `semantic_min_similarity` | `0.50` | Discards semantic candidates below this cosine. Range 0–1; zero keeps the default. |
| `retrieval_min_score` | `0.12` | Drops final results below this score so no-answer queries can return empty. Short keyword queries use a higher internal floor of `0.15`. Range 0–1; zero keeps the default. |
| `domain_routes` | `[]` | Maps `channel` (and optionally one `chat_id`) to a memory domain. Exact matches win; unrouted requests stay in `legacy_unassigned`. Domains are created by the owner via `POST /api/memory/domains`; the model cannot choose a domain. |

The deprecated `private_channels` field is still accepted so old config files load, but
its value is ignored. Use `private_channel_exclusions` instead.

Several V4 policy switches are opt-in and default to off: `sensitivity_capture`,
`summary_enabled`, `llm_extraction_enabled`, `semantic_retrieval_enabled`,
`proactive_recall_enabled`, `allow_tool_forwarding`. A missing field keeps the safe
default; an old config never silently enables external processing. Rule extraction and
local summarization remain the defaults; model-based extraction, embeddings and
proactive outreach are implemented but opt-in and disabled unless explicitly enabled.

## Memory model

| Field | Values | Meaning |
| --- | --- | --- |
| `realm` | `real` / `fictional` / `work` / `unknown` | real user facts / role-play / procedures / pending classification |
| `layer` | `persona` / `profile` / `relationship` / `episodic` / `procedural` / `boundary` | character / profile / relationship / event / procedure / boundary |
| `status` | `active` / `pending_review` / `superseded` / `archived` | lifecycle |

`relationship_state` stores names, stage, intimacy, anniversaries and boundaries as
versioned current values. `personas` stores versioned character definitions. A
`predicate` uses a controlled vocabulary and `facet` distinguishes different sides of
the same predicate; only scalar profile facts or an explicit `supersedes_id`
automatically replace old values.

Schema v4 adds ownership domains, actor bindings, processing grants, origin events,
summary evidence, commitments, recalls, durable jobs and change plans. Every entry
carries a `domain_id`; dedupe, near-duplicate merging and scalar replacement never
cross domains.

## Automatic extraction

After a turn, only explicit user statements are considered: `记住` / `记一下` /
`别忘了` at the start of a sentence, preferred names, preferences and allergies,
birthdays and anniversaries, and dated events. Ordinary chat, role-play keywords
(`设定` / `扮演` / `剧情` / `人设` / `世界观` / `虚构` / `故事线`) and assistant replies
are never auto-saved.

A write firewall runs before those branches:

- Dialogue or setting documents (quotes or `【...】` covering a meaningful share of the
  text) are skipped entirely.
- `记住` only counts at the beginning of a sentence, so role-play text does not become
  a profile fact.
- Name extraction ignores quotes and interrogatives such as 「你叫我什么？」.
- Emotional one-liners (`今天好累`, `抱抱`, `想你了`) only update `current_mood` with a
  24-hour TTL; they do not create entries.

With `auto_extract` enabled, the turn end enqueues a durable extraction job in
`memory_jobs`. Its payload stores only the session, origin event and a keyed digest of
the source text, never the chat body. A worker reloads the persisted session, verifies
the digest and writes a text-free governance receipt on success. Invalid permanent
input becomes `blocked`; transient failures retry with backoff. Jobs left by a process
exit remain available to a later worker.

## Deduplication and conflicts

Writes are processed in order:

1. Normalize and check the SHA-256 exact hash.
2. Fold known templates (for example repeated legacy extraction prompts).
3. Merge near-duplicates using Chinese bigram Jaccard ≥ 0.75 or SimHash Hamming
   distance ≤ 3.
4. Supersede conflicting values with the same `realm + subject + predicate`.
5. Send `unknown` entries to review.

All of these operate inside one ownership domain. The unique index is
`(domain_id, content_hash) WHERE status = 'active'`.

## Search and visibility

The `memory` tool's search covers all layers by default and supports `realm`, `layer`,
`predicate`, `facet` and `status` filters. It uses the real request channel and the
same visibility rules as prompt injection:

- Private memories are visible in every channel that is not excluded through
  `private_channel_exclusions`, and never in group or public chats.
- Group and public chats accept only `realm=real`. An explicit `fictional` or `work`
  request returns `ErrRealmNotAllowed`; the low-level Store enforces the same
  intersection in SQL.
- Status, domain, realm, audience and TTL filters are applied before the candidate
  `LIMIT`, including the FTS and LIKE paths.

Prompt injection uses a narrower retrieval path: active relationship, episodic and
procedural entries, relevance-filtered, with audience, channel and fictional isolation
still applied. At most two relationship entries are injected per turn.

Hybrid retrieval shares one candidate set:

1. **Anchor** — exact or contains match on `facet`, `predicate`, `subject`, or a
   first-line `【...】` title.
2. **FTS5** — phrase match for queries of three or more runes.
3. **LIKE** — one- and two-character Chinese queries, and a recall fallback.
4. **Temporal** — relative-time phrases become an interval that overlaps `event_at`
   or `valid_from` / `valid_to`.
5. **1-Hop** — related, caused, fulfilled and next-scene edges from the top seeds;
   targets are re-checked for status, realm, scope and audience.
6. **Semantic** (optional) — query and entries are embedded with `embedding_model`
   and recalled by cosine similarity (top-20), then merged into the same dedupe set
   and layer quotas. When the optional chunk table is populated, an entry's score is
   the best matching chunk, not an average of the whole document; whole-entry vectors
   are only a recall fallback for entries without chunks and receive a lower weight.
   Candidates below `semantic_min_similarity` are discarded and final results below
   `retrieval_min_score` are dropped. Permission filters run in SQL together with the
   vector query; only vectors matching the entry's current `content_hash` participate,
   and vectors for other models stay isolated. Query vectors use an LRU cache (128
   entries, 10-minute TTL); any failure falls back to the lexical channels. Both prompt
   retrieval and the `memory` tool search supply the query vector and share one LRU
   cache; any tool-path failure falls back to the lexical/temporal channels. MMR and
   realm/profile quotas reduce duplicate variants and short-profile flooding. A matched
   chunk is returned as a snippet with its entry ID; prompt injection labels it
   `layer/realm/chunk` instead of dumping the full long entry.

Quantity/duration questions (`几天`, `多少天`, `多久`, `多长时间`) use a temporal
profile: an entry that states an explicit duration such as `7天` gains direct evidence
and outranks one that only mentions the general topic.

The semantic channel needs the optional `entry_embeddings` and
`entry_embedding_chunks` tables. Fresh databases create both automatically; older v4
databases need an explicit `picoclaw memory migrate` (idempotent, backup first). Until
then the switch has no effect and the other channels are unchanged. Entries without
chunk rows keep using their whole-entry vector during the gradual backfill. Forget
removes vectors in the same transaction through delete triggers. The dashboard
migration page reports pending add-ons via `optional_migrations`; optional migrations
never block startup. The settings tab's "Semantic retrieval" block shows the pending
hint and a "Run migration" button inline, and **Create index** reports
`chunks_processed`/`chunks_remaining`.

The fixed block (base content plus boundary) normally receives 50% of the total
budget, and base content is capped at 70% of that fixed block. Boundaries participate
in the fixed-block budget, but the first core rule is always kept even if it alone
overflows; in that case the fixed block can exceed its allocation and retrieval gets
zero budget. Cuts and overflow are exposed through `FixedUsage.BoundaryCut`,
`OverflowTokens` and `CoreOverflow`.

## Proactive outreach

Proactive outreach is off by default and requires both `proactive_recall_enabled` and
the heartbeat service. Each heartbeat evaluates triggers in priority order and injects
at most one candidate per round:

1. a confirmed commitment whose due date passed;
2. a scheduled recall candidate (`scheduled_at` due);
3. a mood check noted by LLM extraction (`mood_concern=low/high`);
4. the silence greeting (`proactive_silence_hours`).

All triggers share the per-day cap and per-topic cooldown. Group and public chats are
skipped entirely. Decisions are recorded in `memory_recalls` (candidate → prepared →
sent / cancelled / delivery_unknown / failed), so restarts cannot double-send and
timeouts never look like success. A due commitment only produces a reminder
candidate; it is never framed as a broken promise.

## Companion state (off by default)

Three opt-in capabilities are off by default. When disabled, no derived state is written and the fixed prompt block is unchanged.

| Setting | Default | Purpose |
|---|---|---|
| `companion_mood_enabled` | `false` | Assistant-side mood driven by relationship events and time decay |
| `companion_mood_half_life_hours` | `12` | Mood decay half-life, range 1–72 |
| `relationship_stage_enabled` | `false` | Relationship stage, evidence evaluation and proactive gates |
| `narrative_enabled` | `false` | Relationship milestones |

- Mood lives in the internal `relationship_state` key `ai_mood`; it stores valence, energy, a reason code and a baseline time, never message text. Reads apply half-life decay; there is no background decay task.
- Only private chats receive one mood line plus a tone hint. The prompt forbids mentioning the state or using it to demand a reply. Group/public chats never receive it. Mood never triggers voice; it only shapes the `style` description when the user explicitly asks for voice.
- Relationship stages are `acquaintance`, `familiar`, `close`, `dependent_risk` (protective mode). The system only writes a candidate; the owner confirms it in the dashboard. Gates only tighten proactive caps, silence thresholds and cooldowns.
- `dependent_risk` is a protective state, not higher intimacy: fewer proactive messages, no possessive wording, promotion of real-world support. Self-harm/crisis expressions never enter this state machine.
- Milestones reuse `entries` (`layer=episodic`, `facet=关系里程碑`, `attributes.milestone_kind`). Model/rule candidates stay pending until owner review; only active rows enter the fixed block, up to three and within a 60-token reserve.
- Settings page exposes the four settings; the relationship page shows stage/candidate/evidence/mood and supports confirm, reject, exit protective mode, re-evaluate and clear state. New endpoints: `POST /api/memory/relationship/stage`, `DELETE /api/memory/relationship`.
- `relationship_state` keeps a global `key` primary key in schema v4, so only the single `legacy_unassigned` domain is supported. With `domain_routes` enabled, companion state still writes to legacy and is not visible in other domains.

## Memory domains

Entries and personas are isolated by `domain_id`; relationship state currently supports only the single `legacy_unassigned` domain. `domain_routes` resolves one domain per inbound request from its channel/chat, and the same domain is used for auto-extraction, the `memory` tool, fixed and query-relevant retrieval and proactive outreach. Without routes everything stays in the isolated `legacy_unassigned` partition, so old configs behave exactly as before.

- Domain creation is an owner action (`POST /api/memory/domains` or the dashboard); the model can never supply or choose a domain.
- Personas are per-domain (`personas.domain_id`, 0.9.16): the fixed block prefers the
  domain's active persona and falls back to the `legacy_unassigned` global default.
- Group/public extraction skips and audience rules are unchanged by routing.

## Review and governance

- The human review queue is `/memory` → Review. Uncertain memories wait in
  `pending_review` and are not injected.
- Governance actions are `inspect`, `confirm`, `correct`, `archive`, `restore` and
  `forget`. A content change creates a new version and keeps the old evidence.
- Models keep a controlled allowlist: `add`, `search`, `inspect`, non-core `correct`,
  legacy capsule and `forget` preview. Confirmation, archive/restore, relationship
  updates and every force or pinned change are owner-only. Boundary changes are the
  exception: from an allowed Pico-type web chat in `boundary_proposal_channels`, a
  model may create a pending `boundary_add` / `boundary_correct` plan. The plan
  does not affect live memory or prompts until an authenticated owner approves it in
  the memory dashboard; IM channels cannot create proposals and models, IM and CLI
  cannot approve them.
- Passwords, verification codes, API keys, private keys and common credential formats
  are rejected at `Store.Add`, not at one caller.
- Every owner write records the host actor, request ID, reason code and policy
  revision. Model-supplied `force` or `confirmed` flags do not grant approval.

## Backup and restore

The memory settings page supports two archive scopes:

- **Memory backup**: `memory/backups/memory-backup-<timestamp>.tar.gz` contains `memory.db`, `forget-ledger.db` and a manifest. The WAL is checkpointed, both databases are snapshotted with `VACUUM INTO` under a shared write barrier, and the manifest records a pairing proof (`pairing_version: 1`, memory revision, ledger UUID/key ID/watermark/obligation counts and digest) plus checksums. Archives are verified by reading them back, and only `memory.backup_retention` files are kept (default 2).
- **Full migration**: `PICOCLAW_HOME/backups/full-backup-<timestamp>.tar.gz` contains `config.json`, `.security.yml`, launcher auth, model catalogs, home state/skills and the workspace (sessions, personality files, cron and consistent SQLite snapshots). The manifest also carries the memory pairing proof, and archive extraction enforces bounded entry/byte/path limits and two-way manifest consistency. Logs, caches, media, `runtime-user-env`, `.git`, `node_modules` and nested memory backups are excluded. The archive contains plaintext secrets and is not encrypted. Full migration requires `memory.db_path` to resolve inside the workspace; move an external database under the workspace or use a memory-only backup.

Restore is queued and applied at startup. A memory restore can be applied by the launcher or gateway before opening the store; a full restore is applied by the launcher before loading configuration and requires a complete PicoClaw restart. Full restores can also be applied from the CLI after stopping all processes. Current files move to `backups/pre-*-restore-*` with a rollback manifest recording each original and rollback path; failed installs, migrations or structural validation restore the exact originals.

Regular restores never bypass ledger verification. Before moving any file, the archive ledger is compared with the active ledger: UUID and key ID must match, every active obligation must exist in the archive with the same identity and an equal-or-newer state, and missing, corrupt or unreadable active ledgers, stale watermarks or missing/downgraded obligations are refused. A different ledger identity is allowed only into a truly uninitialized installation (no entries, memory operations or ledger obligations, and no conflicting active ledger). A full restore resolves the archive ledger from the archive's own config and validates identity/obligations before replacing files. After install, v4 structural validation must pass (required tables/columns/indexes, default domain and ledger identity); structural failures roll back. A structurally valid archive with pending cleanup/intents still applies but reports `health.ready=false` and keeps the recovery gate closed.

Regular dashboard/CLI restores never accept unverifiable ledgers. The library-level disaster replacement paths require an exact owner confirmation phrase — `REPLACE-UNVERIFIED-MEMORY-LEDGER` for a memory database/ledger pair and `REPLACE-UNVERIFIED-FULL-INSTALL` for a full installation — still verify the archive itself and isolate the old files in the pre-restore rollback directory. These disaster entry points are not exposed by the dashboard or CLI in this build.

`memory.backup_auto_enabled` and `memory.backup_interval_hours` enable automatic memory-only backups (off by default). Pending restores can be cancelled, and the dashboard shows the last restore plus post-restore health (schema, ledger, pending intents and cleanup). A cross-process lock serializes backup and restore operations (including moving the installation), and gateway/resource leases are coordinated through the shared lock directory.

CLI: `picoclaw memory backup [--full]`, `list-backups [--full]`, `restore --archive NAME [--full] [--migrate] [--yes] [--apply]`, and `cancel-restore [--full]`.

## Dashboard

Open `/memory` in the launcher:

- **Overview** — entry counts, database size, relationship state and pending reviews.
- **Database maintenance** — one entry for migration, repair and the one-time upgrade
  wizard. Migration shows the schema version, pending objects, relationship count, FTS
  rows, tokenizer and one-click backup/migration; repair provides preview and bulk
  reclassification; the wizard previews the 0.7.26 recovery steps.
- **Memory library** — server-side pagination, search, filters, edit, archive and
  restore.
- **Review** — confirm real, mark fictional, mark work, ignore.
- **Relationship and persona** — names, stage, anniversaries, boundaries and persona
  versions.
- **Settings** — budget, auto-extraction, private channel exclusions and retention.

## CLI

```bash
picoclaw memory migrate
picoclaw memory repair --dry-run
picoclaw memory inspect <id>
picoclaw memory rebuild-fts
picoclaw memory forget <id> --yes --expected-revision <r>
picoclaw memory forget-audit --limit 1000
picoclaw memory replay-forget [--yes]
picoclaw memory cleanup
picoclaw memory requeue-job <job-id> --yes
picoclaw memory recovery-status
picoclaw memory ledger-verify --backup <ledger snapshot>
picoclaw memory capsule --preset t0_compact
picoclaw memory import --from /path/to/old-workspace
picoclaw memory audit
picoclaw memory stats
picoclaw memory compact --retention-days 365
picoclaw memory export --out memories.jsonl
picoclaw memory render
```

`memory forget` without `--yes` is a dry run. `memory replay-forget` is also dry-run by
default. `memory import` is the only command that reads a legacy `MEMORY.md`, and it is
CLI-only; HTTP `POST /api/memory/import` returns `410`.

See [Schema v4 and migration](./memory-schema-v4.md) and
[Memory operations](./memory-operations.md) for the full procedures.

## Explicit boundaries

This build does not wire the full persistent `MemoryUseManifest`, temporary
no-memory sessions, or event-time extraction beyond the deterministic relative-time
parser. MMR and chunked retrieval are wired. Model-based
extraction, embeddings/vector retrieval, proactive outreach and domain routing
(including per-domain personas) are implemented but opt-in and off by default;
presence of a field is not proof that the capability is enabled. Semantic retrieval
scans whole-entry and chunk vectors once enabled: negligible at ten-thousand scale, but
evaluate host memory at hundred-thousand scale.

Long-term memory is not a security boundary by itself: a process with the same UID and
filesystem access can bypass the application layer. Use host isolation and trusted
approval separately from prompt-level controls.
