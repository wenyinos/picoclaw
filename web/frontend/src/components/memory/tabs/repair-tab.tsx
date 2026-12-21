import { useCallback, useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  type MemoryOverview,
  type MemoryRepairFilter,
  type MemoryRepairPreview,
  type MemoryRepairTarget,
  type MemoryUpgradePreview,
  type MemoryUpgradeReport,
  memoryApi,
} from "@/lib/memory-api"

import {
  badge,
  isAbortError,
  useConfirmDialog,
  useMemoryT,
} from "../memory-shared"

export function RepairTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const { confirm, dialog: confirmDialog } = useConfirmDialog()
  const [overview, setOverview] = useState<MemoryOverview | null>(null)
  const [filter, setFilter] = useState<MemoryRepairFilter>({ status: "active" })
  const [target, setTarget] = useState<MemoryRepairTarget>({
    realm: "fictional",
    layer: "procedural",
  })
  const [preview, setPreview] = useState<MemoryRepairPreview | null>(null)
  const [previewFilter, setPreviewFilter] = useState<MemoryRepairFilter | null>(
    null,
  )
  const previewRequestSeq = useRef(0)
  const [upgradePreview, setUpgradePreview] =
    useState<MemoryUpgradePreview | null>(null)
  const [upgradeReport, setUpgradeReport] =
    useState<MemoryUpgradeReport | null>(null)
  const [upgrading, setUpgrading] = useState(false)
  const [result, setResult] = useState<{
    updated: number
    backup: string
  } | null>(null)
  const [loading, setLoading] = useState(false)
  const overviewAbortRef = useRef<AbortController | null>(null)
  const overviewSeqRef = useRef(0)
  const upgradeAbortRef = useRef<AbortController | null>(null)
  const upgradeSeqRef = useRef(0)

  const loadOverview = useCallback(() => {
    overviewAbortRef.current?.abort()
    const controller = new AbortController()
    overviewAbortRef.current = controller
    const seq = ++overviewSeqRef.current
    memoryApi
      .overview(controller.signal)
      .then((nextOverview) => {
        if (controller.signal.aborted || seq !== overviewSeqRef.current) return
        setOverview(nextOverview)
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== overviewSeqRef.current
        ) {
          return
        }
        onError((e as Error).message)
      })
  }, [onError])

  const loadUpgradePreview = useCallback(() => {
    upgradeAbortRef.current?.abort()
    const controller = new AbortController()
    upgradeAbortRef.current = controller
    const seq = ++upgradeSeqRef.current
    memoryApi
      .upgradePreview(controller.signal)
      .then((nextPreview) => {
        if (controller.signal.aborted || seq !== upgradeSeqRef.current) return
        setUpgradePreview(nextPreview)
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== upgradeSeqRef.current
        ) {
          return
        }
        onError((e as Error).message)
      })
  }, [onError])

  useEffect(() => {
    loadOverview()
    loadUpgradePreview()
    return () => {
      overviewAbortRef.current?.abort()
      upgradeAbortRef.current?.abort()
    }
  }, [loadOverview, loadUpgradePreview])

  const applyUpgrade = () => {
    if (!upgradePreview?.can_complete) return
    const legacy = upgradePreview.legacy_cleanup_jobs?.length ?? 0
    confirm(
      mt("repair.upgradeConfirm", {
        legacy: legacy ? mt("repair.upgradeLegacyPart", { count: legacy }) : "",
      }),
      () => {
        setUpgrading(true)
        memoryApi
          .upgradeApply()
          .then((r) => {
            setUpgradeReport(r)
            onNotice(
              r.restart_required
                ? mt("repair.upgradeDoneRestart", { backup: r.backup })
                : r.ready
                  ? mt("repair.upgradeDone", { backup: r.backup })
                  : mt("repair.upgradeBlocked"),
            )
            loadOverview()
            loadUpgradePreview()
          })
          .catch((e: Error) => onError(e.message))
          .finally(() => setUpgrading(false))
      },
    )
  }

  const setFilterField = (key: keyof MemoryRepairFilter, value: string) => {
    previewRequestSeq.current += 1
    setLoading(false)
    setFilter({ ...filter, [key]: value })
    setPreview(null)
    setPreviewFilter(null)
    setResult(null)
  }

  const setTargetField = (key: keyof MemoryRepairTarget, value: string) => {
    setTarget({ ...target, [key]: value })
    setResult(null)
  }

  const previewRepair = () => {
    const requestSeq = previewRequestSeq.current + 1
    previewRequestSeq.current = requestSeq
    const snapshotFilter = { ...filter }
    setLoading(true)
    memoryApi
      .repairPreview(snapshotFilter)
      .then((nextPreview) => {
        if (requestSeq !== previewRequestSeq.current) return
        setPreview(nextPreview)
        setPreviewFilter(snapshotFilter)
      })
      .catch((e: Error) => {
        if (requestSeq !== previewRequestSeq.current) return
        onError(e.message)
      })
      .finally(() => {
        if (requestSeq === previewRequestSeq.current) {
          setLoading(false)
        }
      })
  }

  const applyRepair = () => {
    if (!preview || !previewFilter || preview.count === 0 || loading) return
    confirm(
      mt("repair.confirm", {
        count: preview.count,
        realm: target.realm,
        layer: target.layer,
      }),
      () => {
        setLoading(true)
        memoryApi
          .repairApply(previewFilter, target, {
            filter_fingerprint: preview.filter_fingerprint,
            expected_count: preview.count,
            expected_revision: preview.revision,
          })
          .then((r) => {
            setResult(r)
            setPreview(null)
            setPreviewFilter(null)
            onNotice(
              mt("repair.done", { updated: r.updated, backup: r.backup }),
            )
            loadOverview()
          })
          .catch((e: Error) => onError(e.message))
          .finally(() => setLoading(false))
      },
    )
  }

  const stats = [
    { label: mt("overview.totalEntries"), value: overview?.total ?? 0 },
    { label: mt("overview.active"), value: overview?.active ?? 0 },
    { label: mt("overview.pendingReview"), value: overview?.pending ?? 0 },
    { label: mt("overview.archived"), value: overview?.archived ?? 0 },
    {
      label: mt("overview.dbSize"),
      value: `${Math.round((overview?.db_size ?? 0) / 1024)} KB`,
    },
  ]

  return (
    <div className="flex flex-col gap-4">
      <div className="rounded-lg border p-4">
        <h2 className="text-sm font-semibold">{mt("repair.upgradeTitle")}</h2>
        <p className="text-muted-foreground mt-1 text-sm">
          {mt("repair.upgradeDescription")}
        </p>
        {!upgradePreview ? (
          <p className="text-muted-foreground mt-3 text-sm">
            {mt("repair.checking")}
          </p>
        ) : (
          <>
            <div className="mt-3 flex flex-wrap gap-2 text-xs">
              <span className="rounded-md border px-2 py-1">
                Schema {upgradePreview.from_schema_version} →{" "}
                {upgradePreview.target_schema_version}
              </span>
              <span className="rounded-md border px-2 py-1">
                {mt("repair.defaultDomainMissing")}:{" "}
                {upgradePreview.default_domain_missing
                  ? mt("common.yes")
                  : mt("common.no")}
              </span>
              <span className="rounded-md border px-2 py-1">
                {mt("repair.orphanEntries")}: {upgradePreview.orphan_entries}
              </span>
              <span className="rounded-md border px-2 py-1">
                {mt("repair.legacyCleanupJobs")}:{" "}
                {upgradePreview.legacy_cleanup_jobs?.length ?? 0}
              </span>
              <span className="rounded-md border px-2 py-1">
                ledger:{" "}
                {upgradePreview.ledger_ready
                  ? mt("common.ok")
                  : mt("common.blocked")}
              </span>
            </div>
            <div className="mt-3 flex flex-col gap-1 text-sm">
              {upgradePreview.steps.map((step, index) => (
                <div key={step.code} className="flex gap-2">
                  <span className="text-muted-foreground">{index + 1}.</span>
                  <span>
                    <strong>{step.title}</strong>
                    <span className="text-muted-foreground">
                      {" "}
                      — {step.detail}
                    </span>
                  </span>
                </div>
              ))}
            </div>
            {upgradePreview.blocking_reasons?.length ? (
              <div className="mt-3 rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs text-amber-700">
                {mt("repair.manualBlockers")}
                {upgradePreview.blocking_reasons.join(" · ")}
              </div>
            ) : (
              <p className="mt-3 text-xs text-emerald-600">
                {mt("repair.allBlockersHandled")}
              </p>
            )}
            {(upgradePreview.legacy_cleanup_jobs?.length ?? 0) > 0 && (
              <p className="mt-2 text-xs text-amber-700">
                {mt("repair.legacyCloseNote")}
              </p>
            )}
            <Button
              className="mt-3"
              disabled={!upgradePreview.can_complete || upgrading}
              onClick={applyUpgrade}
            >
              {upgrading
                ? mt("repair.upgrading")
                : mt("repair.completeUpgrade")}
            </Button>
          </>
        )}
        {upgradeReport && (
          <div className="mt-3 rounded-md border p-3 text-xs">
            <div>
              {mt("repair.upgradeStatus", {
                status: upgradeReport.ready
                  ? mt("repair.ready")
                  : mt("repair.blocked"),
                schema: upgradeReport.schema_version,
                closed: upgradeReport.closed_legacy_jobs,
              })}
            </div>
            <div className="mt-1 break-all">
              {mt("repair.backup", { backup: upgradeReport.backup })}
            </div>
            {upgradeReport.restart_required && (
              <div className="mt-2 rounded border border-amber-500/40 bg-amber-500/10 p-2 text-amber-700">
                {mt("repair.restartRequired")}
                <code className="ml-1">
                  systemctl --user restart picoclaw picoclaw-launcher
                </code>
              </div>
            )}
            {upgradeReport.residual_risk && (
              <div className="mt-2 text-amber-700">
                {upgradeReport.residual_message}
              </div>
            )}
          </div>
        )}
      </div>

      <div className="rounded-lg border p-4">
        <h2 className="text-sm font-semibold">{mt("repair.title")}</h2>
        <p className="text-muted-foreground mt-1 text-sm">
          {mt("repair.description")}
        </p>
        <div className="mt-3 grid grid-cols-2 gap-2 md:grid-cols-5">
          {stats.map((s) => (
            <div key={s.label} className="rounded-md border p-3">
              <div className="text-muted-foreground text-xs">{s.label}</div>
              <div className="mt-1 text-lg font-semibold">{s.value}</div>
            </div>
          ))}
        </div>
      </div>

      <div className="grid gap-4 lg:grid-cols-[1fr_320px]">
        <div className="rounded-lg border p-4">
          <h3 className="text-sm font-semibold">{mt("repair.filterTitle")}</h3>
          <div className="mt-3 grid gap-2 sm:grid-cols-2">
            <select
              className="h-9 rounded-md border bg-transparent px-2 text-sm"
              value={filter.realm || ""}
              disabled={loading}
              onChange={(e) => setFilterField("realm", e.target.value)}
            >
              <option value="">{mt("repair.allRealms")}</option>
              <option value="real">real</option>
              <option value="fictional">fictional</option>
              <option value="work">work</option>
              <option value="unknown">unknown</option>
            </select>
            <select
              className="h-9 rounded-md border bg-transparent px-2 text-sm"
              value={filter.layer || ""}
              disabled={loading}
              onChange={(e) => setFilterField("layer", e.target.value)}
            >
              <option value="">{mt("repair.allLayers")}</option>
              <option value="persona">persona</option>
              <option value="profile">profile</option>
              <option value="relationship">relationship</option>
              <option value="episodic">episodic</option>
              <option value="procedural">procedural</option>
              <option value="boundary">boundary</option>
            </select>
            <select
              className="h-9 rounded-md border bg-transparent px-2 text-sm"
              value={filter.status || ""}
              disabled={loading}
              onChange={(e) => setFilterField("status", e.target.value)}
            >
              <option value="active">active</option>
              <option value="pending_review">pending_review</option>
              <option value="superseded">superseded</option>
              <option value="archived">archived</option>
              <option value="all">{mt("repair.allStatuses")}</option>
            </select>
            <select
              className="h-9 rounded-md border bg-transparent px-2 text-sm"
              value={filter.audience || ""}
              disabled={loading}
              onChange={(e) => setFilterField("audience", e.target.value)}
            >
              <option value="">{mt("repair.allAudiences")}</option>
              <option value="all">all</option>
              <option value="private">private</option>
            </select>
          </div>
          <Input
            className="mt-2"
            placeholder={mt("repair.searchPlaceholder")}
            value={filter.query || ""}
            disabled={loading}
            onChange={(e) => setFilterField("query", e.target.value)}
          />
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <Button
              variant="outline"
              onClick={previewRepair}
              disabled={loading}
            >
              {mt("repair.previewMatches")}
            </Button>
            {preview && (
              <span className="text-muted-foreground text-sm">
                {mt("repair.matchedCount", { count: preview.count })}
              </span>
            )}
          </div>

          {preview && preview.entries.length > 0 && (
            <div className="mt-3 max-h-64 overflow-auto rounded-md border">
              <table className="w-full text-left text-xs">
                <thead className="bg-muted sticky top-0">
                  <tr>
                    <th className="p-2">{mt("common.content")}</th>
                    <th className="p-2">{mt("common.category")}</th>
                    <th className="p-2">{mt("common.status")}</th>
                  </tr>
                </thead>
                <tbody>
                  {preview.entries.map((e) => (
                    <tr key={e.id} className="border-t">
                      <td className="max-w-[360px] truncate p-2">{e.text}</td>
                      <td className="p-2">
                        <div className="flex gap-1">
                          {badge(e.realm)}
                          {badge(e.layer)}
                          {badge(e.audience)}
                        </div>
                      </td>
                      <td className="p-2">{badge(e.status)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {preview && preview.entries.length === 0 && (
            <p className="text-muted-foreground mt-3 text-sm">
              {mt("repair.noMatches")}
            </p>
          )}
        </div>

        <div className="rounded-lg border p-4">
          <h3 className="text-sm font-semibold">{mt("repair.targetTitle")}</h3>
          <div className="mt-3 flex flex-col gap-2">
            <label className="text-muted-foreground text-xs">
              realm
              <select
                className="text-foreground mt-1 h-9 w-full rounded-md border bg-transparent px-2 text-sm"
                value={target.realm}
                onChange={(e) => setTargetField("realm", e.target.value)}
              >
                <option value="real">real</option>
                <option value="fictional">fictional</option>
                <option value="work">work</option>
                <option value="unknown">unknown</option>
              </select>
            </label>
            <label className="text-muted-foreground text-xs">
              layer
              <select
                className="text-foreground mt-1 h-9 w-full rounded-md border bg-transparent px-2 text-sm"
                value={target.layer}
                onChange={(e) => setTargetField("layer", e.target.value)}
              >
                <option value="persona">persona</option>
                <option value="profile">profile</option>
                <option value="relationship">relationship</option>
                <option value="episodic">episodic</option>
                <option value="procedural">procedural</option>
                <option value="boundary">boundary</option>
              </select>
            </label>
            <label className="text-muted-foreground text-xs">
              audience
              <select
                className="text-foreground mt-1 h-9 w-full rounded-md border bg-transparent px-2 text-sm"
                value={target.audience || ""}
                onChange={(e) => setTargetField("audience", e.target.value)}
              >
                <option value="">{mt("repair.keepAudience")}</option>
                <option value="all">all</option>
                <option value="private">private</option>
              </select>
            </label>
          </div>
          <Button
            className="mt-4 w-full"
            onClick={applyRepair}
            disabled={loading || !preview || preview.count === 0}
          >
            {mt("repair.apply")}
          </Button>
          {result && (
            <p className="mt-3 text-xs break-all text-emerald-600">
              {mt("repair.done", {
                updated: result.updated,
                backup: result.backup,
              })}
            </p>
          )}
          <p className="text-muted-foreground mt-3 text-xs">
            {mt("repair.hint")}
          </p>
        </div>
      </div>
      {confirmDialog}
    </div>
  )
}
