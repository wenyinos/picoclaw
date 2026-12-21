import { IconRefresh } from "@tabler/icons-react"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { useTranslation } from "react-i18next"

import { getModels } from "@/api/models"
import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { useGateway } from "@/hooks/use-gateway"
import {
  type CompanionMoodState,
  type FullRestoreReport,
  type FullRestoreStatus,
  type MemoryBackupInfo,
  type MemoryChangePlan,
  type MemoryCluster,
  type MemoryCommitment,
  type MemoryDomain,
  type MemoryDomainRoute,
  type MemoryEntry,
  type MemoryJob,
  type MemoryLedgerHealth,
  type MemoryMigrationReport,
  type MemoryMigrationStatus,
  type MemoryOverview,
  type MemoryRecoveryStatus,
  type MemoryRepairFilter,
  type MemoryRepairPreview,
  type MemoryRepairTarget,
  type MemoryRestoreStatus,
  type MemorySettings,
  type MemorySummaryVersion,
  type MemoryUpgradePreview,
  type MemoryUpgradeReport,
  type Persona,
  type RelationshipEvidence,
  type RelationshipStageCandidate,
  type RelationshipStageValue,
  type RelationshipValue,
  type RestoreReport,
  memoryApi,
} from "@/lib/memory-api"
import { showSaveSuccessOrRestartToast } from "@/lib/restart-required"
import { refreshGatewayState } from "@/store/gateway"

const TABS = [
  "overview",
  "database",
  "entries",
  "review",
  "relationship",
  "governance",
  "settings",
] as const
type Tab = (typeof TABS)[number]

const TAB_LABEL_KEYS: Record<Tab, string> = {
  overview: "tabs.overview",
  database: "tabs.database",
  entries: "tabs.entries",
  review: "tabs.review",
  relationship: "tabs.relationship",
  governance: "tabs.governance",
  settings: "tabs.settings",
}

const TAB_DESCRIPTION_KEYS: Record<Tab, string> = {
  overview: "tabDescriptions.overview",
  database: "tabDescriptions.database",
  entries: "tabDescriptions.entries",
  review: "tabDescriptions.review",
  relationship: "tabDescriptions.relationship",
  governance: "tabDescriptions.governance",
  settings: "tabDescriptions.settings",
}

type MemoryTranslate = (
  key: string,
  values?: Record<string, string | number>,
) => string

function useMemoryT(): MemoryTranslate {
  const { t } = useTranslation()
  return (key, values) => String(t(`memory.${key}`, values))
}

const PAGE_SIZE = 100

function isAbortError(error: unknown): boolean {
  return (
    (error instanceof DOMException || error instanceof Error) &&
    error.name === "AbortError"
  )
}

function fmtDate(ms?: number) {
  if (!ms) return "-"
  return new Date(ms).toLocaleString()
}

function badge(value: string) {
  return (
    <span className="bg-muted text-muted-foreground inline-block max-w-full truncate rounded-full px-2 py-0.5 align-bottom text-[11px] whitespace-nowrap">
      {value}
    </span>
  )
}

function isBoundaryPlan(plan: MemoryChangePlan) {
  return plan.action === "boundary_add" || plan.action === "boundary_correct"
}

function boundaryPlanDetails(plan: MemoryChangePlan) {
  try {
    const parsed = JSON.parse(plan.payload || "{}") as Record<string, unknown>
    return {
      text: typeof parsed.text === "string" ? parsed.text : "",
      targetText:
        typeof parsed.target_text === "string" ? parsed.target_text : "",
    }
  } catch {
    return { text: "", targetText: "" }
  }
}

export function MemoryPage() {
  const mt = useMemoryT()
  const [tab, setTab] = useState<Tab>("overview")
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")
  const {
    state: gatewayState,
    canStart,
    restartRequired,
    restart,
    loading: gatewayLoading,
  } = useGateway()

  const handleRestartGateway = () => {
    if (gatewayLoading || gatewayState !== "running" || !canStart) return
    void restart()
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader title={mt("title")}>
        {restartRequired && (
          <Button
            variant="secondary"
            className="bg-amber-500/15 text-amber-700 hover:bg-amber-500/25 hover:text-amber-800 dark:text-amber-300"
            onClick={handleRestartGateway}
            disabled={gatewayLoading || gatewayState !== "running" || !canStart}
          >
            <IconRefresh className="size-4" />
            {gatewayState === "restarting"
              ? mt("settings.restarting")
              : mt("settings.restartGateway")}
          </Button>
        )}
      </PageHeader>

      <div className="min-h-0 flex-1 [scrollbar-gutter:stable] overflow-y-auto">
        <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 p-6">
          <p className="text-muted-foreground text-sm">{mt("description")}</p>

          <div className="flex flex-wrap gap-2 border-b pb-3">
            {TABS.map((t) => (
              <button
                key={t}
                onClick={() => setTab(t)}
                className={`rounded-md px-3 py-1.5 text-sm transition-colors ${
                  tab === t
                    ? "bg-primary text-primary-foreground"
                    : "hover:bg-muted"
                }`}
              >
                {mt(TAB_LABEL_KEYS[t])}
              </button>
            ))}
          </div>

          <p className="text-muted-foreground text-sm">
            {mt(TAB_DESCRIPTION_KEYS[tab])}
          </p>

          {error && (
            <div className="rounded-md bg-red-500/10 p-3 text-sm text-red-500">
              {error}
            </div>
          )}
          {notice && (
            <div className="rounded-md bg-emerald-500/10 p-3 text-sm text-emerald-600">
              {notice}
            </div>
          )}

          {tab === "overview" && <OverviewTab onError={setError} />}
          {tab === "database" && (
            <DatabaseTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "entries" && (
            <EntriesTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "review" && (
            <ReviewTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "relationship" && (
            <RelationshipTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "governance" && (
            <GovernanceTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "settings" && (
            <SettingsTab onError={setError} onNotice={setNotice} />
          )}
        </div>
      </div>
    </div>
  )
}

function DatabaseTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  return (
    <div className="flex flex-col gap-4">
      <div className="bg-muted/20 rounded-lg border p-4">
        <h2 className="text-sm font-semibold">{mt("database.title")}</h2>
        <p className="text-muted-foreground mt-1 text-sm">
          {mt("database.description")}
        </p>
      </div>
      <MigrationTab onError={onError} onNotice={onNotice} />
      <RepairTab onError={onError} onNotice={onNotice} />
    </div>
  )
}

function GovernanceTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const [health, setHealth] = useState<MemoryLedgerHealth | null>(null)
  const [recovery, setRecovery] = useState<MemoryRecoveryStatus | null>(null)
  const [plans, setPlans] = useState<MemoryChangePlan[]>([])
  const [jobStats, setJobStats] = useState<Record<string, number>>({})
  const [jobReceipts, setJobReceipts] = useState<
    Record<string, Record<string, number>>
  >({})
  const [jobs, setJobs] = useState<MemoryJob[]>([])
  const [domains, setDomains] = useState<MemoryDomain[]>([])
  const [commitments, setCommitments] = useState<MemoryCommitment[]>([])
  const [clusters, setClusters] = useState<MemoryCluster[]>([])
  const [summaries, setSummaries] = useState<
    Record<string, MemorySummaryVersion[]>
  >({})
  const loadAbortRef = useRef<AbortController | null>(null)
  const loadSeqRef = useRef(0)
  const summariesAbortRef = useRef<Map<string, AbortController>>(new Map())
  const summariesSeqRef = useRef<Map<string, number>>(new Map())

  const load = useCallback(async () => {
    loadAbortRef.current?.abort()
    const controller = new AbortController()
    loadAbortRef.current = controller
    const seq = ++loadSeqRef.current
    const [h, r, p, j, d, c, cl] = await Promise.all([
      memoryApi.ledgerHealth(controller.signal),
      memoryApi.recovery(controller.signal),
      memoryApi.plans("pending", controller.signal),
      memoryApi.jobs(controller.signal),
      memoryApi.domains(controller.signal),
      memoryApi.commitments(true, controller.signal),
      memoryApi.clusters(controller.signal),
    ])
    if (controller.signal.aborted || seq !== loadSeqRef.current) return
    setHealth(h)
    setRecovery(r)
    setPlans(p.plans)
    setJobs(j.jobs)
    setJobStats(j.stats)
    setJobReceipts(j.receipts ?? {})
    setDomains(d.domains)
    setCommitments(c.commitments)
    setClusters(cl.clusters)
  }, [])

  useEffect(() => {
    load().catch((e: unknown) => {
      if (isAbortError(e)) return
      onError((e as Error).message)
    })
    const summariesAborts = summariesAbortRef.current
    return () => {
      loadAbortRef.current?.abort()
      for (const controller of summariesAborts.values()) {
        controller.abort()
      }
      summariesAborts.clear()
    }
  }, [load, onError])

  const requeue = async (job: MemoryJob) => {
    if (
      !window.confirm(mt("governance.requeueConfirm", { jobID: job.job_id }))
    ) {
      return
    }
    try {
      const next = await memoryApi.requeueJob(job.job_id)
      onNotice(mt("governance.successorCreated", { jobID: next.job_id }))
      await load()
    } catch (e) {
      onError((e as Error).message)
    }
  }

  const approve = async (id: string) => {
    try {
      await memoryApi.approvePlan(id)
      onNotice(mt("governance.planExecuted", { id }))
      await load()
    } catch (e) {
      onError((e as Error).message)
    }
  }

  const reject = async (id: string) => {
    if (!window.confirm(mt("governance.rejectConfirm", { id }))) return
    try {
      await memoryApi.rejectPlan(id)
      onNotice(mt("governance.planRejected", { id }))
      await load()
    } catch (e) {
      onError((e as Error).message)
    }
  }

  const boundaryPlans = plans.filter(isBoundaryPlan)
  const otherPlans = plans.filter((p) => !isBoundaryPlan(p))

  const replay = async () => {
    try {
      const preview = await memoryApi.replayForgetPreview()
      const summary = mt("governance.replaySummary", {
        eligible: preview.eligible,
        removable: preview.entries_removable,
        blocked: preview.blocked,
        unapproved: preview.unapproved,
        unsupported: preview.unsupported,
      })
      if (preview.eligible === 0) {
        onNotice(mt("governance.noReplay", { summary }))
        return
      }
      if (!window.confirm(mt("governance.replayConfirm", { summary }))) {
        return
      }
      const r = await memoryApi.replayForget()
      onNotice(
        mt("governance.replayDone", {
          removed: r.removed,
          blocked: r.blocked,
          unapproved: r.unapproved,
          unsupported: r.unsupported,
        }),
      )
      await load()
    } catch (e) {
      onError((e as Error).message)
    }
  }

  const loadSummaries = async (clusterID: string) => {
    summariesAbortRef.current.get(clusterID)?.abort()
    const controller = new AbortController()
    summariesAbortRef.current.set(clusterID, controller)
    const seq = (summariesSeqRef.current.get(clusterID) ?? 0) + 1
    summariesSeqRef.current.set(clusterID, seq)
    try {
      const r = await memoryApi.summaries(clusterID, controller.signal)
      if (
        controller.signal.aborted ||
        seq !== summariesSeqRef.current.get(clusterID)
      ) {
        return
      }
      setSummaries((prev) => ({ ...prev, [clusterID]: r.summaries }))
    } catch (e) {
      if (
        isAbortError(e) ||
        controller.signal.aborted ||
        seq !== summariesSeqRef.current.get(clusterID)
      ) {
        return
      }
      onError((e as Error).message)
    }
  }

  const generate = async (clusterID: string) => {
    try {
      await memoryApi.generateSummary(clusterID)
      onNotice(mt("governance.summaryGenerated"))
      await loadSummaries(clusterID)
    } catch (e) {
      onError((e as Error).message)
    }
  }

  return (
    <div className="flex flex-col gap-6">
      <section className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("governance.recoveryTitle")}
        </h2>
        {!recovery ? (
          <p className="text-muted-foreground text-sm">
            {mt("common.loading")}
          </p>
        ) : recovery.ready ? (
          <p className="text-sm text-emerald-600">
            {mt("governance.recoveryReady")}
          </p>
        ) : (
          <div className="flex flex-col gap-2 text-sm">
            <p className="text-amber-600">{mt("governance.recoveryBlocked")}</p>
            <div className="text-muted-foreground text-xs break-all">
              {recovery.issues?.join(" · ") || mt("common.unknownIssue")}
            </div>
            <div className="grid grid-cols-2 gap-1 text-xs sm:grid-cols-4">
              <span>
                {mt("governance.pendingIntents")}: {recovery.pending_intents}
              </span>
              <span>
                {mt("governance.blockedIntents")}: {recovery.blocked_intents}
              </span>
              <span>
                {mt("governance.pendingCleanup")}: {recovery.pending_cleanup}
              </span>
              <span>
                {mt("governance.blockedCleanup")}: {recovery.blocked_cleanup}
              </span>
              <span>
                {mt("governance.cancelledCleanup")}: {recovery.inert_cleanup}
              </span>
              <span>
                {mt("governance.legacyClosed")}:{" "}
                {recovery.legacy_closed_cleanup}
              </span>
              <span>
                {mt("governance.orphanEntries")}: {recovery.orphan_entries}
              </span>
              <span>
                {mt("governance.schema")}:{" "}
                {recovery.schema_ready ? mt("common.ok") : mt("common.blocked")}
              </span>
              <span>
                {mt("governance.ledger")}:{" "}
                {recovery.ledger_ready ? mt("common.ok") : mt("common.blocked")}
              </span>
            </div>
          </div>
        )}
      </section>

      <section className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("governance.ledgerTitle")}
        </h2>
        {!health ? (
          <p className="text-muted-foreground text-sm">
            {mt("common.loading")}
          </p>
        ) : health.available ? (
          <div className="flex flex-col gap-2 text-sm">
            <div className="text-muted-foreground text-xs break-all">
              {health.path} · key {health.key_id}
            </div>
            <div>
              {mt("governance.ledgerPending", {
                count: health.pending ?? 0,
                uuid: health.ledger_uuid ?? "-",
              })}
            </div>
            <div className="text-muted-foreground text-xs">
              {mt("governance.ledgerNote")}
            </div>
            <div>
              <Button size="sm" variant="outline" onClick={replay}>
                {mt("governance.replayLedger")}
              </Button>
            </div>
          </div>
        ) : (
          <p className="text-sm text-red-500">
            {mt("governance.ledgerUnavailable", {
              reason: health.reason ?? mt("common.notOpened"),
            })}
          </p>
        )}
      </section>

      <section className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("governance.boundaryPlansTitle")}
        </h2>
        <p className="text-muted-foreground mb-3 text-xs">
          {mt("governance.boundaryPlansHint")}
        </p>
        {boundaryPlans.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {mt("governance.noBoundaryPlans")}
          </p>
        ) : (
          <div className="flex flex-col gap-2">
            {boundaryPlans.map((p) => {
              const details = boundaryPlanDetails(p)
              return (
                <div key={p.plan_id} className="rounded-md border p-3 text-sm">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="truncate">
                        {p.action === "boundary_add"
                          ? mt("governance.boundaryAdd")
                          : mt("governance.boundaryCorrect")}
                        {p.target_id ? ` → ${p.target_id}` : ""}
                      </div>
                      <div className="text-muted-foreground text-xs">
                        {mt("governance.expectedRevision", {
                          revision: p.expected_revision,
                          date: fmtDate(p.expires_at),
                        })}
                      </div>
                    </div>
                    <div className="flex gap-2">
                      <Button size="sm" onClick={() => approve(p.plan_id)}>
                        {mt("governance.approveExecute")}
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => reject(p.plan_id)}
                      >
                        {mt("governance.rejectPlan")}
                      </Button>
                    </div>
                  </div>
                  {details.targetText && (
                    <p className="text-muted-foreground mt-2 text-xs whitespace-pre-wrap">
                      {mt("governance.boundaryTargetText", {
                        text: details.targetText,
                      })}
                    </p>
                  )}
                  <p className="mt-2 text-sm whitespace-pre-wrap">
                    {mt("governance.boundaryProposedText", {
                      text: details.text || "-",
                    })}
                  </p>
                </div>
              )
            })}
          </div>
        )}
      </section>

      <section className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("governance.plansTitle")}
        </h2>
        {otherPlans.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {mt("governance.noPlans")}
          </p>
        ) : (
          <div className="flex flex-col gap-2">
            {otherPlans.map((p) => (
              <div
                key={p.plan_id}
                className="flex flex-wrap items-center justify-between gap-2 rounded-md border p-2 text-sm"
              >
                <div className="min-w-0">
                  <div className="truncate">
                    {p.action} → {p.target_id}
                  </div>
                  <div className="text-muted-foreground text-xs">
                    {mt("governance.expectedRevision", {
                      revision: p.expected_revision,
                      date: fmtDate(p.expires_at),
                    })}
                  </div>
                </div>
                <Button size="sm" onClick={() => approve(p.plan_id)}>
                  {mt("governance.approveExecute")}
                </Button>
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("governance.jobsTitle")}
        </h2>
        <div className="flex flex-wrap gap-2 text-sm">
          {Object.keys(jobStats).length === 0 ? (
            <span className="text-muted-foreground">
              {mt("governance.noJobs")}
            </span>
          ) : (
            Object.entries(jobStats).map(([state, n]) => (
              <span key={state} className="rounded-md border px-2 py-1">
                {state}: {n}
              </span>
            ))
          )}
        </div>
        {jobs.length > 0 && (
          <div className="mt-3 flex flex-col gap-2 text-sm">
            {jobs.map((job) => (
              <div key={job.job_id} className="rounded-md border p-2">
                <div className="break-all">
                  {mt("governance.jobLine", {
                    kind: job.kind,
                    state: job.state,
                    attempts: job.attempts,
                  })}
                </div>
                <div className="text-muted-foreground text-xs break-all">
                  {job.job_id}
                  {job.last_error ? ` · ${job.last_error}` : ""}
                </div>
                {jobReceipts[job.job_id] && (
                  <div className="text-muted-foreground mt-1 flex flex-wrap gap-2 text-xs">
                    {Object.entries(jobReceipts[job.job_id]).map(
                      ([state, count]) => (
                        <span
                          key={state}
                          className="rounded border px-1.5 py-0.5"
                        >
                          {state}: {count}
                        </span>
                      ),
                    )}
                  </div>
                )}
                {["blocked", "cancelled", "failed"].includes(job.state) && (
                  <Button
                    className="mt-2"
                    size="sm"
                    variant="outline"
                    onClick={() => requeue(job)}
                  >
                    {mt("governance.createSuccessor")}
                  </Button>
                )}
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("governance.domainsTitle")}
        </h2>
        {domains.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {mt("governance.noDomains")}
          </p>
        ) : (
          <div className="flex flex-col gap-1 text-sm">
            {domains.map((d) => (
              <div key={d.domain_id} className="flex justify-between gap-2">
                <span className="truncate">{d.domain_id}</span>
                <span className="text-muted-foreground text-xs">
                  {d.status} · epoch {d.policy_epoch}
                </span>
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("governance.commitmentsTitle")}
        </h2>
        {commitments.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {mt("governance.noCommitments")}
          </p>
        ) : (
          <div className="flex flex-col gap-1 text-sm">
            {commitments.map((c) => (
              <div key={c.id} className="flex justify-between gap-2">
                <span className="truncate">{c.text}</span>
                <span className="text-muted-foreground text-xs">
                  {c.status} · {fmtDate(c.due_at)}
                </span>
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("governance.summariesTitle")}
        </h2>
        {clusters.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {mt("governance.noClusters")}
          </p>
        ) : (
          <div className="flex flex-col gap-3">
            {clusters.map((c) => (
              <div key={c.id} className="rounded-md border p-3 text-sm">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="truncate font-medium">{c.title}</div>
                    <div className="text-muted-foreground text-xs">
                      {c.id} ·{" "}
                      {mt("governance.generation", {
                        count: c.generation ?? 1,
                      })}
                    </div>
                  </div>
                  <div className="flex gap-2">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => loadSummaries(c.id)}
                    >
                      {mt("governance.viewSummary")}
                    </Button>
                    <Button size="sm" onClick={() => generate(c.id)}>
                      {mt("governance.generateSummary")}
                    </Button>
                  </div>
                </div>
                {(summaries[c.id] ?? []).length > 0 && (
                  <div className="mt-2 flex flex-col gap-1">
                    {(summaries[c.id] ?? []).map((s) => (
                      <div key={s.id} className="text-xs">
                        <span className="text-muted-foreground">
                          v{s.version} · {s.status}
                        </span>{" "}
                        {s.summary}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  )
}

function OverviewTab({ onError }: { onError: (v: string) => void }) {
  const mt = useMemoryT()
  const [overview, setOverview] = useState<MemoryOverview | null>(null)
  const [relationship, setRelationship] = useState<RelationshipValue[]>([])
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const load = useCallback(() => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++requestSeqRef.current
    Promise.all([
      memoryApi.overview(controller.signal),
      memoryApi.relationship(controller.signal),
    ])
      .then(([o, r]) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setOverview(o)
        setRelationship(r.values || [])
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

  const cards = useMemo(
    () => [
      { label: mt("overview.totalEntries"), value: overview?.total ?? 0 },
      { label: mt("overview.active"), value: overview?.active ?? 0 },
      { label: mt("overview.pendingReview"), value: overview?.pending ?? 0 },
      { label: mt("overview.archived"), value: overview?.archived ?? 0 },
      {
        label: mt("overview.dbSize"),
        value: `${Math.round((overview?.db_size ?? 0) / 1024)} KB`,
      },
      { label: mt("overview.revision"), value: overview?.revision ?? 0 },
    ],
    [overview, mt],
  )

  return (
    <div className="flex flex-col gap-6">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3">
        {cards.map((c) => (
          <div key={c.label} className="rounded-lg border p-4">
            <div className="text-muted-foreground text-xs">{c.label}</div>
            <div className="mt-1 text-2xl font-semibold">{c.value}</div>
          </div>
        ))}
      </div>

      <div className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("overview.relationshipTitle")}
        </h2>
        {relationship.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {mt("overview.relationshipEmpty")}
          </p>
        ) : (
          <ul className="grid gap-2 text-sm md:grid-cols-2">
            {relationship.map((r) => (
              <li
                key={r.key}
                className="flex justify-between gap-3 border-b pb-1"
              >
                <span className="text-muted-foreground">{r.key}</span>
                <span className="font-medium">{r.value}</span>
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="flex gap-2">
        <Button variant="outline" onClick={load}>
          {mt("common.refresh")}
        </Button>
        <Button
          variant="outline"
          onClick={() =>
            memoryApi
              .compact()
              .then((r) =>
                alert(mt("overview.compactDone", { count: r.archived })),
              )
              .catch((e: Error) => onError(e.message))
          }
        >
          {mt("overview.compact")}
        </Button>
      </div>
    </div>
  )
}

function EntriesTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const [entries, setEntries] = useState<MemoryEntry[]>([])
  const [query, setQuery] = useState("")
  const [realm, setRealm] = useState("")
  const [layer, setLayer] = useState("")
  const [status, setStatus] = useState("")
  const [page, setPage] = useState(1)
  const [hasMore, setHasMore] = useState(false)
  const [loading, setLoading] = useState(false)
  const [selected, setSelected] = useState<MemoryEntry | null>(null)
  const [draft, setDraft] = useState("")
  const [importance, setImportance] = useState(0.7)
  const [predicate, setPredicate] = useState("")
  const [facet, setFacet] = useState("")
  const listRef = useRef<HTMLDivElement>(null)
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const loadPage = useCallback(
    (
      nextPage: number,
      filters: { query: string; realm: string; layer: string; status: string },
      scroll: boolean,
    ) => {
      abortRef.current?.abort()
      const controller = new AbortController()
      abortRef.current = controller
      const seq = ++requestSeqRef.current
      const targetPage = Math.max(1, nextPage)
      const params: Record<string, string> = {
        limit: String(PAGE_SIZE + 1),
        offset: String((targetPage - 1) * PAGE_SIZE),
      }
      if (filters.query) params.q = filters.query
      if (filters.realm) params.realm = filters.realm
      if (filters.layer) params.layer = filters.layer
      if (filters.status) params.status = filters.status

      setLoading(true)
      memoryApi
        .entries(params, controller.signal)
        .then((r) => {
          if (controller.signal.aborted || seq !== requestSeqRef.current) return
          const list = r.entries || []
          setEntries(list.slice(0, PAGE_SIZE))
          setHasMore(list.length > PAGE_SIZE)
          setPage(targetPage)
          if (scroll) {
            requestAnimationFrame(() =>
              listRef.current?.scrollIntoView({ block: "start" }),
            )
          }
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
        .finally(() => {
          if (seq === requestSeqRef.current) {
            setLoading(false)
          }
        })
    },
    [onError],
  )

  const load = (
    nextPage = page,
    filters: { query: string; realm: string; layer: string; status: string } = {
      query,
      realm,
      layer,
      status,
    },
    scroll = nextPage !== page,
  ) => {
    loadPage(nextPage, filters, scroll)
  }

  useEffect(() => {
    loadPage(1, { query: "", realm: "", layer: "", status: "" }, false)
    return () => {
      abortRef.current?.abort()
    }
  }, [loadPage])

  const select = (e: MemoryEntry) => {
    setSelected(e)
    setDraft(e.text)
    setImportance(e.importance)
    setPredicate(e.predicate || "")
    setFacet(e.facet || "")
  }

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_340px]">
      <div className="flex min-w-0 flex-col gap-3">
        <div className="flex flex-wrap gap-2">
          <Input
            placeholder={mt("entries.searchPlaceholder")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter")
                load(1, { query, realm, layer, status }, true)
            }}
            className="w-48"
          />
          <select
            className="h-9 rounded-md border bg-transparent px-2 text-sm"
            value={realm}
            onChange={(e) => {
              const value = e.target.value
              setRealm(value)
              load(1, { query, realm: value, layer, status }, true)
            }}
          >
            <option value="">{mt("entries.allRealms")}</option>
            <option value="real">real</option>
            <option value="fictional">fictional</option>
            <option value="work">work</option>
            <option value="unknown">unknown</option>
          </select>
          <select
            className="h-9 rounded-md border bg-transparent px-2 text-sm"
            value={layer}
            onChange={(e) => {
              const value = e.target.value
              setLayer(value)
              load(1, { query, realm, layer: value, status }, true)
            }}
          >
            <option value="">{mt("entries.allLayers")}</option>
            <option value="profile">profile</option>
            <option value="relationship">relationship</option>
            <option value="episodic">episodic</option>
            <option value="procedural">procedural</option>
            <option value="boundary">boundary</option>
          </select>
          <select
            className="h-9 rounded-md border bg-transparent px-2 text-sm"
            value={status}
            onChange={(e) => {
              const value = e.target.value
              setStatus(value)
              load(1, { query, realm, layer, status: value }, true)
            }}
          >
            <option value="">{mt("entries.allStatuses")}</option>
            <option value="active">active</option>
            <option value="pending_review">pending</option>
            <option value="superseded">superseded</option>
            <option value="archived">archived</option>
          </select>
          <Button
            variant="outline"
            onClick={() => load(1, { query, realm, layer, status }, true)}
            disabled={loading}
          >
            {mt("common.search")}
          </Button>
        </div>

        <div ref={listRef} className="overflow-x-auto rounded-lg border">
          <table className="w-full table-fixed text-left text-sm">
            <colgroup>
              <col className="w-[44%]" />
              <col className="w-[30%]" />
              <col className="w-[10%]" />
              <col className="w-[16%]" />
            </colgroup>
            <thead className="bg-muted sticky top-0 z-10">
              <tr>
                <th className="p-2">{mt("common.content")}</th>
                <th className="p-2">{mt("common.type")}</th>
                <th className="p-2">{mt("common.importance")}</th>
                <th className="p-2">{mt("common.status")}</th>
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr
                  key={e.id}
                  className="hover:bg-muted/40 cursor-pointer border-t"
                  onClick={() => select(e)}
                >
                  <td className="min-w-0 truncate p-2" title={e.text}>
                    {e.text}
                  </td>
                  <td className="min-w-0 p-2">
                    <div className="flex min-w-0 flex-wrap gap-1">
                      {badge(e.realm)}
                      {badge(e.layer)}
                      {e.predicate && e.predicate !== "待分类"
                        ? badge(e.predicate)
                        : null}
                      {e.facet ? badge(e.facet) : null}
                    </div>
                  </td>
                  <td className="p-2 whitespace-nowrap">
                    {e.importance.toFixed(2)}
                  </td>
                  <td className="p-2 whitespace-nowrap">{badge(e.status)}</td>
                </tr>
              ))}
              {entries.length === 0 && (
                <tr>
                  <td
                    className="text-muted-foreground p-4 text-center"
                    colSpan={4}
                  >
                    {loading ? mt("common.loading") : mt("entries.noMatches")}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
          <span className="text-muted-foreground">
            {loading
              ? mt("common.loading")
              : mt("common.pageSize", { size: PAGE_SIZE })}
          </span>
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => load(page - 1)}
              disabled={page <= 1 || loading}
            >
              {mt("common.previousPage")}
            </Button>
            <span className="min-w-16 text-center">
              {mt("common.pageNumber", { page })}
            </span>
            <Button
              variant="outline"
              size="sm"
              onClick={() => load(page + 1)}
              disabled={!hasMore || loading}
            >
              {mt("common.nextPage")}
            </Button>
          </div>
        </div>
      </div>

      <div className="min-w-0 self-start rounded-lg border p-4 lg:sticky lg:top-4 lg:max-h-[calc(100vh-2rem)] lg:overflow-y-auto lg:overscroll-contain">
        {!selected ? (
          <p className="text-muted-foreground text-sm">
            {mt("common.selectEntry")}
          </p>
        ) : (
          <div className="flex flex-col gap-3">
            <div className="text-muted-foreground text-xs">{selected.id}</div>
            <Textarea
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              className="min-h-32"
            />
            <label className="text-sm">
              {mt("common.importance")}
              <Input
                type="number"
                min={0}
                max={1}
                step={0.05}
                value={importance}
                onChange={(e) => setImportance(Number(e.target.value))}
                className="mt-1"
              />
            </label>
            <div className="grid grid-cols-2 gap-2">
              <label className="text-sm">
                predicate
                <Input
                  value={predicate}
                  onChange={(e) => setPredicate(e.target.value)}
                  className="mt-1"
                />
              </label>
              <label className="text-sm">
                facet
                <Input
                  value={facet}
                  onChange={(e) => setFacet(e.target.value)}
                  className="mt-1"
                />
              </label>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button
                onClick={() =>
                  memoryApi
                    .updateEntry(selected.id, {
                      text: draft,
                      importance,
                      predicate,
                      facet,
                    })
                    .then((e) => {
                      setSelected(e)
                      onNotice(mt("common.saved"))
                      load(page)
                    })
                    .catch((err: Error) => onError(err.message))
                }
              >
                {mt("common.save")}
              </Button>
              <Button
                variant="outline"
                onClick={() =>
                  memoryApi
                    .archiveEntry(selected.id)
                    .then(() => {
                      onNotice(mt("common.archived"))
                      setSelected(null)
                      load(page)
                    })
                    .catch((err: Error) => onError(err.message))
                }
              >
                {mt("common.archive")}
              </Button>
              <Button
                variant="outline"
                onClick={() =>
                  memoryApi
                    .restoreEntry(selected.id)
                    .then(() => {
                      onNotice(mt("common.restored"))
                      load(page)
                    })
                    .catch((err: Error) => onError(err.message))
                }
              >
                {mt("common.restore")}
              </Button>
            </div>
            <div className="text-muted-foreground text-xs">
              {mt("common.sourceUpdated", {
                source: selected.sources?.[0]?.source_type || "-",
                date: fmtDate(selected.updated_at),
              })}
            </div>
          </div>
        )}
      </div>
    </div>
  )
}

function ReviewTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const [entries, setEntries] = useState<MemoryEntry[]>([])
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const load = useCallback(() => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++requestSeqRef.current
    return memoryApi
      .review("pending", controller.signal)
      .then((r) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setEntries(r.entries || [])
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
    void load()
    return () => {
      abortRef.current?.abort()
    }
  }, [load])

  const resolve = (id: string, action: string) =>
    memoryApi
      .resolveReview(id, action)
      .then(() => {
        onNotice(mt("common.processed"))
        load()
      })
      .catch((e: Error) => onError(e.message))

  return (
    <div className="flex flex-col gap-3">
      <p className="text-muted-foreground text-sm">
        {mt("review.description")}
      </p>
      {entries.map((e) => (
        <div key={e.id} className="rounded-lg border p-4">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            {badge(e.realm)}
            {badge(e.layer)}
            <span className="text-muted-foreground">
              {fmtDate(e.created_at)}
            </span>
          </div>
          <p className="mt-2 text-sm">{e.text}</p>
          <div className="mt-3 flex flex-wrap gap-2">
            <Button size="sm" onClick={() => resolve(e.id, "approve")}>
              {mt("review.confirmReal")}
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => resolve(e.id, "approve_fictional")}
            >
              {mt("review.markFictional")}
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => resolve(e.id, "approve_work")}
            >
              {mt("review.markWork")}
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => resolve(e.id, "archive")}
            >
              {mt("review.ignore")}
            </Button>
          </div>
        </div>
      ))}
      {entries.length === 0 && (
        <p className="text-muted-foreground text-sm">{mt("review.empty")}</p>
      )}
    </div>
  )
}

const COMPANION_KEYS = new Set([
  "ai_mood",
  "relationship_evidence",
  "relationship_stage",
  "relationship_stage_candidate",
])

function parseRelationshipJSON<T>(raw?: string): T | null {
  if (!raw) return null
  try {
    return JSON.parse(raw) as T
  } catch {
    return null
  }
}

function relationshipStageKey(stage?: string): string {
  switch (stage) {
    case "familiar":
      return "relationship.stage.familiar"
    case "close":
      return "relationship.stage.close"
    case "dependent_risk":
      return "relationship.stage.dependentRisk"
    default:
      return "relationship.stage.acquaintance"
  }
}

function RelationshipTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const [values, setValues] = useState<RelationshipValue[]>([])
  const [key, setKey] = useState("ai_name")
  const [value, setValue] = useState("")
  const [personas, setPersonas] = useState<Persona[]>([])
  const [active, setActive] = useState<Persona | null>(null)
  const [personaName, setPersonaName] = useState("PicoClaw")
  const [personaContent, setPersonaContent] = useState("")
  const [personaRealm, setPersonaRealm] = useState("real")
  const [personaAudience, setPersonaAudience] = useState("private")
  const [personaScope, setPersonaScope] = useState("user")
  const [personaDomain, setPersonaDomain] = useState("")
  const [domains, setDomains] = useState<MemoryDomain[]>([])
  const [stage, setStage] = useState<RelationshipStageValue | null>(null)
  const [candidate, setCandidate] = useState<RelationshipStageCandidate | null>(
    null,
  )
  const [mood, setMood] = useState<CompanionMoodState | null>(null)
  const [evidence, setEvidence] = useState<RelationshipEvidence | null>(null)
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const load = useCallback(() => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++requestSeqRef.current
    memoryApi
      .relationship(controller.signal)
      .then((r) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        const next = r.values || []
        setValues(next)
        const byKey = new Map(next.map((v) => [v.key, v.value]))
        setStage(
          parseRelationshipJSON<RelationshipStageValue>(
            byKey.get("relationship_stage"),
          ),
        )
        setCandidate(
          parseRelationshipJSON<RelationshipStageCandidate>(
            byKey.get("relationship_stage_candidate"),
          ),
        )
        setMood(parseRelationshipJSON<CompanionMoodState>(byKey.get("ai_mood")))
        setEvidence(
          parseRelationshipJSON<RelationshipEvidence>(
            byKey.get("relationship_evidence"),
          ),
        )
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
    memoryApi
      .domains(controller.signal)
      .then((r) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setDomains(r.domains || [])
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== requestSeqRef.current
        ) {
          return
        }
        setDomains([])
      })
    memoryApi
      .persona(controller.signal)
      .then((r) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setPersonas(r.personas || [])
        setActive(r.active)
        if (r.active) {
          setPersonaName(r.active.name)
          setPersonaContent(r.active.content)
          setPersonaRealm(r.active.realm || "real")
          setPersonaAudience(r.active.audience || "private")
          setPersonaScope(r.active.scope || "user")
          setPersonaDomain(r.active.domain_id || "")
        }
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

  const updateStage = (action: Promise<unknown>) => {
    action
      .then(() => {
        onNotice(mt("relationship.stageUpdated"))
        load()
      })
      .catch((e: Error) => onError(e.message))
  }
  const userValues = values.filter((v) => !COMPANION_KEYS.has(v.key))

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <div className="flex flex-col gap-3 rounded-lg border p-4 lg:col-span-2">
        <h2 className="text-sm font-semibold">
          {mt("relationship.stageTitle")}
        </h2>
        <p className="text-sm">
          {mt("relationship.stageCurrent", {
            stage: mt(relationshipStageKey(stage?.stage)),
          })}
        </p>
        {stage?.stage === "dependent_risk" && (
          <p className="text-xs text-amber-700">
            {mt("relationship.protectiveHint")}
          </p>
        )}
        {candidate && !candidate.rejected_at && (
          <div className="rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs">
            <p>
              {mt("relationship.stageCandidate", {
                stage: mt(relationshipStageKey(candidate.stage)),
                score: Math.round(candidate.score),
              })}
            </p>
            <div className="mt-2 flex gap-2">
              <Button
                onClick={() =>
                  updateStage(memoryApi.confirmStage(candidate.evaluated_at))
                }
              >
                {mt("relationship.stageConfirm")}
              </Button>
              <Button
                onClick={() =>
                  updateStage(memoryApi.rejectStage(candidate.evaluated_at))
                }
              >
                {mt("relationship.stageReject")}
              </Button>
            </div>
          </div>
        )}
        <div className="flex flex-wrap gap-2">
          <Button onClick={() => updateStage(memoryApi.evaluateStage())}>
            {mt("relationship.stageEvaluate")}
          </Button>
          {stage?.stage === "dependent_risk" && (
            <Button
              onClick={() => updateStage(memoryApi.exitGuard("familiar"))}
            >
              {mt("relationship.exitGuard")}
            </Button>
          )}
          {mood && (
            <Button
              onClick={() =>
                updateStage(memoryApi.deleteRelationshipKey("ai_mood"))
              }
            >
              {mt("relationship.clearMood")}
            </Button>
          )}
        </div>
        <div className="text-muted-foreground flex flex-wrap gap-3 text-xs">
          {mood && (
            <span>
              {mt("relationship.moodLine", {
                valence: mood.valence.toFixed(2),
                energy: mood.energy.toFixed(2),
              })}
            </span>
          )}
          {evidence && (
            <span>
              {mt("relationship.evidenceLine", {
                days: evidence.active_days,
                messages: evidence.message_count,
              })}
            </span>
          )}
        </div>
      </div>
      <div className="flex flex-col gap-3 rounded-lg border p-4">
        <h2 className="text-sm font-semibold">{mt("relationship.title")}</h2>
        <ul className="flex flex-col gap-2 text-sm">
          {userValues.map((v) => (
            <li key={v.key} className="flex justify-between border-b pb-1">
              <span className="text-muted-foreground">{v.key}</span>
              <span>{v.value}</span>
            </li>
          ))}
          {userValues.length === 0 && (
            <li className="text-muted-foreground">
              {mt("relationship.empty")}
            </li>
          )}
        </ul>
        <div className="mt-2 flex gap-2">
          <Input
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={mt("relationship.keyPlaceholder")}
          />
          <Input
            value={value}
            onChange={(e) => setValue(e.target.value)}
            placeholder={mt("relationship.valuePlaceholder")}
          />
          <Button
            onClick={() =>
              memoryApi
                .setRelationship(key, value)
                .then(() => {
                  setValue("")
                  onNotice(mt("relationship.updated"))
                  load()
                })
                .catch((e: Error) => onError(e.message))
            }
          >
            {mt("common.save")}
          </Button>
        </div>
      </div>

      <div className="flex flex-col gap-3 rounded-lg border p-4">
        <h2 className="text-sm font-semibold">
          {mt("relationship.personaTitle")}
        </h2>
        <Input
          value={personaName}
          onChange={(e) => setPersonaName(e.target.value)}
        />
        <Textarea
          value={personaContent}
          onChange={(e) => setPersonaContent(e.target.value)}
          className="min-h-48"
          placeholder={mt("relationship.personaPlaceholder")}
        />
        <div className="grid grid-cols-3 gap-2">
          <label className="text-muted-foreground text-xs">
            realm
            <select
              className="text-foreground mt-1 h-9 w-full rounded-md border bg-transparent px-2 text-sm"
              value={personaRealm}
              onChange={(e) => setPersonaRealm(e.target.value)}
            >
              <option value="real">real</option>
              <option value="fictional">fictional</option>
              <option value="work">work</option>
            </select>
          </label>
          <label className="text-muted-foreground text-xs">
            audience
            <select
              className="text-foreground mt-1 h-9 w-full rounded-md border bg-transparent px-2 text-sm"
              value={personaAudience}
              onChange={(e) => setPersonaAudience(e.target.value)}
            >
              <option value="private">private</option>
              <option value="all">all</option>
            </select>
          </label>
          <label className="text-muted-foreground text-xs">
            scope
            <Input
              className="mt-1"
              value={personaScope}
              onChange={(e) => setPersonaScope(e.target.value)}
            />
          </label>
        </div>
        <label className="text-sm">
          {mt("relationship.personaDomain")}
          <select
            className="border-input bg-background mt-1 h-9 w-full rounded-md border px-3 text-sm"
            value={personaDomain}
            onChange={(e) => setPersonaDomain(e.target.value)}
          >
            <option value="">{mt("relationship.personaDomainDefault")}</option>
            {domains.map((d) => (
              <option key={d.domain_id} value={d.domain_id}>
                {d.domain_id}
              </option>
            ))}
          </select>
        </label>
        <div className="flex gap-2">
          <Button
            onClick={() =>
              memoryApi
                .savePersona(
                  personaName,
                  personaContent,
                  true,
                  personaRealm,
                  personaAudience,
                  personaScope,
                  personaDomain,
                )
                .then(() => {
                  onNotice(mt("relationship.personaSaved"))
                  load()
                })
                .catch((e: Error) => onError(e.message))
            }
          >
            {mt("relationship.saveEnable")}
          </Button>
          {active && (
            <span className="text-muted-foreground self-center text-xs">
              {mt("relationship.currentVersion", {
                version: active.version,
              })}
            </span>
          )}
        </div>
        {personas.length > 1 && (
          <div className="text-muted-foreground text-xs">
            {mt("relationship.historyVersions", {
              versions: personas.map((p) => `v${p.version}`).join(", "),
            })}
          </div>
        )}
      </div>
    </div>
  )
}

function MigrationTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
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
    if (!window.confirm(mt("migration.confirm"))) {
      return
    }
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
    </div>
  )
}

function RepairTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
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
    if (
      !window.confirm(
        mt("repair.upgradeConfirm", {
          legacy: legacy
            ? mt("repair.upgradeLegacyPart", { count: legacy })
            : "",
        }),
      )
    ) {
      return
    }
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
    if (
      !window.confirm(
        mt("repair.confirm", {
          count: preview.count,
          realm: target.realm,
          layer: target.layer,
        }),
      )
    ) {
      return
    }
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
        onNotice(mt("repair.done", { updated: r.updated, backup: r.backup }))
        loadOverview()
      })
      .catch((e: Error) => onError(e.message))
      .finally(() => setLoading(false))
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
    </div>
  )
}

function SettingsTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const { t } = useTranslation()
  const [settings, setSettings] = useState<MemorySettings | null>(null)
  const [modelNames, setModelNames] = useState<string[]>([])
  const [domains, setDomains] = useState<MemoryDomain[]>([])
  const [newDomain, setNewDomain] = useState("")
  const [pendingMigrations, setPendingMigrations] = useState<string[]>([])
  const [backfilling, setBackfilling] = useState(false)
  const [saving, setSaving] = useState(false)
  const [backups, setBackups] = useState<MemoryBackupInfo[]>([])
  const [fullBackups, setFullBackups] = useState<MemoryBackupInfo[]>([])
  const [restoreStatus, setRestoreStatus] =
    useState<MemoryRestoreStatus | null>(null)
  const [fullRestoreStatus, setFullRestoreStatus] =
    useState<FullRestoreStatus | null>(null)
  const [lastRestore, setLastRestore] = useState<RestoreReport | null>(null)
  const [lastFullRestore, setLastFullRestore] =
    useState<FullRestoreReport | null>(null)
  const [backupBusy, setBackupBusy] = useState(false)
  const [restoreMigrate, setRestoreMigrate] = useState(false)
  const [backupScope, setBackupScope] = useState<"memory" | "full">("memory")
  const backupsAbortRef = useRef<AbortController | null>(null)
  const backupsSeqRef = useRef(0)
  const migrationAbortRef = useRef<AbortController | null>(null)
  const migrationSeqRef = useRef(0)
  const domainsAbortRef = useRef<AbortController | null>(null)
  const domainsSeqRef = useRef(0)

  const reloadBackups = useCallback(() => {
    backupsAbortRef.current?.abort()
    const controller = new AbortController()
    backupsAbortRef.current = controller
    const seq = ++backupsSeqRef.current
    return memoryApi
      .backups(controller.signal)
      .then((res) => {
        if (controller.signal.aborted || seq !== backupsSeqRef.current) return
        setBackups(res.backups)
        setRestoreStatus(res.restore)
        setFullBackups(res.full_backups ?? [])
        setFullRestoreStatus(res.full_restore ?? null)
        setLastRestore(res.last_restore ?? null)
        setLastFullRestore(res.last_full_restore ?? null)
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== backupsSeqRef.current
        ) {
          return
        }
        onError((e as Error).message)
      })
  }, [onError])

  const reloadMigrationStatus = useCallback(() => {
    migrationAbortRef.current?.abort()
    const controller = new AbortController()
    migrationAbortRef.current = controller
    const seq = ++migrationSeqRef.current
    return memoryApi
      .migrationStatus(controller.signal)
      .then((status) => {
        if (controller.signal.aborted || seq !== migrationSeqRef.current) return
        setPendingMigrations(status.optional_migrations ?? [])
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== migrationSeqRef.current
        ) {
          return
        }
        setPendingMigrations([])
      })
  }, [])

  const reloadDomains = useCallback(() => {
    domainsAbortRef.current?.abort()
    const controller = new AbortController()
    domainsAbortRef.current = controller
    const seq = ++domainsSeqRef.current
    return memoryApi
      .domains(controller.signal)
      .then((res) => {
        if (controller.signal.aborted || seq !== domainsSeqRef.current) return
        setDomains(res.domains)
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== domainsSeqRef.current
        ) {
          return
        }
        setDomains([])
      })
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    let cancelled = false
    memoryApi
      .settings(controller.signal)
      .then((nextSettings) => {
        if (cancelled || controller.signal.aborted) return
        setSettings(nextSettings)
      })
      .catch((e: unknown) => {
        if (isAbortError(e) || cancelled || controller.signal.aborted) return
        onError((e as Error).message)
      })
    getModels()
      .then((res) => {
        if (cancelled) return
        setModelNames(res.models.map((m) => m.model_name).filter(Boolean))
      })
      .catch(() => {
        if (cancelled) return
        setModelNames([])
      })
    reloadDomains()
    reloadMigrationStatus()
    reloadBackups()
    return () => {
      cancelled = true
      controller.abort()
      backupsAbortRef.current?.abort()
      migrationAbortRef.current?.abort()
      domainsAbortRef.current?.abort()
    }
  }, [onError, reloadBackups, reloadDomains, reloadMigrationStatus])

  if (!settings)
    return (
      <p className="text-muted-foreground text-sm">{mt("common.loading")}</p>
    )

  const update = <K extends keyof MemorySettings>(
    key: K,
    value: MemorySettings[K],
  ) => setSettings({ ...settings, [key]: value })

  const updateRoutes = (routes: MemoryDomainRoute[]) =>
    update("domain_routes", routes)

  const patchRoute = (
    index: number,
    field: keyof MemoryDomainRoute,
    value: string,
  ) => {
    const routes = [...(settings.domain_routes ?? [])]
    routes[index] = { ...routes[index], [field]: value }
    updateRoutes(routes)
  }

  const runOptionalMigration = () => {
    if (!window.confirm(mt("settings.migrationConfirm"))) return
    memoryApi
      .migrationApply()
      .then(() => {
        reloadMigrationStatus()
        onNotice(mt("settings.migrationDone"))
      })
      .catch((e: Error) => onError(e.message))
  }

  const runEmbeddingBackfill = () => {
    if (backfilling) return
    setBackfilling(true)
    memoryApi
      .backfillEmbeddings()
      .then((result) => {
        onNotice(
          mt("settings.embeddingBackfillDone", {
            processed: result.processed,
            remaining: result.remaining,
          }),
        )
      })
      .catch((e: Error) => onError(e.message))
      .finally(() => setBackfilling(false))
  }

  const saveSettings = () => {
    if (saving) return
    setSaving(true)
    memoryApi
      .saveSettings(settings)
      .then(async () => {
        const gateway = await refreshGatewayState({ force: true })
        showSaveSuccessOrRestartToast(
          t,
          mt("settings.saved"),
          mt("title"),
          gateway?.restartRequired === true,
        )
      })
      .catch((e: Error) => onError(e.message))
      .finally(() => setSaving(false))
  }

  const createBackup = () => {
    if (backupBusy) return
    setBackupBusy(true)
    memoryApi
      .createBackup(backupScope)
      .then(async (res) => {
        await reloadBackups()
        const name = res.backup?.name ?? res.full_backup?.name ?? ""
        onNotice(
          mt(
            backupScope === "full"
              ? "settings.fullBackupCreated"
              : "settings.backupCreated",
            { name },
          ),
        )
      })
      .catch((e: Error) => onError(e.message))
      .finally(() => setBackupBusy(false))
  }

  const requestRestore = (name: string) => {
    if (backupBusy) return
    const confirmKey =
      backupScope === "full"
        ? "settings.fullRestoreConfirm"
        : "settings.restoreConfirm"
    if (!window.confirm(mt(confirmKey, { name }))) return
    setBackupBusy(true)
    memoryApi
      .restoreBackup(name, restoreMigrate, backupScope)
      .then(async () => {
        await reloadBackups()
        onNotice(
          mt(
            backupScope === "full"
              ? "settings.fullRestoreQueued"
              : "settings.restoreQueued",
          ),
        )
      })
      .catch((e: Error) => onError(e.message))
      .finally(() => setBackupBusy(false))
  }

  const cancelRestore = () => {
    if (backupBusy) return
    setBackupBusy(true)
    memoryApi
      .cancelRestore(backupScope)
      .then(async () => {
        await reloadBackups()
        onNotice(mt("settings.restoreCancelled"))
      })
      .catch((e: Error) => onError(e.message))
      .finally(() => setBackupBusy(false))
  }

  const createDomain = () => {
    const domainID = newDomain.trim()
    if (!domainID) return
    memoryApi
      .createDomain({ domain_id: domainID })
      .then(() => {
        setNewDomain("")
        reloadDomains()
        onNotice(mt("settings.domainCreated"))
      })
      .catch((e: Error) => onError(e.message))
  }

  const activeBackups = backupScope === "memory" ? backups : fullBackups
  const activeRestore =
    backupScope === "memory" ? restoreStatus : fullRestoreStatus
  const activeLast = backupScope === "memory" ? lastRestore : lastFullRestore

  return (
    <div className="flex max-w-2xl flex-col gap-4">
      <label className="flex items-center justify-between rounded-lg border p-3 text-sm">
        <span>{mt("settings.enable")}</span>
        <input
          type="checkbox"
          checked={settings.enabled}
          onChange={(e) => update("enabled", e.target.checked)}
        />
      </label>
      <label className="flex items-center justify-between rounded-lg border p-3 text-sm">
        <span>{mt("settings.autoExtract")}</span>
        <input
          type="checkbox"
          checked={settings.auto_extract}
          onChange={(e) => update("auto_extract", e.target.checked)}
        />
      </label>
      <label className="flex items-center justify-between rounded-lg border p-3 text-sm">
        <span>{mt("settings.injectFictional")}</span>
        <input
          type="checkbox"
          checked={settings.inject_fictional}
          onChange={(e) => update("inject_fictional", e.target.checked)}
        />
      </label>
      <label className="flex items-center justify-between rounded-lg border p-3 text-sm">
        <span>{mt("settings.reviewRequired")}</span>
        <input
          type="checkbox"
          checked={settings.review_required}
          onChange={(e) => update("review_required", e.target.checked)}
        />
      </label>
      <label className="text-sm">
        {mt("settings.budgetTokens")}
        <Input
          type="number"
          value={settings.budget_tokens ?? 1200}
          onChange={(e) => update("budget_tokens", Number(e.target.value))}
          className="mt-1"
        />
      </label>
      <div className="rounded-lg border p-3 text-sm">
        <div className="mb-1 font-medium">
          {mt("settings.channelVisibility")}
        </div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.channelVisibilityHint")}
        </p>
        <div className="flex flex-wrap gap-2">
          {(settings.available_channels ?? ["pico"]).map((ch) => {
            const excluded =
              settings.private_channel_exclusions?.includes(ch) ?? false
            return (
              <label
                key={ch}
                className="flex items-center gap-1.5 rounded-md border px-3 py-1.5"
              >
                <input
                  type="checkbox"
                  checked={!excluded}
                  onChange={(e) => {
                    const prev = settings.private_channel_exclusions ?? []
                    update(
                      "private_channel_exclusions",
                      e.target.checked
                        ? prev.filter((v) => v !== ch)
                        : [...prev, ch],
                    )
                  }}
                />
                <span>{ch}</span>
              </label>
            )
          })}
        </div>
      </div>
      <div className="rounded-lg border p-3 text-sm">
        <div className="mb-1 font-medium">
          {mt("settings.boundaryProposalChannels")}
        </div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.boundaryProposalChannelsHint")}
        </p>
        <div className="flex flex-wrap gap-2">
          {(settings.available_web_channels ?? ["pico"]).map((ch) => {
            const enabled = (
              settings.boundary_proposal_channels ?? ["pico"]
            ).includes(ch)
            return (
              <label
                key={ch}
                className="flex items-center gap-1.5 rounded-md border px-3 py-1.5"
              >
                <input
                  type="checkbox"
                  checked={enabled}
                  onChange={(e) => {
                    const prev = settings.boundary_proposal_channels ?? ["pico"]
                    update(
                      "boundary_proposal_channels",
                      e.target.checked
                        ? [...prev, ch]
                        : prev.filter((v) => v !== ch),
                    )
                  }}
                />
                <span>{ch}</span>
              </label>
            )
          })}
        </div>
      </div>
      <label className="text-sm">
        {mt("settings.episodicRetention")}
        <Input
          type="number"
          value={settings.episodic_retention_days ?? 365}
          onChange={(e) =>
            update("episodic_retention_days", Number(e.target.value))
          }
          className="mt-1"
        />
      </label>
      <div className="rounded-lg border p-3 text-sm">
        <div className="mb-1 font-medium">
          {mt("settings.llmExtractionTitle")}
        </div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.llmExtractionHint")}
        </p>
        <label className="flex items-center justify-between">
          <span>{mt("settings.llmExtraction")}</span>
          <input
            type="checkbox"
            checked={settings.llm_extraction_enabled ?? false}
            onChange={(e) => update("llm_extraction_enabled", e.target.checked)}
          />
        </label>
        <label className="mt-2 block">
          {mt("settings.extractModel")}
          <select
            className="border-input bg-background mt-1 h-9 w-full rounded-md border px-3 text-sm"
            value={settings.extract_model ?? ""}
            onChange={(e) => update("extract_model", e.target.value)}
          >
            <option value="">{mt("settings.extractModelAuto")}</option>
            {modelNames.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="rounded-lg border p-3 text-sm">
        <div className="mb-1 font-medium">
          {mt("settings.domainRoutesTitle")}
        </div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.domainRoutesHint")}
        </p>
        <div className="mb-2 flex items-center gap-2">
          <Input
            value={newDomain}
            placeholder={mt("settings.domainIdPlaceholder")}
            onChange={(e) => setNewDomain(e.target.value)}
          />
          <Button onClick={createDomain}>{mt("settings.domainCreate")}</Button>
        </div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.domainList")}:{" "}
          {domains.map((d) => d.domain_id).join(", ") || "-"}
        </p>
        {(settings.domain_routes ?? []).map((route, index) => (
          <div
            key={index}
            className="mb-2 grid grid-cols-[1fr_1fr_1fr_auto] items-center gap-1"
          >
            <Input
              value={route.channel ?? ""}
              placeholder="channel"
              onChange={(e) => patchRoute(index, "channel", e.target.value)}
            />
            <Input
              value={route.chat_id ?? ""}
              placeholder="chat_id"
              onChange={(e) => patchRoute(index, "chat_id", e.target.value)}
            />
            <select
              className="border-input bg-background h-9 rounded-md border px-2 text-sm"
              value={route.domain_id}
              onChange={(e) => patchRoute(index, "domain_id", e.target.value)}
            >
              <option value="">{mt("settings.domainIdPlaceholder")}</option>
              {domains.map((d) => (
                <option key={d.domain_id} value={d.domain_id}>
                  {d.domain_id}
                </option>
              ))}
            </select>
            <Button
              onClick={() =>
                updateRoutes(
                  (settings.domain_routes ?? []).filter(
                    (_route, i) => i !== index,
                  ),
                )
              }
            >
              {mt("settings.domainRemove")}
            </Button>
          </div>
        ))}
        <Button
          onClick={() =>
            updateRoutes([
              ...(settings.domain_routes ?? []),
              { channel: "", chat_id: "", domain_id: "" },
            ])
          }
        >
          {mt("settings.domainAddRoute")}
        </Button>
      </div>
      <div className="rounded-lg border p-3 text-sm">
        <div className="mb-1 font-medium">{mt("settings.semanticTitle")}</div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.semanticHint")}
        </p>
        <label className="flex items-center justify-between">
          <span>{mt("settings.semanticRetrieval")}</span>
          <input
            type="checkbox"
            checked={settings.semantic_retrieval_enabled ?? false}
            onChange={(e) =>
              update("semantic_retrieval_enabled", e.target.checked)
            }
          />
        </label>
        <label className="mt-2 block">
          {mt("settings.embeddingModel")}
          <select
            className="border-input bg-background mt-1 h-9 w-full rounded-md border px-3 text-sm"
            value={settings.embedding_model ?? ""}
            onChange={(e) => update("embedding_model", e.target.value)}
          >
            <option value="">{mt("settings.embeddingModelNone")}</option>
            {modelNames.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
        </label>
        <label className="mt-2 block">
          {mt("settings.semanticMinSimilarity")}
          <Input
            type="number"
            min={0}
            max={1}
            step={0.01}
            className="mt-1"
            value={settings.semantic_min_similarity ?? 0.5}
            onChange={(e) =>
              update("semantic_min_similarity", Number(e.target.value))
            }
          />
          <p className="text-muted-foreground mt-1 text-xs">
            {mt("settings.semanticMinSimilarityHint")}
          </p>
        </label>
        <label className="mt-2 block">
          {mt("settings.retrievalMinScore")}
          <Input
            type="number"
            min={0}
            max={1}
            step={0.01}
            className="mt-1"
            value={settings.retrieval_min_score ?? 0.12}
            onChange={(e) =>
              update("retrieval_min_score", Number(e.target.value))
            }
          />
          <p className="text-muted-foreground mt-1 text-xs">
            {mt("settings.retrievalMinScoreHint")}
          </p>
        </label>
        <div className="mt-3 rounded-md border p-2">
          <p className="text-muted-foreground text-xs">
            {mt("settings.embeddingBackfillHint")}
          </p>
          <Button
            className="mt-2"
            onClick={runEmbeddingBackfill}
            disabled={
              backfilling ||
              !settings.embedding_model ||
              pendingMigrations.includes("entry_embeddings") ||
              pendingMigrations.includes("entry_embedding_chunks")
            }
          >
            {backfilling
              ? mt("settings.embeddingBackfillRunning")
              : mt("settings.embeddingBackfill")}
          </Button>
        </div>
        {pendingMigrations.length > 0 && (
          <div className="mt-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-2">
            <p className="text-xs">
              {mt("settings.semanticMigrationHint", {
                items: pendingMigrations.join(", "),
              })}
            </p>
            <Button className="mt-2" onClick={runOptionalMigration}>
              {mt("settings.runMigration")}
            </Button>
          </div>
        )}
      </div>
      <div className="rounded-lg border p-3 text-sm">
        <div className="mb-1 font-medium">{mt("settings.proactiveTitle")}</div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.proactiveHint")}
        </p>
        <label className="flex items-center justify-between">
          <span>{mt("settings.proactiveRecall")}</span>
          <input
            type="checkbox"
            checked={settings.proactive_recall_enabled ?? false}
            onChange={(e) =>
              update("proactive_recall_enabled", e.target.checked)
            }
          />
        </label>
        <label className="mt-2 block">
          {mt("settings.proactiveSilenceHours")}
          <Input
            type="number"
            value={settings.proactive_silence_hours ?? 72}
            onChange={(e) =>
              update("proactive_silence_hours", Number(e.target.value))
            }
            className="mt-1"
          />
        </label>
        <label className="mt-2 block">
          {mt("settings.proactiveDailyLimit")}
          <Input
            type="number"
            value={settings.proactive_daily_limit ?? 3}
            onChange={(e) =>
              update("proactive_daily_limit", Number(e.target.value))
            }
            className="mt-1"
          />
        </label>
        <label className="mt-2 block">
          {mt("settings.proactiveCooldown")}
          <Input
            type="number"
            value={settings.proactive_topic_cooldown_days ?? 3}
            onChange={(e) =>
              update("proactive_topic_cooldown_days", Number(e.target.value))
            }
            className="mt-1"
          />
        </label>
      </div>
      <div className="rounded-lg border p-3 text-sm">
        <div className="mb-1 font-medium">{mt("settings.companionTitle")}</div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.companionHint")}
        </p>
        <label className="flex items-center justify-between">
          <span>{mt("settings.companionMood")}</span>
          <input
            type="checkbox"
            checked={settings.companion_mood_enabled ?? false}
            onChange={(e) => update("companion_mood_enabled", e.target.checked)}
          />
        </label>
        <label className="mt-2 block">
          {mt("settings.companionMoodHalfLife")}
          <Input
            type="number"
            min={1}
            max={72}
            value={settings.companion_mood_half_life_hours ?? 12}
            onChange={(e) =>
              update("companion_mood_half_life_hours", Number(e.target.value))
            }
            className="mt-1"
          />
        </label>
        <label className="mt-2 flex items-center justify-between">
          <span>{mt("settings.relationshipStage")}</span>
          <input
            type="checkbox"
            checked={settings.relationship_stage_enabled ?? false}
            onChange={(e) =>
              update("relationship_stage_enabled", e.target.checked)
            }
          />
        </label>
        <label className="mt-2 flex items-center justify-between">
          <span>{mt("settings.narrative")}</span>
          <input
            type="checkbox"
            checked={settings.narrative_enabled ?? false}
            onChange={(e) => update("narrative_enabled", e.target.checked)}
          />
        </label>
      </div>
      <Button onClick={saveSettings} disabled={saving}>
        {saving ? mt("settings.saving") : mt("settings.save")}
      </Button>
      <p className="text-muted-foreground text-xs">{mt("settings.saveHint")}</p>

      <div className="rounded-lg border p-3 text-sm">
        <div className="mb-1 font-medium">{mt("settings.backupTitle")}</div>
        <div className="mb-2 flex flex-wrap gap-2">
          <Button
            size="sm"
            variant={backupScope === "memory" ? "default" : "outline"}
            onClick={() => setBackupScope("memory")}
          >
            {mt("settings.backupScopeMemory")}
          </Button>
          <Button
            size="sm"
            variant={backupScope === "full" ? "default" : "outline"}
            onClick={() => setBackupScope("full")}
          >
            {mt("settings.backupScopeFull")}
          </Button>
        </div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt(
            backupScope === "full"
              ? "settings.fullBackupHint"
              : "settings.backupHint",
          )}
        </p>
        <div className="mb-3 grid grid-cols-2 gap-2">
          <label className="text-xs">
            {mt("settings.backupRetention")}
            <Input
              type="number"
              min={1}
              max={20}
              className="mt-1"
              value={settings.backup_retention || 2}
              onChange={(e) =>
                update("backup_retention", Number(e.target.value))
              }
            />
          </label>
          <label className="text-xs">
            {mt("settings.backupIntervalHours")}
            <Input
              type="number"
              min={1}
              max={720}
              className="mt-1"
              value={settings.backup_interval_hours || 24}
              onChange={(e) =>
                update("backup_interval_hours", Number(e.target.value))
              }
            />
          </label>
          <label className="col-span-2 flex items-center justify-between text-xs">
            <span>{mt("settings.backupAutoEnabled")}</span>
            <input
              type="checkbox"
              checked={settings.backup_auto_enabled ?? false}
              onChange={(e) => update("backup_auto_enabled", e.target.checked)}
            />
          </label>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button onClick={createBackup} disabled={backupBusy}>
            {backupBusy
              ? mt("settings.backupRunning")
              : mt(
                  backupScope === "full"
                    ? "settings.fullBackupNow"
                    : "settings.backupNow",
                )}
          </Button>
          <label className="flex items-center gap-1.5 text-xs">
            <input
              type="checkbox"
              checked={restoreMigrate}
              onChange={(e) => setRestoreMigrate(e.target.checked)}
            />
            {mt("settings.restoreMigrate")}
          </label>
        </div>
        {backupScope === "full" && (
          <div className="mt-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs">
            {mt("settings.fullBackupWarning")}
          </div>
        )}
        {activeRestore?.pending && (
          <div className="mt-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs">
            <div>
              {mt(
                backupScope === "full"
                  ? "settings.fullRestorePending"
                  : "settings.restorePending",
                { name: activeRestore.archive_name ?? "" },
              )}
            </div>
            <div className="text-muted-foreground mt-1">
              {activeRestore.requested_at || "-"} ·{" "}
              {Math.max(
                1,
                Math.round((activeRestore.archive_size ?? 0) / 1024),
              )}{" "}
              KB
              {activeRestore.sha256
                ? ` · sha256 ${activeRestore.sha256.slice(0, 12)}…`
                : ""}
            </div>
            <Button
              size="sm"
              variant="outline"
              className="mt-2"
              onClick={cancelRestore}
              disabled={backupBusy}
            >
              {mt("settings.cancelRestore")}
            </Button>
          </div>
        )}
        {activeLast?.applied && (
          <div className="mt-2 rounded-md border p-2 text-xs">
            <div className="font-medium">
              {mt("settings.lastRestoreTitle", {
                name: activeLast.archive_name ?? "",
              })}
            </div>
            {activeLast.health && (
              <div className="text-muted-foreground mt-1">
                {activeLast.health.ready
                  ? mt("settings.lastRestoreReady")
                  : mt("settings.lastRestoreIssues", {
                      issues: activeLast.health.issues?.join(", ") || "-",
                    })}
              </div>
            )}
          </div>
        )}
        <div className="mt-3 flex flex-col gap-2">
          {activeBackups.length === 0 && (
            <p className="text-muted-foreground text-xs">
              {mt("settings.backupEmpty")}
            </p>
          )}
          {activeBackups.map((backup) => (
            <div key={backup.name} className="rounded-md border p-2 text-xs">
              <div className="font-mono break-all">{backup.name}</div>
              <div className="text-muted-foreground mt-1">
                {backup.created_at || "-"} ·{" "}
                {Math.max(1, Math.round(backup.size / 1024))} KB
                {backupScope === "full"
                  ? ` · ${mt("settings.backupFiles", { count: backup.files ?? 0 })}`
                  : ` · schema v${backup.schema_version || "?"}`}
              </div>
              {backup.error && (
                <div className="mt-1 text-red-600">{backup.error}</div>
              )}
              {backup.warning && (
                <div className="mt-1 text-amber-600">
                  {backup.warning.includes("wal_checkpoint_busy")
                    ? mt("settings.backupWalBusyWarning")
                    : backup.warning}
                </div>
              )}
              <Button
                className="mt-2"
                variant="outline"
                disabled={backupBusy || Boolean(backup.error)}
                onClick={() => requestRestore(backup.name)}
              >
                {mt("settings.restoreBackup")}
              </Button>
            </div>
          ))}
        </div>
        <p className="text-muted-foreground mt-2 text-xs">
          {mt(
            backupScope === "full"
              ? "settings.fullRestoreRestartHint"
              : "settings.backupRestartHint",
          )}
        </p>
      </div>

      <div className="mt-4 rounded-lg border p-4">
        <h2 className="text-sm font-semibold">{mt("settings.importTitle")}</h2>
        <p className="text-muted-foreground mt-1 text-xs">
          {mt("settings.importDescription")}
        </p>
        <pre className="bg-muted mt-2 overflow-x-auto rounded p-2 text-xs">
          picoclaw memory import --from /path/to/old-workspace
        </pre>
      </div>
    </div>
  )
}
