import { useCallback, useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import {
  type MemoryChangePlan,
  type MemoryCluster,
  type MemoryCommitment,
  type MemoryDomain,
  type MemoryJob,
  type MemoryLedgerHealth,
  type MemoryRecoveryStatus,
  type MemorySummaryVersion,
  memoryApi,
} from "@/lib/memory-api"

import {
  fmtDate,
  isAbortError,
  isProposalPlan,
  proposalPlanDetails,
  useConfirmDialog,
  useMemoryT,
} from "../memory-shared"

export function GovernanceTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const { confirm, dialog: confirmDialog } = useConfirmDialog()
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

  const requeue = (job: MemoryJob) => {
    confirm(
      mt("governance.requeueConfirm", { jobID: job.job_id }),
      async () => {
        try {
          const next = await memoryApi.requeueJob(job.job_id)
          onNotice(mt("governance.successorCreated", { jobID: next.job_id }))
          await load()
        } catch (e) {
          onError((e as Error).message)
        }
      },
    )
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

  const reject = (id: string) => {
    confirm(
      mt("governance.rejectConfirm", { id }),
      async () => {
        try {
          await memoryApi.rejectPlan(id)
          onNotice(mt("governance.planRejected", { id }))
          await load()
        } catch (e) {
          onError((e as Error).message)
        }
      },
      { destructive: true },
    )
  }

  const boundaryPlans = plans.filter(isProposalPlan)
  const otherPlans = plans.filter((p) => !isProposalPlan(p))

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
      confirm(mt("governance.replayConfirm", { summary }), async () => {
        try {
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
      })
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
              const details = proposalPlanDetails(p)
              const labelKey =
                p.action === "boundary_add"
                  ? "governance.boundaryAdd"
                  : p.action === "boundary_correct"
                    ? "governance.boundaryCorrect"
                    : p.action === "preference_add"
                      ? "governance.preferenceAdd"
                      : "governance.preferenceCorrect"
              return (
                <div key={p.plan_id} className="rounded-md border p-3 text-sm">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="truncate">
                        {mt(labelKey)}
                        {details.facet ? ` · ${details.facet}` : ""}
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
      {confirmDialog}
    </div>
  )
}
