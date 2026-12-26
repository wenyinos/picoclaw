---
id: memory-schema-v4
title: Memory schema v4 and migration
sidebar_label: Schema v4 and migration
---

# Memory schema v4 and migration

The main PicoClaw database schema is **v4**. PicoClaw 0.7.0 introduced the single
`v3 → v4` migration segment. 0.7.25 through 1.3.5 do not change the main schema version;
they only add tables and columns to the independent `forget-ledger.db`. In 1.3.5, the
ledger adds `ledger_keys` (HMAC key rotation) and `origin_retractions` (cross-backup
retraction sync), while multi-domain relationship state and capsules remain zero-migration
on the existing v4 tables.

The old `v1 → v2 → v3` chain is intentionally gone. A v1 or v2 database is rejected
with an explicit error and must be opened once with a 0.6.x build, which upgrades it to
v3, before this build accepts it.

## What v4 adds

| Area | Objects |
| --- | --- |
| Ownership | `memory_domains`, `memory_actor_bindings`, `memory_processing_grants` |
| Entry governance | `entries.domain_id`, `row_revision`, `archived_from`, `event_start`, `event_end`, `sensitivity`, `qualifiers`, `qualifiers_hash`, `evidence_status`, `freshness` |
| Evidence | `sources.origin_event_id`, `origin_revision`, `confirmation_event_id`, `evidence_root`; `memory_origin_events` |
| Derived views | `memory_summary_evidence`, `memory_dependencies`, cluster and summary `generation` and domain columns |
| Durable work | `memory_jobs`, `memory_change_plans` |
| Companion | `memory_commitments`, `memory_recalls`, `memory_recall_feedback` |
| Semantic retrieval (optional add-on) | `entry_embeddings` (whole-entry vectors; `entry_id, model` key, `dim`, `vector` BLOB, `content_hash`) and `entry_embedding_chunks` (chunk vectors; `entry_id, model, chunk_index` key, `chunk_hash`, `content_hash`); delete triggers remove both with the entry |
| Persona domains (0.9.16) | `personas.domain_id` + `ix_personas_domain`; a required repair column, so older databases fail closed until an explicit migrate adds it |
| Forget safety | independent `memory/forget-ledger.db` with HMAC selectors and a recoverable target manifest |

`entry_embeddings` and `entry_embedding_chunks` are optional: older v4 databases open normally with the semantic channel disabled, and an explicit `picoclaw memory migrate` creates them idempotently (backup first). Only vectors matching the entry's current `content_hash` participate; vectors for other models stay isolated by the `model` column. Retrieval uses the best matching chunk per entry and falls back to the whole-entry vector until chunk backfill completes.

## 0.9.30 companion state (schema stays v4)

- No new table, column or `schema_version`. Derived state uses four internal `relationship_state` keys: `ai_mood`, `relationship_evidence`, `relationship_stage`, `relationship_stage_candidate`.
- The primary keys stay `key` / `(key, valid_from)`, so companion state supports only the single `legacy_unassigned` domain. True multi-domain support requires rebuilding the primary key and is a separate project.
- Relationship milestones reuse `entries` (`layer=episodic`, `facet=关系里程碑`, `attributes.milestone_kind`). Model/rule candidates remain pending until owner review.
- The four companion settings are off by default; when disabled there is no derived write and no fixed-block injection.

## 0.7.25 ledger additions

The main `memory.db` `schema_version` stays `4`. Do not add a v5 for these objects.

| Object | Purpose |
| --- | --- |
| `forget_receipts` | Per-intent cleanup receipts keyed by `backend + locator_key`, with states `pending`, `running`, `removed`, `verified_absent`, `blocked`, `unavailable` and `outcome_unknown` |
| `forget_journal.blocked_reason` | Blocked reason code, stored only in the independent ledger |
| `forget_journal.updated_at` | Last state-update time |

The ledger additions are applied idempotently when the ledger opens
(`CREATE TABLE IF NOT EXISTS` plus guarded `ALTER TABLE`); no main-database version is
written.

## Preconditions

1. The database reports `schema_version = 3`:

   ```bash
   sqlite3 memory.db "SELECT value FROM meta WHERE key='schema_version'"
   ```

2. No writer process is running. Stop the gateway and launcher before copying or
   migrating.
3. Keep free disk space for a full `VACUUM INTO` snapshot, roughly the size of
   `memory.db`.

A v1 or v2 database is rejected instead of being upgraded. Run a 0.6.x build once,
verify `schema_version` is 3, then upgrade PicoClaw.

## How to migrate

**PicoClaw 0.7.2 and later never migrate during startup.** An existing v3 database, or
a v4 database missing objects, opens in fail-closed mode: the memory dashboard and the
CLI still open it so the migration can run, but ordinary memory reads and writes return
`schema migration required`. A brand-new database is bootstrapped directly at v4.

Run the explicit migration:

```bash
picoclaw memory migrate
```

or use `/memory` → **Database maintenance → Migration** in the launcher. The page shows the current
schema, the pending state, the backup path and the post-migration counts before you
confirm.

The migration performs one guarded segment:

1. Writes `memory.db.bak-<timestamp>` and `forget-ledger.db.bak-<timestamp>` under
   `memory/backups/` with `VACUUM INTO`.
2. Creates the v4 tables with `CREATE TABLE IF NOT EXISTS`.
3. Adds v4 columns with guarded `ALTER TABLE` statements, using a precomputed
   existence plan.
4. Rebuilds `sources` field by field, preserving evidence text, model, prompt version,
   confidence, confirmation flags and `message_id`. Missing old columns get explicit
   defaults; nothing that exists is dropped.
5. Creates the isolated `legacy_unassigned` domain and replaces the exact-fingerprint
   index with `(domain_id, content_hash)`.
6. Rebuilds the FTS projection if it is missing.
7. Writes `schema_version = 4` only after the whole segment succeeds, in the same
   transaction.

Re-running is safe: every statement is idempotent, and a second run reports zero
changes.

## Verify

```bash
sqlite3 memory.db "SELECT value FROM meta WHERE key='schema_version'"   # 4
sqlite3 memory.db "PRAGMA integrity_check"                              # ok
sqlite3 memory.db "SELECT COUNT(*) FROM entries"                        # unchanged
sqlite3 memory.db "SELECT COUNT(*) FROM sources"                        # unchanged
picoclaw memory inspect <entry-id>                                      # sources keep evidence_text
picoclaw memory ledger-verify --backup memory/backups/forget-ledger.db.bak-<timestamp>
```

`ledger-verify` compares the backup UUID and key ID with the active ledger and reports
backup/active max sequence, applied sequence and pending counts. A mismatch exits
non-zero and must not be used for forget replay.

## 0.7.26 one-time upgrade wizard

The main schema remains v4; the wizard does not add a table or version. `/memory` →
**Database maintenance → Repair** provides:

- a read-only preview followed by explicit owner confirmation;
- a mandatory main-database and ledger backup;
- an explicit v3 → v4 migration when needed, and restoration of only the known
  `legacy_unassigned` default domain;
- terminal closure of historical `cancelled`, `blocked` and `failed` cleanup jobs as
  `legacy_closed`;
- a `legacy_cleanup_unverified` operation audit and a recomputed recovery status.

`legacy_closed` does not mean “verified deletion”. It retires an unresolved cleanup
obligation so it no longer blocks memory. The current wizard closes every
`cancelled`, `blocked` or `failed` `forget_cleanup` job it finds, not only old ones;
pending or running cleanup is not closed. The report keeps `residual_risk` and the
backup path. The wizard returns
`restart_required=true`; restart the gateway or launcher and recheck
`picoclaw memory recovery-status` afterward. See [Memory operations](./memory-operations.md)
for the full sequence.

## Backup pairing and restore validation

Memory backups and full installations record a pairing proof (`pairing_version: 1`) in
their manifest: the memory schema/revision plus the ledger UUID, key ID, watermark,
pending/blocked/applied counts and obligation digest, captured under a shared write
barrier with `VACUUM INTO`. Verification reads the archive back and recomputes the
proof; a mismatch rejects the archive.

Regular restores compare the archive ledger with the active ledger before moving any
file: same UUID and key ID, and every active obligation present with the same identity
and an equal-or-newer state. Missing, corrupt or unreadable active ledgers, stale
watermarks and missing/downgraded obligations are refused; a different identity is
allowed only into a truly uninitialized installation. Full restores resolve the ledger
from the archive's own config. After install, v4 structural validation (required
tables/columns/indexes, default domain, ledger identity) must pass or the restore
rolls back to exact original paths. Valid structure with pending obligations applies
with `health.ready=false` and leaves the recovery gate closed.

Dashboard and CLI restores only use the regular path. The library-level disaster
replacement paths require an exact owner phrase — `REPLACE-UNVERIFIED-MEMORY-LEDGER`
for a memory database/ledger pair and `REPLACE-UNVERIFIED-FULL-INSTALL` for a full
installation — still verify the archive itself and isolate the previous files in the
pre-restore rollback directory; they are not exposed by the dashboard or CLI.

## Rollback

- Application rollback means disabling the new capabilities, not downgrading the
  schema. A 0.6.x binary must not write a v4 database.
- Data rollback is offline: restore the database snapshot to a new path, then replay
  the latest `forget-ledger.db`. Restoring the snapshot alone can resurrect content that
  was forgotten after it was taken.
- Since 0.7.10, migration and repair backups include both the database and the ledger.
  Restore them as a pair and verify with
  `picoclaw memory ledger-verify --backup <ledger snapshot>`.
- Since 0.7.25, `replay-forget` prints a preview by default and replays only eligible
  intents. `blocked`, `unsupported` and `unapproved` intents are never executed.
  Manifest v2 records domain and revision per target; a legacy manifest requires an
  HMAC digest proof.
- Historical operations are audit-only through `picoclaw memory forget-audit`; no
  ledger rows or deletions are fabricated.

## Failure handling

| Failure | Behaviour |
| --- | --- |
| v1 or v2 database | Refused with an explicit message; no partial write |
| Newer schema than the binary | Refused before any DDL |
| Interrupted migration | Transaction rolls back; the database stays fail-closed until an owner runs the migration again |
| Missing index, trigger or FTS | Repaired by the explicit idempotent segment after a backup |
| Missing business, obligation or audit table | Returns `non_repairable`; restore a backup instead of creating an empty table |
| Missing ledger | Memory reads keep working; `forget` fails closed |
| Damaged ledger identity | Reads keep working; `forget` and `replay-forget` fail closed; identity is not reset |
| Journal written, main database not cleaned | Ledger reconciliation on startup; only eligible intents are replayed |
| Pending or blocked intent, unresolved cleanup | Long-term memory fails closed; ordinary chat can run without memory |
| Missing cleanup receipt or `outcome_unknown` | `memory cleanup` exits non-zero and cannot claim completion; a stale `running` receipt stays unavailable/blocked without proof |
| Backup/restore ledger proof or active ledger invalid | Regular restore is refused before any file moves; use the explicit library disaster path only with the exact confirmation phrase |
| Restored database fails v4 structural validation | Install/migration rolls back to the pre-restore original files; no `Applied` success is reported |
| Valid restore with pending cleanup/intents | Install completes with `health.ready=false`; the recovery gate stays closed until obligations are resolved |
| Main database restored from backup | Run `picoclaw memory replay-forget --yes` after inspecting the dry run |

## What is not migrated

- No owner is guessed from names, sessions or “there is only one user”. Existing rows
  stay in `legacy_unassigned` until an owner claims them.
- Old rows without `origin_event_id` keep an empty origin; the migration never
  fabricates a message identity.
- The removed v3 data repairs (hard-coded entry reclassification, birthday restore) are
  not replayed. If a database still needs them, run 0.6.x first.

## Coming from older releases

- **0.3.x** — `picoclaw memory import --from <old-workspace>` moves the old
  `MEMORY.md` content into SQLite once. Imported content defaults to `private`,
  `pending` and `legacy_unassigned`. HTTP import returns `410`.
- **0.4.x to 0.5.x** — 0.5.0 introduced schema v2 and 0.5.10 introduced schema v3. Those builds migrated on first open; 0.7.2 and later do not.
- **0.5.x to 0.7.x** — v3 to v4 is explicit. Stop the services, back up the memory
  directory including `forget-ledger.db`, start 0.7.x, run the migration, then verify
  with `PRAGMA integrity_check`, `picoclaw memory audit` and entry counts.
