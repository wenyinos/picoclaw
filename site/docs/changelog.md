---
id: changelog
title: Changelog
---

# Changelog

## 0.7.26 — current stable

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
