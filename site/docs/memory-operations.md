---
id: memory-operations
title: Memory operations, recovery and forgetting
sidebar_label: Operations and recovery
---

# Memory operations, recovery and forgetting

Long-term memory is fail-closed. A database that is missing objects, a ledger with a
damaged identity, an unresolved forget obligation or an incomplete cleanup all make
long-term memory unavailable until an owner resolves them. Ordinary chat can continue
without memory while the dashboard and CLI remain available for repair.

## 1.3.5 ledger, backup and export updates

- **HMAC key rotation & origin retractions**: `forget-ledger.db` gains `ledger_keys` for HMAC key rotation and `origin_retractions` to sync retractions across backups and restores.
- **Persistent `MemoryUseManifest`**: memory dependencies are persisted across turns and summaries for auditable invalidation and replay.
- **Backup upload/download & export filters**: the Dashboard supports uploading/downloading memory and full backup archives, plus filtered memory exports.
- **Ephemeral `/incognito` sessions**: `/incognito` runs a temporary session without writing long-term memory or triggering extraction.

## Forget lifecycle

`picoclaw memory forget` and the owner API follow this order:

1. Validate the request and the trusted actor.
2. Write a pending intent to the independent `forget-ledger.db`: a versioned HMAC
   selector, the target manifest and the request ID.
3. In **one main-database transaction**, delete the entry, invalidate derived
   summaries and enqueue the `forget_cleanup` job.
4. Mark the intent applied in the ledger.

The two SQLite databases have no shared atomic transaction. A crash between steps is
resolved by ledger reconciliation on the next open; the ledger is not rewritten to
pretend the main database already committed.

`applied` only describes the main-database stage. It does not prove that session
files, summaries, Seahorse rows, exports or backups were cleaned.

The ledger stores no memory text. Selectors are versioned HMACs. A missing or damaged
ledger identity keeps reads available but makes `forget` and `replay-forget` fail
closed; PicoClaw will not silently create an empty ledger or a new identity.

## Cleanup receipts

Since 0.7.25, the independent ledger records `forget_receipts` per
`backend + locator_key`. States are:

| State | Meaning |
| --- | --- |
| `pending` | The locator has not been processed yet |
| `running` | Cleanup is in progress |
| `removed` | The locator was found and removed |
| `verified_absent` | The locator was checked and the content is absent |
| `blocked` | Cleanup for this locator is blocked |
| `unavailable` | The backend or locator could not be checked |
| `outcome_unknown` | The operation ran but the result cannot be proven |

A missing locator receipt counts as missing. `done`, exit code `0` or `removed=0` are
not proof of completion. Check `CleanupOutcome.Details`, `Unavailable` and
`OutcomeUnknown` before claiming success.

A `running` receipt left behind by a crash is never promoted to `verified_absent`:
only an explicit backend proof that the target is absent yields `verified_absent`.
`root_no_match` without such a proof stays `unavailable` and blocks the job; the
recovery gate remains closed until an owner resolves or requeues it.

Cleanup jobs use per-attempt lease fencing. Each claim issues a unique lease token;
workers renew the lease while running, and renew/complete/fail/block/receipt writes
must match the current lease token and attempt. If a lease expired and another worker
reclaimed the job, the stale worker receives `ErrJobLeaseLost` and cannot overwrite
the newer attempt's terminal state or receipts.

The JSONL cleaner depends on session locators and a normalized HMAC match over the
whole `Content` / `ReasoningContent`; it is not word-level semantic deletion and does
not locate a message by `MessageID` alone. The Seahorse cleaner removes messages,
parts, context items and dependent summaries in one transaction. Anything that cannot
be verified is reported as `partial` or `unavailable`, never guessed.

## Replay after restoring a backup

`picoclaw memory replay-forget` re-applies eligible ledger intents after a database
restore. It does **not** rely on a database-wide tombstone scan.

- The default is a read-only preview.
- The CLI requires `--yes` to execute. The API executes when the request body sets
  `dry_run: false`; `confirm=true` is accepted but is not currently enforced for this
  endpoint.
- Manifest v2 records the domain and `expected_revision` per target. A legacy manifest
  without revisions requires a content HMAC digest proof.
- `blocked`, `unsupported` and `unapproved` intents are never executed.
- A multi-target conflict aborts the batch with zero modifications.

Restoring an old main database without replaying the latest ledger can resurrect
content that was forgotten after the snapshot. Always restore the database and ledger
as a pair and run `ledger-verify` first.

Regular memory and full restores verify the archive's ledger pairing proof before
moving files: the archive must carry the same ledger UUID/key ID and every active
obligation at an equal-or-newer state; a missing, corrupt or unreadable active ledger,
stale watermark, or missing/downgraded obligation refuses the restore. Different
ledger identities are accepted only into a truly uninitialized installation. Structural
validation failures after install roll back to the pre-restore copy; pending cleanup or
intents keep `health.ready=false` without claiming readiness. The library-level
disaster replacement paths require the exact phrases
`REPLACE-UNVERIFIED-MEMORY-LEDGER` (memory pair) or
`REPLACE-UNVERIFIED-FULL-INSTALL` (full installation); they are not exposed by the
dashboard or CLI. See [Backup and restore](./memory.md#backup-and-restore) for details.

## Requeue unresolved cleanup

`blocked`, `failed` and `cancelled` jobs cannot be edited into success and are not
automatically retried. In 1.1.0 the command validates the job state but not the job
kind, so treat it as an operator tool for cleanup jobs, not a general job editor.

```bash
picoclaw memory requeue-job <job-id> --yes
```

The command creates a successor job and marks the old row `superseded`. The original
audit row and ledger approval remain intact. The API equivalent is
`POST /api/memory/jobs/{id}/requeue`.

## Repair preview guard

`POST /api/memory/repair/preview` returns the matching count, entries, a
`filter_fingerprint` and the current store `revision`. `POST /api/memory/repair/apply`
requires `filter_fingerprint` and `expected_count` (and checks `expected_revision` when
supplied). Missing guard fields are rejected with HTTP 400; if the filter fingerprint,
matched count or revision changed since the preview, apply returns HTTP 409
(`memstore: repair preview is stale`) before creating a backup or modifying entries.
The dashboard binds confirmation to the previewed filter and refuses to submit a stale
preview.

## Recovery gate

`picoclaw memory recovery-status` reports whether long-term memory is ready. It exits
non-zero when it is not. Startup preflight and the status command aggregate:

- pending or blocked ledger intents;
- pending, running, blocked or cancelled cleanup jobs;
- missing default domains or orphan domain rows;
- an unavailable or damaged ledger.

When any of these remain, long-term memory returns `ErrMemoryNotReady` instead of
serving stale state. Ordinary chat can run without memory. Before 0.7.26, the startup
preflight could close the process-wide cached Store; 0.7.26 and later keep that shared
Store open.

`picoclaw memory cleanup` drains queued `forget_cleanup` jobs. It refuses to run while a
gateway PID is live, covers both JSONL and Seahorse, and exits non-zero when there is a
pending/running/blocked/cancelled backlog or incomplete receipts.

## 0.7.26 one-time upgrade wizard

Use this when an upgrade from 0.7.20–0.7.25 reports `default_domain_missing`,
`entries_without_domain` or historical `cancelled_cleanup_jobs`.

Open `/memory` → **Database maintenance → Repair** → **One-time upgrade wizard**. This is an explicit
owner action; it never runs during startup.

1. **Preview** (`GET /api/memory/upgrade/preview`) — Schema state, default domain,
   orphan entries, historical cleanup jobs and every remaining blocker.
2. **Confirm** (`POST /api/memory/upgrade/apply` with `confirm=true`).
3. **Backup** — the main database and the independent ledger are backed up first. A
   backup failure stops the operation.
4. **Repair** — apply v3 → v4 when needed and restore only the known
   `legacy_unassigned` default domain. No owner is guessed from names or sessions.
5. **Legacy closure** — every `cancelled`, `blocked` or `failed` cleanup job found by
   the wizard becomes `legacy_closed`. The audit operation is `legacy_cleanup_close`;
   `legacy_cleanup_unverified` is the reason code. Pending and running cleanup is not
   closed.
6. **Recheck** — recompute the recovery gate and return `restart_required=true`.

The wizard refuses to finish when pending or running cleanup, pending or blocked ledger
intents, an unsupported or future Schema, or an unavailable ledger remain. Those still
require manual handling.

`legacy_closed` means “no longer blocks long-term memory”. It does **not** mean the
source copies were verified deleted. The report keeps `residual_risk` and the backup
path, and the UI must not describe the result as verified deletion.

**Database readiness does not mean the running process has reloaded.** Restart the
gateway or launcher as prompted, then recheck `picoclaw memory recovery-status`.

### Settings after the wizard

The 0.7.26 settings fix stops the read-only `available_channels` field from being
written back, so saving settings no longer fails with
`json: unknown field "available_channels"`. Saved changes still need `/reload` or a
restart because `gateway.hot_reload` defaults to off.

## Send-point egress gate

Reading memory does not grant permission to send it. When
`memory.allowed_chat_recipients` is non-empty, every actual provider call must match a
listed `provider` or `provider/model` (case-insensitive). This covers:

- the primary call;
- fallback providers;
- retries;
- streaming calls;
- `/btw` side questions;
- sub-agent loops;
- legacy and Seahorse background summaries.

A mismatch returns the non-retryable `memory egress denied` error. PicoClaw does not
silently switch providers or reuse an old context after a denial.

An empty list is compatibility mode, not strict default-deny. The list is also not
equivalent to a database processing grant or endpoint-level authorization.
`budget_tokens=0` is not a reliable way to disable memory: context assembly falls back
to a default budget, while the current egress check is conditioned on a positive
budget. Use explicit enablement and permission controls instead.

## Owner API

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

The full contract is in `docs/reference/memory-v4.openapi.yaml` in the source
repository.

## Operational checklist

Before an upgrade:

1. Stop the gateway and launcher.
2. Back up `memory.db` and `forget-ledger.db` together.
3. Run `picoclaw memory recovery-status`.
4. Run `picoclaw memory migrate` or the dashboard migration when v3 is reported.
5. Run the one-time upgrade wizard when domain or legacy cleanup blockers remain.
6. Restart the gateway and recheck `recovery-status`.
7. Run `picoclaw memory cleanup` and inspect the receipts before claiming completion.
