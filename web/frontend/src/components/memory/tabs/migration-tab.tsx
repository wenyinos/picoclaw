import { useCallback, useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import {
  type MemoryMigrationReport,
  type MemoryMigrationStatus,
  memoryApi,
} from "@/lib/memory-api"

import {
  fmtDate,
  isAbortError,
  useConfirmDialog,
  useMemoryT,
} from "../memory-shared"

export function MigrationTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const { confirm, dialog: confirmDialog } = useConfirmDialog()
  const [status, setStatus] = useState<MemoryMigrationStatus | null>(null)
  const [report, setReport] = useState<MemoryMigrationReport | null>(null)
  const [loading, setLoading] = useState(false)
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const load = useCallback(() => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++requestSeqRef.current
    memoryApi
      .migrationStatus(controller.signal)
      .then((nextStatus) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setStatus(nextStatus)
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== requestSeqRef.current
        ) {
          return
        }
        onError((e as Error).message)
      })
  }, [onError])

  useEffect(() => {
    load()
    return () => {
      abortRef.current?.abort()
    }
  }, [load])

  const applyMigration = () => {
    confirm(mt("migration.confirm"), () => {
      setLoading(true)
      memoryApi
        .migrationApply()
        .then((r) => {
          setReport(r)
          onNotice(
            mt("migration.done", {
              previous: r.previous_schema_version,
              schema: r.schema_version,
              total: r.total,
              active: r.active,
              domains: r.domains_created ?? 0,
              sources: r.sources_rebuilt ?? 0,
              backup: r.backup,
            }),
          )
          load()
        })
        .catch((e: Error) => onError(e.message))
        .finally(() => setLoading(false))
    })
  }

  const stats = [
    {
      label: mt("migration.currentSchema"),
      value: `v${status?.schema_version ?? "-"}`,
    },
    {
      label: mt("migration.targetSchema"),
      value: `v${status?.current_version ?? "-"}`,
    },
    { label: mt("overview.totalEntries"), value: status?.total ?? 0 },
    { label: mt("overview.active"), value: status?.active ?? 0 },
    {
      label: mt("migration.emptyPredicate"),
      value: status?.empty_predicate ?? 0,
    },
    {
      label: mt("migration.emptyRelationshipFacet"),
      value: status?.empty_relationship_facet ?? 0,
    },
    { label: mt("migration.relationship"), value: status?.relationship ?? 0 },
    { label: mt("migration.personas"), value: status?.personas ?? 0 },
    { label: mt("migration.pinnedCore"), value: status?.pinned_core ?? 0 },
    { label: mt("migration.relationEdges"), value: status?.relations ?? 0 },
    {
      label: mt("migration.ftsRows"),
      value: `${status?.fts_rows ?? 0}${status?.fts_tokenizer ? ` (${status.fts_tokenizer})` : ""}`,
    },
    {
      label: mt("overview.dbSize"),
      value: `${Math.round((status?.db_size ?? 0) / 1024)} KB`,
    },
    { label: mt("migration.domains"), value: status?.domains ?? 0 },
    { label: mt("migration.jobs"), value: status?.jobs ?? 0 },
  ]

  return (
    <div className="flex flex-col gap-4">
      <div className="rounded-lg border p-4">
        <h2 className="text-sm font-semibold">{mt("migration.title")}</h2>
        <p className="text-muted-foreground mt-1 text-sm">
          {mt("migration.description")}
        </p>
        <div className="mt-3 grid grid-cols-2 gap-2 md:grid-cols-4">
          {stats.map((s) => (
            <div key={s.label} className="rounded-md border p-3">
              <div className="text-muted-foreground text-xs">{s.label}</div>
              <div className="mt-1 text-lg font-semibold">{s.value}</div>
            </div>
          ))}
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button onClick={applyMigration} disabled={loading}>
            {loading ? mt("migration.migrating") : mt("migration.apply")}
          </Button>
          {status &&
            !status.needs_migration &&
            (status.optional_migrations?.length ?? 0) === 0 && (
              <span className="text-sm text-emerald-600">
                {mt("migration.upToDate")}
              </span>
            )}
          {status && (status.optional_migrations?.length ?? 0) > 0 && (
            <span className="text-muted-foreground text-sm">
              {mt("migration.optionalMigrations", {
                items: (status.optional_migrations ?? []).join(", "),
              })}
            </span>
          )}
          {status?.needs_migration && (
            <span className="text-muted-foreground text-sm">
              {status.needs_schema_migration
                ? mt("migration.needsSchemaMigration")
                : ""}
            </span>
          )}
          {status && status.empty_predicate > 0 && (
            <span className="text-muted-foreground text-sm">
              {mt("migration.qualityHint", {
                count: status.empty_predicate,
              })}
            </span>
          )}
        </div>
        <div className="text-muted-foreground mt-3 space-y-1 text-xs">
          <div className="break-all">
            {mt("migration.databasePath", {
              path: status?.db_path || "-",
            })}
          </div>
          <div className="break-all">
            {mt("migration.lastBackup", {
              backup: status?.backup || mt("common.noneRecorded"),
            })}
          </div>
          {status?.last_migration_at ? (
            <div>
              {mt("migration.lastMigration", {
                date: fmtDate(status.last_migration_at),
              })}
            </div>
          ) : null}
        </div>
      </div>

      {report && (
        <div className="rounded-lg border p-4">
          <h3 className="text-sm font-semibold">
            {mt("migration.resultTitle")}
          </h3>
          <div className="text-muted-foreground mt-2 grid gap-1 text-sm">
            <div>
              {mt("migration.resultSchema", {
                previous: report.previous_schema_version,
                schema: report.schema_version,
              })}
            </div>
            <div>
              {mt("migration.resultEntries", {
                total: report.total,
                active: report.active,
              })}
            </div>
            <div>
              {mt("migration.resultSources", {
                sources: report.sources_rebuilt ?? 0,
              })}
            </div>
            <div>
              {mt("migration.resultDomains", {
                assigned: report.entries_with_domain ?? 0,
                unassigned: Math.max(
                  0,
                  report.total - (report.entries_with_domain ?? 0),
                ),
              })}
            </div>
            <div>
              {mt("migration.resultDomainsCreated", {
                count: report.domains_created ?? 0,
              })}
            </div>
            <div className="break-all">
              {mt("migration.resultBackup", { backup: report.backup })}
            </div>
          </div>
        </div>
      )}

      <div className="rounded-lg border p-4">
        <h3 className="text-sm font-semibold">{mt("migration.postTitle")}</h3>
        <ul className="text-muted-foreground mt-2 list-disc space-y-1 pl-5 text-sm">
          <li>{mt("migration.post1")}</li>
          <li>{mt("migration.post2")}</li>
          <li>{mt("migration.post3")}</li>
          <li>{mt("migration.post4")}</li>
        </ul>
      </div>
      {confirmDialog}
    </div>
  )
}
