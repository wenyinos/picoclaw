import { useCallback, useEffect, useRef, useState } from "react"
import { useTranslation } from "react-i18next"

import { launcherFetch } from "@/api/http"
import { getModels } from "@/api/models"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  type FullRestoreReport,
  type FullRestoreStatus,
  type MemoryBackupInfo,
  type MemoryDomain,
  type MemoryDomainRoute,
  type MemoryRestoreStatus,
  type MemorySettings,
  type RestoreReport,
  memoryApi,
} from "@/lib/memory-api"
import { showSaveSuccessOrRestartToast } from "@/lib/restart-required"
import { refreshGatewayState } from "@/store/gateway"

import { isAbortError, useConfirmDialog, useMemoryT } from "../memory-shared"

export function SettingsTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const { t } = useTranslation()
  const { confirm, dialog: confirmDialog } = useConfirmDialog()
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
  const [recentOps, setRecentOps] = useState<
    Array<{
      id?: number
      op?: string
      action?: string
      target_id?: string
      entry_id?: string
      actor?: string
      reason?: string
      created_at?: number
    }>
  >([])
  const [opsOpen, setOpsOpen] = useState(false)
  const uploadInputRef = useRef<HTMLInputElement | null>(null)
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
    memoryApi
      .ops(20, controller.signal)
      .then((res) => {
        if (cancelled || controller.signal.aborted) return
        setRecentOps(res.operations ?? [])
      })
      .catch(() => {
        if (cancelled || controller.signal.aborted) return
        setRecentOps([])
      })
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
    confirm(mt("settings.migrationConfirm"), () => {
      memoryApi
        .migrationApply()
        .then(() => {
          reloadMigrationStatus()
          onNotice(mt("settings.migrationDone"))
        })
        .catch((e: Error) => onError(e.message))
    })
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
    confirm(
      mt(confirmKey, { name }),
      () => {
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
      },
      { destructive: true },
    )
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

  const triggerBlobDownload = async (url: string, filename: string) => {
    const res = await launcherFetch(url)
    if (!res.ok) {
      const text = await res.text()
      throw new Error(text || `${res.status} ${res.statusText}`)
    }
    const blob = await res.blob()
    const objectUrl = URL.createObjectURL(blob)
    const link = document.createElement("a")
    link.href = objectUrl
    link.download = filename
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(objectUrl)
  }

  const downloadBackup = (name: string) => {
    if (backupBusy) return
    setBackupBusy(true)
    triggerBlobDownload(memoryApi.backupDownloadUrl(name, backupScope), name)
      .catch((e: Error) => onError(e.message))
      .finally(() => setBackupBusy(false))
  }

  const handleUploadBackupFile = (
    event: React.ChangeEvent<HTMLInputElement>,
  ) => {
    const file = event.target.files?.[0]
    event.target.value = ""
    if (!file || backupBusy) return
    setBackupBusy(true)
    memoryApi
      .uploadBackup(file, backupScope)
      .then(async (res) => {
        await reloadBackups()
        const name = res.backup?.name ?? res.full_backup?.name ?? file.name
        onNotice(mt("settings.backupUploaded", { name }))
      })
      .catch((e: Error) => onError(e.message))
      .finally(() => setBackupBusy(false))
  }

  const exportMemories = () => {
    triggerBlobDownload(memoryApi.exportUrl(), "memory-export.ndjson").catch(
      (e: Error) => onError(e.message),
    )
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
          {mt("settings.summaryAndForwardingTitle")}
        </div>
        <p className="text-muted-foreground mb-2 text-xs">
          {mt("settings.summaryAndForwardingHint")}
        </p>
        <label className="flex items-center justify-between">
          <span>{mt("settings.summaryEnabled")}</span>
          <input
            type="checkbox"
            checked={settings.summary_enabled ?? false}
            onChange={(e) => update("summary_enabled", e.target.checked)}
          />
        </label>
        <label className="mt-2 flex items-center justify-between">
          <span>{mt("settings.allowToolForwarding")}</span>
          <input
            type="checkbox"
            checked={settings.allow_tool_forwarding ?? false}
            onChange={(e) => update("allow_tool_forwarding", e.target.checked)}
          />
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
          <Button
            variant="outline"
            disabled={backupBusy}
            onClick={() => uploadInputRef.current?.click()}
          >
            {mt("settings.uploadBackup")}
          </Button>
          <input
            ref={uploadInputRef}
            type="file"
            accept=".tar.gz,.tgz,application/gzip"
            className="hidden"
            onChange={handleUploadBackupFile}
          />
          <Button
            variant="outline"
            disabled={backupBusy}
            onClick={exportMemories}
          >
            {mt("settings.exportMemories")}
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
              <div className="mt-2 flex flex-wrap gap-2">
                <Button
                  variant="outline"
                  disabled={backupBusy || Boolean(backup.error)}
                  onClick={() => requestRestore(backup.name)}
                >
                  {mt("settings.restoreBackup")}
                </Button>
                <Button
                  variant="outline"
                  disabled={backupBusy}
                  onClick={() => downloadBackup(backup.name)}
                >
                  {mt("settings.downloadBackup")}
                </Button>
              </div>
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
      <div className="mt-4 rounded-lg border p-4">
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-semibold">{mt("settings.opsTitle")}</h2>
          <Button
            size="sm"
            variant="outline"
            onClick={() => setOpsOpen((prev) => !prev)}
          >
            {opsOpen ? mt("settings.opsHide") : mt("settings.opsShow")}
          </Button>
        </div>
        {opsOpen && (
          <div className="mt-3 flex flex-col gap-2 text-xs">
            {recentOps.length === 0 ? (
              <p className="text-muted-foreground">{mt("settings.opsEmpty")}</p>
            ) : (
              recentOps.map((item, idx) => (
                <div
                  key={item.id ?? `${item.op ?? item.action ?? "op"}-${idx}`}
                  className="rounded border p-2"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="font-mono font-medium">
                      {item.op || item.action || "-"}
                    </span>
                    <span className="text-muted-foreground">
                      {item.actor || "-"}
                    </span>
                  </div>
                  {(item.entry_id || item.target_id || item.reason) && (
                    <div className="text-muted-foreground mt-1 break-all">
                      {[item.entry_id || item.target_id, item.reason]
                        .filter(Boolean)
                        .join(" · ")}
                    </div>
                  )}
                </div>
              ))
            )}
          </div>
        )}
      </div>
      {confirmDialog}
    </div>
  )
}
