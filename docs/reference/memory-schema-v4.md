# Memory schema v4 migration

The main PicoClaw database schema is still v4. PicoClaw 0.7.0 introduced the
`v3 → v4` segment; 0.7.25 does not change the main schema version and only adds
`forget_receipts` and `forget_journal.blocked_reason/updated_at` to the
independent `forget-ledger.db`. The old `v1 → v2 → v3` chain is gone on purpose:
v1/v2 databases must be opened once with a 0.6.x build, which upgrades them to
v3, before this build accepts them.

## What v4 adds

| Area | Objects |
|---|---|
| Ownership | `memory_domains`, `memory_actor_bindings`, `memory_processing_grants` |
| Entry governance | `entries.domain_id`, `row_revision`, `archived_from`, `event_start`, `event_end`, `sensitivity`, `qualifiers`, `qualifiers_hash`, `evidence_status`, `freshness` |
| Evidence | `sources.origin_event_id`, `origin_revision`, `confirmation_event_id`, `evidence_root`; `memory_origin_events` |
| Derived views | `memory_summary_evidence`, `memory_dependencies`, cluster/summary `generation` and domain columns |
| Durable work | `memory_jobs`, `memory_change_plans` |
| Companion | `memory_commitments`, `memory_recalls`, `memory_recall_feedback` |
| Semantic retrieval (optional add-on) | `entry_embeddings` (whole-entry vectors; composite key `entry_id, model`; `dim`, `vector` BLOB, `content_hash`) and `entry_embedding_chunks` (segment vectors; composite key `entry_id, model, chunk_index`; `chunk_hash`, `content_hash`); delete triggers remove both in the same transaction as the entry |
| Persona domains (0.9.16) | `personas.domain_id` + `ix_personas_domain`: per-domain personas. A required repair column — older databases fail closed until an explicit migrate adds it (existing rows default to `legacy_unassigned`) |
| Forget safety | independent `memory/forget-ledger.db` with HMAC selectors and a recoverable target manifest |

`entry_embeddings` and `entry_embedding_chunks` are optional v4 add-ons outside the required startup object checks: an older v4 database opens normally with the semantic channel disabled until an explicit `picoclaw memory migrate` creates them (idempotent, backup first). Only vectors whose `content_hash` matches the entry's current text participate; after an embedding-model change, old-model rows remain isolated by `model` and the backfill worker fills the new model. Chunk rows additionally carry `chunk_index` and `chunk_hash`; retrieval uses the best matching chunk per entry and falls back to the whole-entry vector for entries not yet chunked.

## 0.9.30 companion state (main schema stays v4)

- No new table, column or `schema_version`. Derived state uses four internal `relationship_state` keys: `ai_mood`, `relationship_evidence`, `relationship_stage`, `relationship_stage_candidate` (JSON text).
- The `relationship_state` and history primary keys are unchanged (`key` / `(key, valid_from)`), so relationship state currently supports only the single `legacy_unassigned` domain. With `domain_routes` enabled these keys still write to legacy and are not visible in other domains. True multi-domain support requires rebuilding the primary key and is a separate project.
- Relationship milestones reuse `entries`: `layer=episodic`, `facet=关系里程碑`, `attributes.milestone_kind`. Model/rule candidates are always pending until owner review; only active rows are injected.
- The four settings are off by default (`companion_mood_enabled`, `companion_mood_half_life_hours`, `relationship_stage_enabled`, `narrative_enabled`). When disabled, there is no derived write and no fixed-block injection.
- Derived keys are removed through the `DELETE /api/memory/relationship` whitelist; user fact keys such as `user_name`/`birthday` are rejected.

## 0.7.25 ledger additions (main schema stays v4)

| Object | Purpose |
|---|---|
| `forget_receipts` | Per-intent cleanup receipts keyed by `backend + locator_key` with states `removed/verified_absent/unavailable/outcome_unknown`; primary key `(intent_seq, backend, locator_key)` |
| `forget_journal.blocked_reason` | Blocked reason code, stored only in the independent ledger |
| `forget_journal.updated_at` | Last state-update time |

- The main `memory.db` `schema_version` remains 4; do not add a v5 because of these columns.
- The ledger additions are applied idempotently when the ledger opens (`CREATE TABLE IF NOT EXISTS` plus guarded `ALTER TABLE`); no main-database version is written.
- `memory_origin_events` is wired in production: inbound auto-extraction and the `memory` tool write path have the host generate a stable `origin_event_id`, and `sources.origin_event_id` references it. When one fact arrives in several messages, multiple `sources` are kept. The table is not create-only.
- While pending/blocked intents or pending/running/blocked/cancelled cleanup exist, the recovery gate fails long-term memory closed; ordinary chat can run without memory. See the [long-term memory guide](../guides/memory.md).

## 0.7.26 one-time upgrade wizard

The main Schema remains v4; no table or version is added. `/memory` → “Database maintenance → Repair” now provides:

- a read-only preview followed by explicit owner confirmation;
- a mandatory main-database and ledger backup;
- an explicit v3 → v4 migration when needed and restoration of only the known `legacy_unassigned` default domain;
- terminal closure of historical `cancelled/blocked/failed` cleanup jobs as `legacy_closed`;
- a `legacy_cleanup_unverified` operation audit and a recomputed recovery status.

`legacy_closed` does not mean “verified deletion”; it explicitly retires a historical obligation so it no longer blocks memory. Future blocked/pending cleanup is not bypassed, and the report retains `residual_risk` and the backup path. The wizard returns `restart_required=true`; restart the gateway/launcher and recheck `recovery-status` afterward.

## Unreleased code-review hardening (main schema stays v4)

The code-review remediation does not change the main schema or `schema_version`. It tightens backup/restore, cleanup and repair semantics:

- Memory backup manifests carry a `pairing_version=1` proof. The main database and ledger are snapshotted while both hold `BEGIN IMMEDIATE` write transactions, and the manifest records the schema, memory revision, ledger UUID/key ID, max sequence, pending/blocked/applied counts and obligation digest. Read-back verification checks the proof, not just checksums.
- Regular restores compare the archive ledger with the active ledger by UUID, key ID, watermark and every obligation (request/selector/manifest identity and status). Missing, corrupt or unreadable active ledger state fails closed. A different identity is accepted only for a provably uninitialized installation. An explicit owner-only disaster path requires `REPLACE-UNVERIFIED-MEMORY-LEDGER` (memory archive) or `REPLACE-UNVERIFIED-FULL-INSTALL` (full installation); it is not a normal CLI/dashboard restore option.
- Cleanup jobs use a fenced lease (`lease_owner` includes a unique token, renewed during work). Final receipts and job transitions are rejected after a lease is lost or re-claimed. An interrupted `running` attempt with only `root_no_match` stays unavailable/blocked instead of becoming `verified_absent`.
- Recovery health adds `applied_unverified` (issue `applied_forget_unverified`): an `applied` ledger obligation without a matching delete/replay operation in the main database keeps long-term memory not ready.
- Bulk repair apply must match the preview's `filter_fingerprint`, `expected_count` and `expected_revision`; a stale preview returns HTTP 409.
- Full-archive extraction enforces cumulative limits (50,000 entries, 16 GiB expanded, path length/depth, config/manifest/trailing-gzip caps), checks the manifest in both directions, and restores rollback moves in reverse order from a recorded manifest.

## 1.3.5 additions (main schema stays v4, no migration)

The main `memory.db` `schema_version` remains **4** with no schema migration required. The following tables and semantics are added idempotently:

### Independent `forget-ledger.db` tables

| Object | Columns | Purpose |
|---|---|---|
| `ledger_keys` | `key_id` (PK), `hmac_key`, `status` (default `'active'`), `created_at`, `retired_at` | Stores the active and retired HMAC keys so historical ledger selectors remain verifiable after key rotation (`picoclaw memory rotate-ledger-key --yes`) |
| `origin_retractions` | `seq` (PK autoincrement), `ledger_uuid`, `event_id` (UNIQUE), `domain_id`, `locator_digest`, `key_id`, `status` (default `'pending'`), `created_at`, `updated_at` (indexed by `ix_origin_retractions_status(status, seq)`) | Records source-event retractions across backups and restores so retracted origins stay suppressed after rollback |

### Main-database table usage (no DDL change)

- `memory_dependencies` (`dependency_type='used_in'`): persists `MemoryUseManifest` dependencies across turns and summaries (entries, clusters, and relationship keys used to construct a response or summary). Forget operations count `used_in` dependencies before deletion and record `used_in_deps=<n>` in the operation reason and affected count.
- `memory_change_plans`: adds pending proposal actions `preference_add` and `preference_correct` for communication preference changes. Like boundary proposals, they require owner approval (checking payload digest and `expected_revision` / `row_revision`) before writing `entries`.
- Multi-domain `relationship_state` and capsules reuse existing tables without changing `schema_version` or requiring a v5 migration.

## Preconditions

1. The database reports `schema_version = 3` (`sqlite3 memory.db "SELECT value FROM meta WHERE key='schema_version'"`).
2. No writer process is running. Stop the gateway/CLI before copying or migrating.
3. Disk space for a full `VACUUM INTO` snapshot (roughly the size of `memory.db`).

A v1/v2 database is rejected with an explicit error instead of being upgraded:
run a 0.6.x build once, verify `schema_version` is 3, then upgrade PicoClaw.

## How to migrate

**PicoClaw 0.7.2 and later never migrate during startup.** An existing v3
database — or a v4 database missing objects — opens in fail-closed mode: the
memory dashboard and the CLI still open it so the migration can run, but every
ordinary memory read/write returns `schema migration required`. A brand-new
database is bootstrapped directly at v4.

Run the explicit migration once:

```sh
picoclaw memory migrate
```

or use `/memory` → “Database maintenance → Migration” in the dashboard. The page shows the
current schema, the pending state, the backup path and the post-migration
counts before you confirm.

The migration:

1. Writes `memory.db.bak-<timestamp>` and `forget-ledger.db.bak-<timestamp>` under `memory/backups/` with `VACUUM INTO`.
2. Creates the v4 tables (`CREATE TABLE IF NOT EXISTS`).
3. Adds v4 columns with guarded `ALTER TABLE` statements.
4. Rebuilds `sources` field by field, preserving evidence text, model,
   confirmation flags, `message_id` and confidence. Missing old columns get
   explicit defaults; nothing that exists is dropped.
5. Creates the isolated `legacy_unassigned` domain.
6. Replaces the exact-fingerprint index with `(domain_id, content_hash)`.
7. Rebuilds the FTS projection if it is missing.
8. Writes `schema_version = 4` only after the whole segment succeeds.

Re-running is safe: every statement is idempotent, and a second run reports
zero changes.

## Verify

```sh
sqlite3 memory.db "SELECT value FROM meta WHERE key='schema_version'"   # 4
sqlite3 memory.db "PRAGMA integrity_check"                              # ok
sqlite3 memory.db "SELECT COUNT(*) FROM entries"                        # unchanged
sqlite3 memory.db "SELECT COUNT(*) FROM sources"                        # unchanged
picoclaw memory inspect <entry-id>                                      # sources keep evidence_text
picoclaw memory ledger-verify --backup memory/backups/forget-ledger.db.bak-<timestamp>  # match: true
```

`ledger-verify` compares the backup UUID/key_id with the active ledger and reports backup/active max seq, applied seq and pending counts; a mismatch exits non-zero and must not be used for forget replay.

## Rollback

- Application rollback means disabling the new capabilities, not downgrading
  the schema. A 0.6.x binary must not write a v4 database.
- Data rollback is offline: restore the database snapshot to a new path, then
  replay the latest `forget-ledger.db`. Restoring the snapshot alone can
  resurrect content that was forgotten after it was taken.
- Since 0.7.10, migration/repair backups include both the database and the
  ledger snapshots. Restore them as a pair and verify with
  `picoclaw memory ledger-verify --backup <ledger snapshot>`.
- Since 0.7.20, every actual migration/v4 repair creates a new backup before
  writing, and a fresh database bootstraps in one transaction.
- Since 0.7.25, `replay-forget` prints a preview by default and replays only
  eligible intents; `blocked`, `unsupported` and `unapproved` intents are never
  executed. Manifest v2 records domain and revision per target, and a legacy
  manifest requires an HMAC digest proof. The API requires `confirm=true` and
  the CLI requires `--yes`.
- Historical operations are audit-only through `picoclaw memory forget-audit`;
  no ledger rows or deletions are fabricated.
- Keep `forget-ledger.db` and its HMAC key with the database. A missing ledger
  or damaged identity disables destructive memory operations instead of silently
  creating an empty ledger or dropping obligations.

## Failure handling

| Failure | Behaviour |
|---|---|
| v1/v2 database | Refused with an explicit message; no partial write |
| Newer schema than the binary | Refused before any DDL |
| Interrupted migration | Transaction rolls back; next open retries |
| Missing index/trigger/FTS | Repaired by the explicit idempotent segment after a backup |
| Missing business/obligation/audit table | Returns `non_repairable`; restore a backup instead of creating an empty table |
| Missing ledger | Memory reads keep working; `forget` fails closed |
| Damaged ledger identity | Memory reads keep working; `forget`/`replay-forget` fail closed; identity is not reset |
| Journal written, main DB not cleaned | Ledger reconciliation on startup; only eligible intents are replayed |
| Pending/blocked intent or unresolved cleanup | Long-term memory fails closed (`ErrMemoryNotReady`); ordinary chat can run without memory. Check with `picoclaw memory recovery-status` |
| Missing cleanup receipt or `outcome_unknown` | `memory cleanup` exits non-zero and cannot claim completion; create a successor with `requeue-job` |
| Main DB restored from backup | `POST /api/memory/ledger/replay` or `picoclaw memory replay-forget --yes`; inspect the dry run first |
| Dashboard archive restore | Verified and queued, then applied before the Store opens; the active ledger must be readable and every obligation comparable, otherwise the restore is refused. `applied_unverified` keeps memory not ready. Check `recovery-status` after startup |

## What is not migrated

- No owner is guessed from names, sessions or "there is only one user".
  Existing rows stay in `legacy_unassigned` until an owner claims them.
- Old rows without `origin_event_id` keep an empty origin: the migration never
  fabricates a message identity.
- The removed v3 data repairs (hard-coded entry reclassification, birthday
  restore) are not replayed. If a database still needs them, run 0.6.x first.
