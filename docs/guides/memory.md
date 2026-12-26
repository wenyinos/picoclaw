# Long-term memory (SQLite)

PicoClaw stores long-term memory in SQLite instead of a free-form `MEMORY.md`. The database is the only runtime source. `MEMORY.md` is an optional, regenerable export: PicoClaw never reads it at runtime, including when `memory.enabled` is `false`.

## Portability

- The workspace contains no machine-specific absolute paths.
- `agents.defaults.workspace` may be relative (`"workspace"`); it is resolved against `PICOCLAW_HOME`.
- Stop the process and checkpoint the WAL before copying. Keep `memory/memory.db` and `memory/forget-ledger.db` together; they must be restored as a pair.
- After copying, run `chown -R <user>:<group> workspace` for the service account.

## Directory layout

```text
workspace/
├── memory/
│   ├── memory.db          # SQLite database (WAL)
│   ├── forget-ledger.db   # independent forget ledger (HMAC identity)
│   ├── backups/           # VACUUM INTO snapshots and memory-backup-*.tar.gz archives
│   ├── MEMORY.md          # optional export (never read at runtime)
│   └── import-report.md   # one-shot import report
└── sessions/              # raw session history, unchanged
```

## Configuration

```json
"memory": {
  "enabled": true,
  "db_path": "memory/memory.db",
  "budget_tokens": 1200,
  "auto_extract": true,
  "extract_model": "",
  "private_channel_exclusions": [],
  "inject_fictional": false,
  "review_required": true,
  "boundary_proposal_channels": ["pico"],
  "episodic_retention_days": 365,
  "proactive_recall_enabled": false,
  "proactive_silence_hours": 72,
  "proactive_daily_limit": 3,
  "proactive_topic_cooldown_days": 3,
  "semantic_retrieval_enabled": false,
  "embedding_model": "",
  "semantic_min_similarity": 0.50,
  "retrieval_min_score": 0.12,
  "companion_mood_enabled": false,
  "companion_mood_half_life_hours": 12,
  "relationship_stage_enabled": false,
  "narrative_enabled": false,
  "backup_retention": 2,
  "backup_auto_enabled": false,
  "backup_interval_hours": 24,
  "domain_routes": [
    { "channel": "telegram", "chat_id": "42", "domain_id": "dom_lover" },
    { "channel": "qq", "domain_id": "dom_friends" }
  ]
}
```

- `enabled`: disables long-term memory entirely when `false`; there is no Markdown fallback.
- `budget_tokens`: total injection budget for fixed and retrieved blocks. The fixed block (persona/relationship/profile/boundary) first takes 50% of the total budget, and base content is capped at 70% of that fixed block. `boundary` participates in the fixed-block budget, but at least the first core rule is kept even when it alone exceeds the cap; overflow is reported through `FixedUsage.CoreOverflow/OverflowTokens`. Boundaries still obey audience, channel-visibility, and fictional filtering.
- `auto_extract`: run extraction after each turn. Group/public chats are skipped: shared conversation never enters the personal profile.
- `llm_extraction_enabled` (off by default): use the model for extraction with automatic fallback to rule extraction on failure. `extract_model` names a `model_list` entry; when empty it falls back to the light model (`routing.light_model`) and then the primary model. Model output is untrusted: `layer` is limited to `profile`/`episodic`, numbers are clamped to `[0,1]`, and with `review_required` every candidate waits for review. The prompt version is recorded in `sources.prompt_version` (`extraction_prompt_v1`) and the model in `sources.extraction_model`.
- `review_required`: uncertain memories enter `pending_review` and are not injected.
- `boundary_proposal_channels`: web chat channel names (Pico-type instances only) that may create model boundary proposals. Defaults to `["pico"]` when the field is absent; an explicit empty list disables the path. IM channel types are ignored even when their instance name is listed. Proposals remain pending and do not enter prompts until approved in the memory dashboard.
- `private_channel_exclusions` (0.7.3): every channel reads `audience=private` memories by default; add the channels you want to opt out. The settings page renders this as checkboxes, checked by default. The old `private_channels` field is no longer read. Group/public chats stay invisible regardless of this setting; since 0.7.10 the prompt and tool paths enforce this as well.
- `inject_fictional`: whether role-play memories may enter real conversations (off by default).
- `allowed_chat_recipients`: when non-empty, every actual provider call (primary, fallback, retry, streaming) must match a listed `provider` or `provider/model`; otherwise it returns the non-retryable `memory egress denied`. An empty list is compatibility mode, not strict default-deny.
- `proactive_recall_enabled`: master switch for proactive outreach, **off by default**. Requires the heartbeat service to be enabled; when off, silence time is not read and no candidates are created.
- `proactive_silence_hours`: silence threshold in hours, default 72. One silence greeting candidate is produced only when the last real user message is older than this; internal channels and the CLI do not count as activity.
- `proactive_daily_limit` / `proactive_topic_cooldown_days`: per-day proactive message cap (default 3) and per-topic cooldown (default 3 days). A silence greeting is naturally limited to one per channel per day; these limits apply to later triggers (commitment due, mood check).
- `domain_routes`: maps a channel (or one specific `channel` + `chat_id`) to a memory domain. An exact channel+chat_id route wins over a channel-wide route; unmatched requests stay in the isolated `legacy_unassigned` domain. Domains must be created first via the dashboard or `POST /api/memory/domains` (owner action); the model can never supply or choose a domain.
- `semantic_retrieval_enabled` (off by default): enables the semantic channel. It also needs `embedding_model` — a `model_list` name of an OpenAI-compatible model that exposes `/embeddings`. Query vectors use an LRU cache (128 entries, 10-minute TTL); failures fall back to the four lexical/temporal channels. Entry vectors are backfilled by a background worker every 5 minutes in small batches. The dashboard **Create index** button runs a full manual backfill; it refuses to run and asks for a migration first when `entry_embeddings` or `entry_embedding_chunks` is missing. Text is sent to that model's provider (an external API means memory text egress); vectors stay in the local main database.
- `semantic_min_similarity` (default `0.50`): semantic candidates whose cosine is below this floor are discarded. Range 0–1; zero keeps the built-in default.
- `retrieval_min_score` (default `0.12`): final candidates below this score are dropped, so a query with no real answer can return an empty result instead of a fabricated top-k. Short keyword queries use a higher internal floor (`0.15`). Range 0–1; zero keeps the built-in default.
- Long entries are indexed as chunks in the optional `entry_embedding_chunks` table. Each chunk is roughly 400–800 runes (max 600, short sections merged, up to 32 chunks per entry) and carries the first-line title. Retrieval uses the best matching chunk per entry; entries without chunks keep using their whole-entry vector until backfill catches up. A matched chunk is returned as a snippet (with its entry ID) by the `memory` tool; prompt injection labels it `layer/realm/chunk`, so a long entry is not dumped in full.
- Keyword queries (≤6 runes) are lexical-first: FTS/BM25 and anchors dominate, and the semantic channel gets a small weight. Long/question queries are semantic-first. A short query with no lexical hit may use semantic fallback only above a high floor, which preserves metaphor queries without flooding results with short generic profile facts. Quantity/duration queries such as `几天`, `多少天`, `多久`, or `多长时间` use a temporal profile: explicit durations (for example `7天`) count as direct evidence, so an entry that states the duration outranks one that only mentions the general topic.
- After ranking, MMR (λ=0.75) reduces near-duplicate variants; `memory` tool searches (`AllLayers`) keep at most two profile rows, and `inject_fictional=true` interleaves real/work with fictional results instead of mixing them in one unsorted pool.
- `backup_retention` / `backup_auto_enabled` / `backup_interval_hours`: archive retention (1-20, default 2), automatic memory-only backups (off by default), and the interval (1-720 hours, default 24). Automatic backups never create full-installation archives.
- Companion state (0.9.30, all off by default): `companion_mood_enabled` assistant mood, `companion_mood_half_life_hours` half-life (1–72, default 12), `relationship_stage_enabled` stage and gates, `narrative_enabled` relationship milestones. When disabled there is no derived write and no fixed-block injection; see “Companion state” below.

## Memory model

| Field | Values | Meaning |
|---|---|---|
| `realm` | real / fictional / work / unknown | real user facts / role-play / procedures / pending classification |
| `layer` | persona / profile / relationship / episodic / procedural / boundary | character / profile / relationship / event / procedure / boundary |
| `status` | active / pending_review / superseded / archived | lifecycle |

`relationship_state` stores names, stage, intimacy, anniversaries, and boundaries as versioned current values. `personas` stores versioned character definitions. `predicate` uses a controlled vocabulary and `facet` distinguishes different sides of the same predicate; only scalar profile facts or an explicit `supersedes_id` automatically replace old values. `boundary` rules share the fixed-block budget with base content, but base content may use at most 70% so boundaries keep their own allowance; the first core rule is never silently dropped, and any overflow is recorded in `FixedUsage.OverflowTokens` with `CoreOverflow` set.

Schema v3 adds:

| Field | Meaning |
|---|---|
| `event_time_precision` | exact / date / approximate / range / narrative / planned / unknown |
| `event_timezone` / `event_time_source` | IANA zone; user_stated / model_inferred / imported / corrected |
| `valid_from` / `valid_to` | validity interval, so corrected facts keep their history |
| `pinned_core` | protected rules that automatic writes cannot supersede |
| `sources.evidence_text` | the sentence a memory was extracted from |
| `memory_relations` | typed edges (supersedes / contradicts / related_to / caused_by / influenced_by / fulfilled_by / next_scene / part_of) |
| `memory_operations` | governance log; forget entries store a content hash, never text |

## Automatic extraction

After a turn, only explicit user statements are considered: `记住/记一下/别忘了` at the start of a sentence, preferred names, preferences/allergies, birthdays/anniversaries, and dated events. Ordinary chat, role-play keywords (`设定/扮演/剧情/人设/世界观/虚构/故事线`), and assistant replies are never auto-saved.

The write firewall runs before those branches:

- A sentence that looks like dialogue or a setting document (quotes or `【...】` covering a meaningful share of the text) is skipped entirely.
- `记住` only counts at the beginning of a sentence, so “记住，我所有的反抗…” inside role-play does not become a profile fact.
- Name extraction ignores matches inside quotes and interrogatives such as 「你叫我什么？」.
- Emotional one-liners (`今天好累`, `抱抱`, `想你了`) only update `current_mood` with a 24-hour TTL; they do not create entries.

With `auto_extract` enabled, the turn end enqueues a durable `extraction` job in `memory_jobs`. Its payload stores only the session, origin event and a keyed digest of the source text, never the chat body. A worker reloads the persisted session, verifies the digest, and writes a text-free governance receipt on success (including zero candidates). Invalid permanent input becomes blocked; transient failures retry with backoff. Jobs left by a process exit remain available to a later worker.

With `llm_extraction_enabled`, the worker calls the extraction model after the rule guards: bare mood one-liners still only update relationship state, and dialogue/setting documents are still dropped before the model is called. The model returns structured candidates (`text/subject/predicate/facet/layer/importance/confidence`) plus `mood_concern` (used by proactive outreach). Timeouts or parse failures fall back to rule extraction; the governance receipt records `llm_fallback_rules`, and successes record `extraction_completed_llm`. Both paths share the same write governance (deduplication, evidence text, origin events, review status).

## Proactive outreach

Proactive outreach is **off by default**. It requires both `memory.proactive_recall_enabled=true` and the heartbeat service enabled. Each heartbeat evaluates triggers in priority order and injects **at most one candidate per round**:

1. **Due commitment**: a `confirmed` row in `memory_commitments` whose `due_at` has passed and is not fulfilled;
2. **Scheduled candidate**: a `memory_recalls` candidate whose `scheduled_at` is due (anniversaries, etc.);
3. **Mood check-in**: a candidate created when LLM extraction returns `mood_concern=low/high` (once per source message);
4. **Silence greeting**: when the last real inbound message is older than `proactive_silence_hours` (default 72), the model decides whether to send one short greeting or answer `HEARTBEAT_OK`.

- **Rate limits**: all triggers share `proactive_daily_limit` (default 3, local calendar day) and a per-topic cooldown `proactive_topic_cooldown_days` (default 3 days). Silence greetings additionally deduplicate per channel per day.
- **Channel guard**: when the last active conversation is a group/public chat (`group`/`channel`/`room`/`public`, etc.), all triggers are skipped; private proactive content is never downgraded into a shared conversation.
- **Deduplication and state machine**: commitments deduplicate by commitment ID, mood checks by source event. The state machine is candidate → prepared → sent / cancelled / delivery_unknown / failed; timeouts and async deliveries are never counted as success.
- **Delivery**: uses the existing heartbeat message bus and `allowed_chat_recipients` checks; explicit tools such as `send_tts`/`send_image` are not triggered automatically.
- **No breach verdicts**: a due date only produces a reminder candidate and never an accusatory message; commitments are not treated as "broken promises" automatically.
- **Concern split**: `mood_concern=low` produces a gentle check-in; `high` produces a low-pressure "give space" prompt. Neither mentions mood detection or asks for details.

## Companion state (off by default)

0.9.30 adds three opt-in capabilities. All are off by default; when disabled, no derived state is written, no new prompt block is injected, and behaviour matches 0.9.21.

| Setting | Default | Purpose |
|---|---|---|
| `companion_mood_enabled` | `false` | Assistant-side mood driven by relationship events and time decay |
| `companion_mood_half_life_hours` | `12` | Mood decay half-life, range 1–72 |
| `relationship_stage_enabled` | `false` | Relationship stage, evidence evaluation and proactive gates |
| `narrative_enabled` | `false` | Relationship milestones (shared experiences) |

### Assistant mood

- State lives in the internal `relationship_state` key `ai_mood`. It stores `valence`, `energy`, a reason code and the baseline time, never the user's message text.
- Events: good news, cold tone, returning after a long silence, thanks/affection, whether proactive outreach was answered, and stage confirmation. Bare mood lines keep the rule path; role-play/setting text never reaches the model.
- Reads apply half-life decay. There is no background decay task; after a restart, decay continues from the stored baseline.
- Only private chats receive one mood line plus a tone hint. The prompt explicitly says not to mention the state and not to demand a reply or create guilt. Group/public chats never receive it.
- It never triggers voice automatically. When the user explicitly asks for voice, mood may shape the `style`/`voice_request` description for `send_tts`; a provider custom preset ignores it. The global temperature is not changed dynamically.

### Relationship stage and protective mode

- Stages: `acquaintance`, `familiar`, `close`, `dependent_risk` (protective mode).
- **The system only writes candidates.** Evaluation runs on the first private inbound of the day or when the owner opens the relationship page, and writes `relationship_stage_candidate`. The stage itself requires owner confirmation. Confirmation checks the candidate timestamp; a concurrent change returns 409.
- Evidence covers active days, message count, shared-memory depth, milestone count and thanks/mention counters. It only counts `realm=real` private-chat data, never role-play content.
- Gates only tighten: a stage may lower the proactive daily cap, extend the silence threshold and cooldown, but cannot exceed owner settings to become more frequent.
- `dependent_risk` is a protective state, not a higher intimacy level: fewer proactive messages, no possessive/exclusive wording, encouragement of real-world support, and no intimacy escalation. The owner can exit protective mode from the relationship page.
- **Crisis boundary:** self-harm/suicide expressions do not enter the companion state machine and are not treated as dependency signals. Existing sensitivity classification still raises protection; crisis intervention is outside this capability.

### Relationship milestones

- Milestones reuse `entries`: `layer=episodic`, `facet=关系里程碑`, `attributes.milestone_kind`. Controlled kinds are `first_meet`, `first_deep_talk`, `first_help`, `first_conflict_repair`, `anniversary`, `manual`.
- Model/rule-generated milestones are **always pending** until the owner confirms them in review. An owner adding a milestone through `POST /api/memory/entries` gets `milestone_kind=manual` automatically and the row is active.
- The fixed block injects at most three active milestones within a reserve of up to 60 base tokens; pending rows never appear. Forgetting an entry removes it naturally.
- The first version does not auto-detect "first reconciliation after a conflict"; that kind is owner-recorded only.

### Management and limits

- Settings can enable the three capabilities and set the half-life. The relationship page shows the current stage, candidate, evidence and assistant mood, and can confirm/reject/exit protective mode/re-evaluate/clear state.
- New endpoints: `POST /api/memory/relationship/stage` and `DELETE /api/memory/relationship`. Deletion only accepts derived keys (`ai_mood`/`relationship_evidence`/`relationship_stage*`); user fact keys are rejected.
- In schema v4 `relationship_state` has a global `key` primary key. The only supported mode is the single `legacy_unassigned` domain. With `domain_routes` enabled, relationship state/mood/stage still write to legacy and are not visible in other domains. True multi-domain support requires rebuilding the primary key, which is a separate project.

## Multi-domain routing

The store isolates entries and personas by `domain_id`; relationship state currently supports only the single `legacy_unassigned` domain (see the previous section). `domain_routes` adds the request-level route: every inbound message resolves one domain from its channel/chat, and writes (auto-extraction, the `memory` tool), retrieval (fixed and query-relevant blocks) and proactive outreach all use that same domain. Without routes, behaviour is unchanged (`legacy_unassigned`).

- **Domain creation is an owner action**: `POST /api/memory/domains` (or the dashboard "Memory domains" block). If a routed domain does not exist, memory stays isolated under that domain (never a whole-database fallback) and the owner can repair it from the dashboard.
- **Per-domain personas (0.9.16)**: `personas` gains `domain_id`. The fixed block prefers the current domain's active persona and falls back to the `legacy_unassigned` global default when the domain has none. Domains keep independent active personas; activating one does not deactivate another. Group/public extraction skips and audience rules are unchanged by routing.
- **Compatibility**: old `config.json` files need no change; a missing `domain_routes` keeps everyone on legacy, identical to 0.9.6 behaviour.

## Origin events and retraction

Since 0.7.25 both inbound auto-extraction and the `memory` tool write path have the host generate a stable `origin_event_id` (`"oe_" + content hash`), which the model cannot supply or override; source rows point at that event. When the same fact arrives in several messages it merges into one entry but keeps multiple `sources`, each pointing at its own origin event.

`POST /api/memory/origins/{id}/unavailable` (requires `confirm=true`) records a trusted edit or retraction: it marks only that origin event unavailable and re-evaluates support. If other available sources remain, the entry stays `supported`; with none left it becomes `evidence_status=unsupported` and `freshness=stale`. The fact itself is not deleted and is left for owner review.

## Deduplication and conflicts

Writes are processed in order:

1. Normalize and check the SHA256 exact hash.
2. Fold known templates (for example repeated legacy extraction prompts).
3. Merge near-duplicates using Chinese bigram Jaccard ≥ 0.75 or SimHash Hamming distance ≤ 3.
4. Supersede conflicting values with the same `realm+subject+predicate`.
5. Send `unknown` entries to review.

## Search semantics

The `memory` tool's search covers all layers by default and supports `realm` / `layer` / `predicate` / `facet` / `status` filters. Since 0.7 it uses the real request channel and the same visibility rules as injection: private memories are visible in every channel that is not excluded (`private_channel_exclusions`), and never in group/public chats. Group/public chats also accept only `realm=real`: an explicit `fictional/work` request returns `ErrRealmNotAllowed`, and the low-level Store enforces the same intersection with `e.realm='real'` in SQL. Prompt injection uses a narrower retrieval path: active relationship/episodic/procedural only, relevance-filtered, with audience, channel, and fictional isolation still applied. At most two relationship entries are injected per turn so long relationship notes cannot crowd out events and procedures.

Since 0.7.20, models have a controlled allowlist: `add / search / inspect / non-core correct / legacy capsule / forget preview`. `confirm`, archive/restore, all relationship writes, and every force/pinned change are owner-only in the dashboard or CLI; models cannot create executable plans. Boundary changes are the exception: when the request comes from an allowed Pico-type web chat in `memory.boundary_proposal_channels` (default `["pico"]`), the model may create a pending `boundary_add` / `boundary_correct` plan. The plan does not affect live memory or prompts until an authenticated owner approves it in the memory dashboard; IM channels cannot create these proposals and neither models nor IM/CLI can approve them. All actions pass through `MemoryService` with the trusted domain, channel, channel type and chat kind. Passwords, verification codes, API keys, private keys and common English credential formats are rejected at the `Store.Add` layer. FTS/LIKE apply status/domain/realm/audience and TTL filters in SQL before the candidate limit.

Both paths share the hybrid candidate set:

1. **Anchor** — exact/contains match on `facet`, `predicate`, `subject`, or a first-line `【...】` title. A pinned entry that hits an anchor is sorted first unconditionally.
2. **FTS5** — phrase match for queries of three or more runes. A build without the trigram tokenizer falls back to `unicode61`.
3. **LIKE** — one- and two-character Chinese queries, and a recall fallback when FTS returns fewer than five hits.
4. **Temporal** — relative-time phrases become an interval that overlaps `event_at` or `valid_from/valid_to`.
5. **1-Hop** — related/caused/fulfilled/next-scene edges from the top seeds; targets are re-checked for status, realm, scope and audience.
6. **Semantic** (optional, `semantic_retrieval_enabled`) — query and entries are embedded with `embedding_model` and recalled by cosine similarity (top-20), then merged into the same dedupe set and layer quotas (relationship ≤2, others ≤6). When the optional chunk table is populated, an entry's semantic score is the best matching chunk, not an average of the whole document. Candidates below `semantic_min_similarity` are discarded; final results below `retrieval_min_score` are dropped, so no-answer queries can return empty. Permission filters (status/realm/audience/domain/layer) run in SQL together with the vector query, before scoring; only vectors matching the entry's current `content_hash` participate, and vectors from other models stay isolated by `model` until the backfill worker catches up. Both prompt retrieval and the `memory` tool search supply a query vector and share one LRU cache (128 entries, 10-minute TTL). Any tool-path failure (no model, timeout, dimension mismatch) falls back to the four lexical/temporal channels. After ranking, MMR and realm/profile quotas reduce duplicate variants and short-profile flooding.

The semantic channel depends on the optional `entry_embeddings` and `entry_embedding_chunks` tables: fresh databases create both automatically, while older v4 databases need an explicit `picoclaw memory migrate` (idempotent, backup first). Semantic retrieval is **off by default**; while disabled no vectors are generated or scanned. Once enabled, retrieval is a full vector scan plus cosine computation — negligible at ten-thousand scale, but evaluate host memory at hundred-thousand scale (no quantization or ANN index today). Until then the semantic switch has no effect and the other channels are unchanged. Forget removes vectors in the same transaction as the entry through delete triggers. The dashboard migration page reports pending add-ons through `optional_migrations` (`entry_embeddings`, `entry_embedding_chunks`); optional migrations never block startup and are not part of `needs_schema_migration`. The "Semantic retrieval" block on the /memory settings tab shows the pending hint and a "Run migration" button directly, so no page switch is needed. The manual **Create index** action backfills both whole-entry and chunk vectors and reports `chunks_processed`/`chunks_remaining`.

The fixed block (base content + boundary) uses at most 50% of the total budget, and base content is capped at 70% of that fixed block; the rest of `budget_tokens` goes to retrieval. Boundaries participate in the fixed-block budget, but the first core rule is always kept even if it alone overflows; cuts and overflow are exposed with real values through `FixedUsage.BoundaryCut/OverflowTokens/CoreOverflow`. When fixed content consumes the target, retrieval is zero instead of forcing a 200-token minimum. Expired entries are filtered in SQL across Search, FTS/LIKE, temporal, 1-hop and capsule paths.

## One-time upgrade wizard (0.7.26)

If an upgrade from 0.7.20 to 0.7.25 reports `default_domain_missing`, `entries_without_domain`, or historical `cancelled_cleanup_jobs`, open `/memory` → “Database maintenance → Repair” → “One-time upgrade wizard”. It is an explicit owner action and never modifies the database during startup.

The wizard:

1. previews Schema, the default domain, orphan entries, legacy cleanup jobs, and every remaining blocker;
2. takes a mandatory backup of the main database and independent ledger;
3. applies v3 → v4 when needed and restores the known `legacy_unassigned` default domain without guessing an owner;
4. closes unverifiable historical `cancelled/blocked/failed` cleanup jobs as `legacy_closed` with a `legacy_cleanup_unverified` audit record;
5. recomputes the recovery gate and returns `restart_required`.

Restart the gateway/launcher after the wizard so the running process reloads memory. **Database readiness does not mean the active process has recovered**; 0.7.26 fixes the startup preflight that closed the shared Store, but operators should still restart as prompted and recheck `recovery-status`.

`legacy_closed` means “no longer blocks long-term memory”; it does **not** mean the source copies were verified deleted. The report keeps `residual_risk` and the backup path. The wizard refuses to close pending/running cleanup, pending/blocked ledger intents, or unsupported Schema states; those still require manual handling.

## Database migration (schema v4)

PicoClaw 0.7.2 and later never migrate on startup: an existing v3 database (or a v4 database missing objects) opens in fail-closed mode, ordinary reads/writes return `schema migration required`, and the owner runs the explicit migration from `/memory` or `picoclaw memory migrate`. A brand-new database is bootstrapped directly at v4.

The v3 → v4 segment is the only migration this build ships; the old v1 → v2 → v3 chain was removed. A v1/v2 database is rejected with an explicit error and must be opened once with a 0.6.x build first. v4 adds ownership domains and actor bindings, processing grants, origin events, dependency/job/plan tables, summary evidence, commitments and recalls, and the independent forget ledger.

The migration is one guarded segment:

1. Creates the v4 tables (`CREATE TABLE IF NOT EXISTS`).
2. Adds the v4 columns with a precomputed existence plan.
3. Rebuilds `sources` field by field, preserving `evidence_text`, model, prompt version, confidence, confirmation flags and `message_id`; missing old columns get explicit defaults.
4. Creates the isolated `legacy_unassigned` domain and replaces the exact-fingerprint index with `(domain_id, content_hash)`.
5. Writes `schema_version=4` only after the whole segment succeeds, in the same transaction.

Other guarantees:

- `VACUUM INTO` backups are written to `memory/backups/`: one snapshot of the database and one of `forget-ledger.db`, keeping the newest two of each.
- Re-running is safe and reports zero changes on a current database.
- FTS5 is probed before the transaction; a missing projection is rebuilt, and a build without FTS5 records `none` instead of failing to open.
- Rebuildable indexes, triggers and FTS can be healed; missing business/obligation/audit tables such as `entries`, `sources`, `memory_operations`, `memory_jobs` or `memory_change_plans` return `non_repairable` and require a backup restore. Empty tables are never fabricated.
- Since 0.7.20, fresh base+v4 schema creation, the default domain, revision and `schema_version` commit in one transaction; a partial initialization cannot leave a fake v4 database.
- The removed v3 data repairs (hard-coded reclassification, birthday restore) are not replayed; run 0.6.x if a database still needs them.

`forget-ledger.db` lives next to `memory.db` and uses its own HMAC key. Since 0.7.20:

- Migration/repair backups include both the database and the ledger; restore them as a pair.
- A v4 database whose ledger is missing, whose key is damaged, or whose identity fields are incomplete stays readable, but `forget` / `replay-forget` fail closed. No empty ledger or new identity is created silently.
- Concurrent first opens use `_txlock=immediate`, so only one ledger identity can be created.
- Since 0.7.25 the ledger adds `forget_receipts` (state per `backend + locator_key`) and `forget_journal.blocked_reason/updated_at`. These are additive changes to the independent ledger; the main database schema stays v4.
- `replay-forget` prints a preview by default and replays only eligible intents; `blocked`, `unsupported` and `unapproved` intents are never executed. Manifest v2 records domain and `expected_revision` per target; a legacy manifest without revisions requires a content HMAC digest proof. The API requires `confirm=true` and the CLI requires `--yes`; a blocked/failed/cancelled cleanup needs `requeue-job` to create a successor.
- `memory forget-audit` reports historical forget operations without writing a ledger or deleting rows; legacy content hashes have no domain and cannot drive automatic cleanup.
- `ledger-verify` reports UUID/key_id plus sequence and pending watermarks; an identity mismatch exits non-zero.

Run it from `/memory` → “Database maintenance → Migration” or:

```bash
picoclaw memory migrate
```

Full procedure: [Memory schema v4](../reference/memory-schema-v4.md).

## Memory backup and restore

The memory settings page has a **Backup and restore** card with two scopes.

### Memory backup

A memory backup checkpoints the WAL and creates `memory/backups/memory-backup-<timestamp>.tar.gz` containing `memory.db`, `forget-ledger.db` and a `manifest.json`. The two databases are snapshotted at one logical point: PicoClaw holds a SQLite `BEGIN IMMEDIATE` write transaction on both the main database and the ledger for the whole snapshot, then uses `VACUUM INTO`. The manifest records `pairing_version`, schema and memory revision, ledger UUID/key ID, max sequence, pending/blocked/applied counts, the obligation digest, SHA-256 and sizes. New archives are read back and verified against the manifest and pairing proof before they are listed. The WAL checkpoint is retried and a persistent busy state is shown as a warning. Only the configured number of archives is kept (`memory.backup_retention`, default 2).

Restore validation is strict. If the active ledger is missing, corrupt, unreadable, or cannot be queried, a regular restore is refused instead of being treated as “no ledger”. A same-identity archive must contain every active obligation with the same request/selector/manifest identity and an equal or newer state; an archive with an older ledger, a different key ID, or a same-watermark but incomplete obligation set is rejected. A different ledger identity is accepted only when the target is provably uninitialized (no entries, no processing history and no ledger obligations, such as a genuinely empty workspace). Checks run both while queuing a restore and immediately before files are moved.

### Full installation migration

A full archive is `PICOCLAW_HOME/backups/full-backup-<timestamp>.tar.gz`. It contains `config.json`, `.security.yml`, `launcher-auth.db`, `model_catalogs.json`, the home `skills/` and `state/` trees, and the workspace with session history, personality files, cron state and consistent SQLite snapshots. `workspace/memory/backups`, `workspace/media`, logs, caches, `runtime-user-env`, `.git`, `node_modules` and nested backup archives are excluded. Every file is checksummed and every embedded SQLite database is integrity-checked.

The archive contains plaintext secrets from `.security.yml`; it is written 0600 in a 0700 directory, and encryption is intentionally not provided. Treat it as sensitive data. Full migration requires `memory.db_path` to resolve inside the workspace; move an external database under the workspace or use a memory-only backup instead.

A full restore replaces the configuration, secrets, home state and workspace. It is applied by the launcher **before the configuration is loaded**, so it requires a complete PicoClaw restart; restarting only the gateway is not enough. CLI users can apply it after stopping the gateway:

```sh
picoclaw memory restore --full --archive full-backup-....tar.gz --yes --apply
```

The current configuration, secrets and workspace are moved to `backups/pre-full-restore-*` before installation. A failed config load, memory validation, v3 migration, ledger comparison, or post-restore structural check is rolled back; if rollback itself cannot complete, the error names the preserved rollback directory instead of reporting success. The replacement uses a recorded rollback manifest and restores every moved path in reverse order, so custom absolute workspace or config paths return to their original locations. Path overlap and cross-filesystem moves are rejected before any file is moved. A memory archive whose forget ledger is older than the active ledger is refused because it could resurrect forgotten memories.

Full archives are extracted with cumulative budgets: at most 50,000 entries, 16 GiB of expanded data, 4,096 bytes per entry path and 64 path segments, a 32 MiB `home/config.json` and a 2 MiB manifest, plus a 1 MiB trailing-gzip limit. The manifest is checked against the actual entry list in both directions, and every file hash/size is verified. Extraction happens in a staged directory; failures remove the staging output before installation.

### Schedule, cancel and verify

`memory.backup_auto_enabled` (default false) and `memory.backup_interval_hours` (default 24) let the gateway create memory-only backups automatically. `memory.backup_retention` controls both memory and full archive retention (1-20, default 2).

Queued restores show the archive name, size, SHA-256 and request time, and can be cancelled before the restart. After a restore the dashboard shows the last restore report and the post-restore recovery health (schema, ledger, pending intents and cleanup backlog). The health is not ready when an `applied` ledger obligation has no matching delete/replay operation in the restored main database (`applied_unverified` / `applied_forget_unverified`), even if the ledger is otherwise readable.

Regular restore commands and the dashboard never replace a ledger they cannot compare. The explicit disaster path is owner-only and requires the exact phrase `REPLACE-UNVERIFIED-MEMORY-LEDGER` for a memory archive or `REPLACE-UNVERIFIED-FULL-INSTALL` for a full installation; the archive itself is still verified, and the old installation is isolated in the rollback directory. This disaster path is not exposed as a regular CLI flag or dashboard button in the current build; the standard `memory restore`/`cancel-restore` commands keep their existing preview and `--yes`/`--apply` behavior.

CLI equivalents:

```text
picoclaw memory backup [--full]
picoclaw memory list-backups [--full]
picoclaw memory restore --archive NAME [--full] [--migrate] [--yes] [--apply]
picoclaw memory cancel-restore [--full]
```

Without `--yes`, `restore` only verifies and prints the preview. `--apply` applies the queued memory or full restore immediately and requires all PicoClaw processes (including the gateway) to be stopped.

Cross-process locks under `PICOCLAW_HOME/.locks` use OS advisory locks keyed by canonical resource paths (home, workspace, database and backup directories). Gateway startup, snapshot creation, staging, cancellation, and memory/full restore all take the same lock set; shared locks allow backup beside a running gateway, while replacement takes exclusive locks. Lock files are never deleted while held. Do not remove `.locks` entries manually. Config writers use a separate `config-write` namespace in the `.locks` directory beside the config file (normally `PICOCLAW_HOME/.locks`), and `LoadConfig` takes a shared read lock; Cron serializes `<workspace>/cron/jobs.json` mutations with a cross-process lock under `<workspace>/cron/.locks`.

Full backup/restore lock semantics: full backup creation and queued restore requests (`CreateFullBackup`, `RequestFullRestore`, archive staging) acquire the home data paths in **shared** mode while taking the backup directory `Exclusive`. Applying a queued full restore (`ApplyPendingFullRestore`) takes **exclusive** locks on home, backup directory, config, workspace and the memory database directory. Therefore a restore apply waits up to `restoreLockWait` (30s) if a full backup is still holding shared locks and then fails with an explicit "another full backup or restore is running" error; it does not deadlock. Operationally, let a running full backup finish (or stop it) before restarting to apply a queued restore.

### Cleanup leases and repair previews

Cleanup jobs use a fenced lease: each claim writes a unique `lease_owner` token, a worker renews it while cleaning, and final receipts, failure, block and completion updates only succeed while that exact token still owns the job. A worker whose lease expired cannot renew, complete, or overwrite receipts from a newer attempt. An interrupted `running` attempt is not promoted to `verified_absent`: `root_no_match` alone is not proof that a copy is gone, so the job stays blocked until every locator is either `removed` or backed by an explicit missing-proof.

The bulk **repair** action (realm/layer/audience reclassification) is two-step. `POST /api/memory/repair/preview` returns `count`, `filter_fingerprint` and `revision`; `POST /api/memory/repair/apply` requires the same filter, `filter_fingerprint`, `expected_count` and `expected_revision`. If entries changed since the preview, the apply is refused with HTTP 409 and no write occurs. Backup and restore remain separate owner-confirmed actions.

## Dashboard

Open `/memory` in the launcher:

- Overview: counts, database size, relationship state, archival action.
- Database maintenance → Migration: schema version, empty predicates, relationship count, pinned core, relation edges, FTS rows and tokenizer, one-click backup and migration. The button performs v3 → v4.
- Memory library: server-side pagination (100 per page), search, filter, edit, archive, restore; fixed table columns and an independently scrollable detail panel.
- Review: confirm real, mark fictional, mark work, ignore.
- Governance: review pending `boundary_add` / `boundary_correct` proposals from allowed web chats, inspect the text, realm and importance, then approve or reject; pending proposals never enter prompts.
- Relationship and persona: names, stage, anniversaries, boundaries, persona versions; persona realm / audience / scope.
- Settings: budget, auto-extraction, private channels; legacy workspace import is shown as a CLI command only and the page never reads host paths.
- Database maintenance → Repair: preview and bulk-reclassify by realm / layer / status / audience / keyword. The preview returns the filter fingerprint, count and revision; apply requires all three and returns 409 when the preview is stale. A SQLite `VACUUM INTO` backup is created before applying.

## CLI

```bash
picoclaw memory migrate
picoclaw memory repair --dry-run
picoclaw memory inspect <id>
picoclaw memory rebuild-fts
picoclaw memory forget <id> [--yes --expected-revision <r>]
picoclaw memory forget-audit --limit 1000
picoclaw memory replay-forget [--yes]
picoclaw memory cleanup          # drains forget_cleanup; gateway also runs it at startup
picoclaw memory requeue-job <job-id> --yes   # successor for blocked/failed/cancelled cleanup
picoclaw memory recovery-status             # readiness; exits non-zero when not ready
picoclaw memory ledger-verify --backup <ledger snapshot>
picoclaw memory rotate-ledger-key [--yes]
picoclaw memory backfill-embeddings [--max-batches <n>]
picoclaw memory search <query> [--limit 20 --domain <id>]
picoclaw memory capsule --preset t0_compact
picoclaw memory import --from /path/to/old-workspace
picoclaw memory audit
picoclaw memory stats
picoclaw memory compact --retention-days 365
picoclaw memory export --out memories.jsonl
picoclaw memory render   # optional Markdown export, never read back
```

`memory import` is the only command that reads a legacy `MEMORY.md`, and it is CLI-only; HTTP `POST /api/memory/import` returns 410. Imported content defaults to `private`, `pending` and `legacy_unassigned`. `memory forget` without `--yes` is a dry run; a real delete also requires the `--expected-revision` from the preview. `memory replay-forget` is dry-run by default and needs `--yes` to follow ledger manifests. `memory cleanup` refuses to run while a gateway PID is live and covers both JSONL and Seahorse; it returns non-zero for `unavailable/outcome_unknown`, a missing locator receipt, or pending/running/blocked/cancelled backlog. `memory requeue-job` creates a successor for a blocked/failed/cancelled cleanup and marks the old row `superseded`. `memory recovery-status` prints readiness and exits non-zero when not ready. `memory forget-audit` is report-only.

## 1.3.5 additions

- **`/incognito` mode**: toggles an incognito session where turns do not write long-term memory entries, trigger auto-extraction, or persist Seahorse/evolution artifacts for that session.
- **Multi-domain `relationship_state` and `capsule`**: relationship state and capsule views are isolated per memory domain with zero schema migration (main database remains v4).
- **Ledger HMAC key rotation (`ledger_keys`)**: `picoclaw memory rotate-ledger-key` previews the active and historical key IDs; passing `--yes` retires the active key and generates a new 32-byte HMAC key while preserving historical keys in `ledger_keys` so old ledger selectors remain verifiable.
- **Cross-backup origin retractions (`origin_retractions`)**: source-event retractions are stored in `forget-ledger.db` (`origin_retractions`) and synchronized across backups and restores so retracted origins stay suppressed after rollback.
- **Persistent `MemoryUseManifest`**: turns and summaries record their referenced entries, clusters, and relationship keys in `memory_dependencies` (`dependency_type='used_in'`). Forget operations count these dependencies before deletion (`used_in_deps=<n>`).
- **Event-time extraction**: LLM and deterministic event-time extraction validate timestamps, timezone, and precision before writing `event_start`/`event_end` fields.
- **B-stage topic suggestions & shared-experience timeline**: supports automatic topic-cluster suggestions (also exposed via CLI/API) and a chronological shared-experience timeline view.
- **Summary & tool-forwarding guards**: `memory.summary_enabled` gates LLM-backed summary generation (falling back when disabled); `memory.allow_tool_forwarding` (default `false`) blocks private memory content from being forwarded to external tools unless explicitly allowed.
- **Commitments & communication preference proposals**: adds `propose_commitment` / `list_commitments` tool actions for tracked promises, and communication preference proposals (`preference_add` / `preference_correct` in `memory_change_plans`) requiring owner approval before writing `entries`.
- **Backup upload/download & filtered export**: adds `GET /api/memory/backups/{name}/download` and `POST /api/memory/backups/upload`, plus query filters on `GET /api/memory/export` (`q`, `realm`, `layer`, `status`, `audience`, `scope`).
- **Additional CLI commands**: `picoclaw memory backfill-embeddings [--max-batches <n>]` and `picoclaw memory search <query> [--limit 20 --domain <id>]`.

## 0.7.25 completeness and recovery fixes

- **Budget**: boundaries are part of the fixed-block budget; base content is capped at 70% of the fixed block and the first core boundary is kept even when over the cap. `FixedUsage` fields `BaseTokens/BoundaryTokens/TotalTokens/BoundaryCut/OverflowTokens/CoreOverflow` carry real values and are covered by regression tests.
- **Replay**: `replay-forget` prints a preview by default. Manifest v2 records domain and `expected_revision` per target; a legacy manifest uses an HMAC digest proof. `blocked`, `unsupported` and `unapproved` intents are never executed. The API requires `confirm=true` and the CLI requires `--yes`; blocked/failed/cancelled cleanup needs `requeue-job` to create a successor.
- **Ledger and cleanup receipts**: the independent `forget-ledger.db` adds `forget_receipts` (state per backend + locator_key) and `forget_journal.blocked_reason/updated_at`; the main schema remains v4. Receipts distinguish `removed/verified_absent/unavailable/outcome_unknown`; a missing locator receipt counts as missing, and done or removed=0 is not proof of completion.
- **Recovery gate**: `recovery-status` and startup preflight aggregate pending/blocked intents, pending/running/blocked/cancelled cleanup, missing domains and related issues. If any remain, long-term memory fails closed (`ErrMemoryNotReady`) while ordinary chat can run without memory. `memory cleanup` returns non-zero on backlog, blocked, cancelled, or incomplete receipts.
- **Requeue**: `memory requeue-job <job-id> --yes` accepts only blocked/failed/cancelled cleanup, creates a successor and marks the old row `superseded`, leaving the original audit row and ledger approval intact.
- **Origin events**: inbound auto-extraction and the `memory` tool write path have the host generate a stable `origin_event_id`; the same fact from several messages keeps multiple `sources`. `POST /api/memory/origins/{id}/unavailable` turns an entry with no other available source into `unsupported/stale` without deleting the fact.
- **Import**: only `picoclaw memory import --from` is allowed; HTTP `POST /api/memory/import` returns 410. Imported content defaults to `private`, `pending` and `legacy_unassigned`.
- **Group/public chats**: only `realm=real` is allowed; explicit `fictional/work` returns `ErrRealmNotAllowed`, and the low-level Store enforces the same intersection in SQL.
- **Audit**: owner review/persona/approval writes go through `MemoryService` and the host audit context; models still cannot self-approve or create execution plans.
- **Interfaces**: the CLI gains `requeue-job` and `recovery-status`; the API gains `GET /api/memory/recovery`, `POST /api/memory/origins/{id}/unavailable` and `POST /api/memory/jobs/{id}/requeue`. The contract is in `docs/reference/memory-v4.openapi.yaml`.
- **History note**: the 0.7.20 section below is preserved as published. Later retests found that its Seahorse race gate and Replay claims did not hold; 0.7.25 fixes and re-verifies them, without rewriting 0.7.20 as if those gaps were known at the time.

## 0.7.20 security and cleanup fixes

- Forgotten text cannot return through `Correct` or public API internal fields; `Update` cannot change text, lifecycle status or promote pinned core.
- Sensitive model actions are owner-only; owner plans strip internal fields and revalidate payload digest, domain and revision. The approver is persisted at claim time; `blocked` plans need a new preview and explicit requeue.
- All API bodies use strict JSON decoding; entry DTOs cannot set Force/Bypass/domain/source-root fields.
- Seahorse grep/expand only use the trusted Agent+session conversation; model `all_conversations` is rejected and unknown ChatKind fails closed.
- Egress covers `/btw`, legacy/Seahorse summaries and subagent tool loops; policy denial does not retry or fall back. `memory.enabled=false` no longer stops accepted forget cleanup.
- Evidence roots are host-generated and scoped by `origin_event_id`. JSONL cleanup rewrites under the active store's session lock and covers duplicate messages and tool-call text. Seahorse cleanup deletes messages, parts, context items and dependent summaries in one transaction.
- Settings updates merge by field presence; partial requests cannot clear recipients or V4 switches. `memory:null` and partial objects keep safe defaults.
- Historical forget is audit-only; Replay is domain-scoped. Fresh initialization is atomic, v4 repair backs up first, and missing obligation/audit tables fail closed.

## 0.7.10 security fixes

- Group/public chats no longer read `audience=private` memory through prompts, retrieval blocks, relationship state, personas or the `memory` tool.
- All model tool writes go through `MemoryService`; shared chats, secrets and model self-approved forget are rejected.
- The single-provider non-streaming call now passes the recipient gate; every real provider call checks `allowed_chat_recipients`.
- A missing or damaged ledger is no longer silently recreated; migration/repair backups include the ledger and `ledger-verify` checks identity.
- `Correct` is one transaction and inherits domain/sensitivity/pinned; summary publication checks generation/membership and invalidates dependents on write.
- Partial cleanup jobs are marked `blocked`; the gateway drains them at startup and every five minutes.
- Data directories are 0700, database/backup files 0600, and debug logs no longer contain memory text.

## Migrating to 0.7.0+

0.3.x → 0.4.x used a one-time `memory import` to move the old `MEMORY.md` into SQLite. 0.4.x → 0.5.x upgraded to schema v3 on first open. 0.7.x upgrades v3 → v4 only when you run the migration explicitly; a v1/v2 database must pass through a 0.6.x build first, because the old migration chain is no longer shipped.

1. Stop the gateway and launcher.
2. Back up the old `workspace/memory` including `forget-ledger.db` once it exists.
3. Start 0.7.x. Memory reads/writes stay disabled until you run the migration from `/memory` → “Database maintenance → Migration” or `picoclaw memory migrate`; for a 0.3.x workspace, run `memory import` once first, and for a pre-v3 database run a 0.6.x build once.
4. Verify with `PRAGMA integrity_check`, `picoclaw memory audit`, and entry counts; check that a public channel cannot see a `fictional/private` persona.

## API

```text
GET    /api/memory/overview
GET    /api/memory/entries
POST   /api/memory/entries
GET    /api/memory/entries/{id}
PUT    /api/memory/entries/{id}
POST   /api/memory/entries/{id}/archive
POST   /api/memory/entries/{id}/restore
GET    /api/memory/review
POST   /api/memory/review/{id}/resolve
GET    /api/memory/relationship
PUT    /api/memory/relationship
GET    /api/memory/persona
PUT    /api/memory/persona
GET    /api/memory/settings
PUT    /api/memory/settings
GET    /api/memory/backups
POST   /api/memory/backups
GET    /api/memory/backups/{name}/download
POST   /api/memory/backups/upload
POST   /api/memory/backups/restore
DELETE /api/memory/backups/restore
POST   /api/memory/compact
POST   /api/memory/repair/preview
POST   /api/memory/repair/apply
GET    /api/memory/upgrade/preview
POST   /api/memory/upgrade/apply
GET    /api/memory/migration/status
POST   /api/memory/migration/apply
GET    /api/memory/ops
GET    /api/memory/capsule/{id}
POST   /api/memory/import          # 410: CLI only
GET    /api/memory/export
GET    /api/memory/stats
GET    /api/memory/recovery
POST   /api/memory/origins/{id}/unavailable
POST   /api/memory/jobs/{id}/requeue
```

The full owner API contract is in [memory-v4.openapi.yaml](../reference/memory-v4.openapi.yaml).
