import {
  IconChevronDown,
  IconChevronUp,
  IconClock,
  IconPencil,
  IconPlayerPlay,
  IconPlus,
  IconRefresh,
  IconTrash,
} from "@tabler/icons-react"
import dayjs from "dayjs"
import { useCallback, useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import {
  type CronJob,
  type CronJobInput,
  type CronJobUpdate,
  type CronSchedule,
  type CronScheduleKind,
  createCronJob,
  deleteCronJob,
  listCronJobs,
  runCronJob,
  updateCronJob,
} from "@/api/cron"
import { PageHeader } from "@/components/page-header"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"

interface JobDraft {
  name: string
  message: string
  channel: string
  chatId: string
  chatType: string
  scheduleKind: CronScheduleKind
  at: string
  everySeconds: string
  cronExpr: string
  tz: string
  deliver: boolean
  enabled: boolean
  scheduleDirty: boolean
}

function emptyDraft(): JobDraft {
  return {
    name: "",
    message: "",
    channel: "",
    chatId: "",
    chatType: "group",
    scheduleKind: "every",
    at: "",
    everySeconds: "3600",
    cronExpr: "0 9 * * *",
    tz: "",
    deliver: false,
    enabled: true,
    scheduleDirty: true,
  }
}

function draftFromJob(job: CronJob): JobDraft {
  const schedule = job.schedule
  return {
    name: job.name,
    message: job.payload.message,
    channel: job.payload.channel || "",
    chatId: job.payload.to || "",
    chatType: job.payload.chat_type || "group",
    scheduleKind: (schedule.kind as CronScheduleKind) || "every",
    at:
      schedule.kind === "at" && schedule.atMs
        ? dayjs(schedule.atMs).format("YYYY-MM-DDTHH:mm")
        : "",
    everySeconds:
      schedule.kind === "every" && schedule.everyMs
        ? String(Math.round(schedule.everyMs / 1000))
        : "3600",
    cronExpr: schedule.kind === "cron" ? schedule.expr || "" : "0 9 * * *",
    tz: schedule.tz || "",
    deliver: job.payload.deliver === true,
    enabled: job.enabled,
    scheduleDirty: false,
  }
}

function formatTime(ms?: number): string {
  return ms ? dayjs(ms).format("YYYY-MM-DD HH:mm") : "—"
}

function formatEvery(
  ms: number | undefined,
  t: (key: string, opts?: Record<string, unknown>) => string,
): string {
  if (!ms || ms <= 0) return "—"
  const seconds = Math.round(ms / 1000)
  if (seconds % 3600 === 0) {
    return t("cron.everyHours", { count: seconds / 3600 })
  }
  if (seconds % 60 === 0) {
    return t("cron.everyMinutes", { count: seconds / 60 })
  }
  return t("cron.everySeconds", { count: seconds })
}

function describeSchedule(
  job: CronJob,
  t: (key: string, opts?: Record<string, unknown>) => string,
): string {
  switch (job.schedule.kind) {
    case "at":
      return t("cron.scheduleAt", { time: formatTime(job.schedule.atMs) })
    case "every":
      return t("cron.scheduleEvery", {
        interval: formatEvery(job.schedule.everyMs, t),
      })
    case "cron": {
      const expr = job.schedule.expr || ""
      return job.schedule.tz
        ? `${t("cron.scheduleCron", { expr })} (${job.schedule.tz})`
        : t("cron.scheduleCron", { expr })
    }
    default:
      return job.schedule.kind
  }
}

export function CronPage() {
  const { t } = useTranslation()
  const [jobs, setJobs] = useState<CronJob[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<CronJob | null>(null)
  const [draft, setDraft] = useState<JobDraft>(emptyDraft)
  const [saving, setSaving] = useState(false)
  const [busyID, setBusyID] = useState("")
  const [deletingJob, setDeletingJob] = useState<CronJob | null>(null)
  const [expandedHistoryIDs, setExpandedHistoryIDs] = useState<
    Record<string, boolean>
  >({})

  const load = useCallback(async () => {
    setLoading(true)
    setError("")
    try {
      setJobs(await listCronJobs())
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const sortedJobs = useMemo(() => {
    return [...jobs].sort((a, b) => {
      if (a.enabled !== b.enabled) return a.enabled ? -1 : 1
      return (
        (a.state.nextRunAtMs ?? Number.MAX_SAFE_INTEGER) -
        (b.state.nextRunAtMs ?? Number.MAX_SAFE_INTEGER)
      )
    })
  }, [jobs])

  const openCreate = () => {
    setEditing(null)
    setDraft(emptyDraft())
    setDialogOpen(true)
  }

  const openEdit = (job: CronJob) => {
    setEditing(job)
    setDraft(draftFromJob(job))
    setDialogOpen(true)
  }

  const updateDraft = <K extends keyof JobDraft>(
    key: K,
    value: JobDraft[K],
  ) => {
    const scheduleKey =
      key === "scheduleKind" ||
      key === "at" ||
      key === "everySeconds" ||
      key === "cronExpr" ||
      key === "tz"
    setDraft((current) => ({
      ...current,
      [key]: value,
      ...(scheduleKey && value !== current[key] ? { scheduleDirty: true } : {}),
    }))
  }

  const buildSchedule = (): CronSchedule | null => {
    if (draft.scheduleKind === "at") {
      const atMs = new Date(draft.at).getTime()
      if (!draft.at || Number.isNaN(atMs)) {
        toast.error(t("cron.invalidAt"))
        return null
      }
      return { kind: "at" as const, atMs }
    }
    if (draft.scheduleKind === "every") {
      const seconds = Number(draft.everySeconds)
      if (!Number.isFinite(seconds) || seconds <= 0) {
        toast.error(t("cron.invalidEvery"))
        return null
      }
      return { kind: "every" as const, everyMs: Math.round(seconds * 1000) }
    }
    if (!draft.cronExpr.trim()) {
      toast.error(t("cron.invalidCron"))
      return null
    }
    const tz = draft.tz.trim()
    return {
      kind: "cron" as const,
      expr: draft.cronExpr.trim(),
      ...(tz ? { tz } : {}),
    }
  }

  const buildBaseFields = () => {
    const name = draft.name.trim()
    const message = draft.message.trim()
    const channel = draft.channel.trim()
    const chatId = draft.chatId.trim()
    if (!name || !message || !channel || !chatId) {
      toast.error(t("cron.requiredFields"))
      return null
    }
    return {
      name,
      message,
      channel,
      chat_id: chatId,
      chat_type: draft.chatType,
      deliver: draft.deliver,
      enabled: draft.enabled,
    }
  }

  const handleSave = async () => {
    const base = buildBaseFields()
    if (!base) return
    setSaving(true)
    try {
      if (editing) {
        const update: CronJobUpdate = { ...base }
        if (draft.scheduleDirty) {
          const schedule = buildSchedule()
          if (!schedule) {
            setSaving(false)
            return
          }
          update.schedule = schedule
        }
        await updateCronJob(editing.id, update)
        toast.success(t("cron.updateSuccess"))
      } else {
        const schedule = buildSchedule()
        if (!schedule) {
          setSaving(false)
          return
        }
        const input: CronJobInput = { ...base, schedule }
        await createCronJob(input)
        toast.success(t("cron.createSuccess"))
      }
      setDialogOpen(false)
      await load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  const handleToggle = async (job: CronJob, enabled: boolean) => {
    setBusyID(job.id)
    try {
      await updateCronJob(job.id, { enabled })
      await load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setBusyID("")
    }
  }

  const handleRunNow = async (job: CronJob) => {
    setBusyID(job.id)
    try {
      await runCronJob(job.id)
      toast.success(t("cron.runNowSuccess"))
      await load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setBusyID("")
    }
  }

  const toggleHistory = (jobID: string) => {
    setExpandedHistoryIDs((current) => ({
      ...current,
      [jobID]: !current[jobID],
    }))
  }

  const handleDelete = (job: CronJob) => {
    setDeletingJob(job)
  }

  const confirmDelete = async () => {
    if (!deletingJob) return
    const targetJob = deletingJob
    setBusyID(targetJob.id)
    try {
      await deleteCronJob(targetJob.id)
      setDeletingJob(null)
      toast.success(t("cron.deleteSuccess"))
      await load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setBusyID("")
    }
  }

  const modeLabel = (job: CronJob) => {
    if (job.payload.command) return t("cron.modeCommand")
    if (job.payload.deliver) return t("cron.modeDeliver")
    return t("cron.modeAgent")
  }

  return (
    <div className="flex h-full flex-col">
      <PageHeader title={t("cron.title")}>
        <Button
          variant="outline"
          onClick={() => void load()}
          disabled={loading}
        >
          <IconRefresh className="size-4" />
          {t("cron.refresh")}
        </Button>
        <Button onClick={openCreate}>
          <IconPlus className="size-4" />
          {t("cron.newJob")}
        </Button>
      </PageHeader>

      <div className="flex-1 overflow-auto p-3 lg:p-6">
        <div className="mx-auto w-full max-w-[1100px] space-y-6">
          {error && (
            <div className="border-destructive/30 bg-destructive/10 text-destructive rounded-lg border px-4 py-3 text-sm">
              {error}
            </div>
          )}

          {loading ? (
            <p className="text-muted-foreground py-6 text-sm">
              {t("labels.loading")}
            </p>
          ) : sortedJobs.length === 0 ? (
            <Card>
              <CardContent className="flex flex-col items-center gap-3 py-16 text-center">
                <IconClock className="text-muted-foreground size-10" />
                <p className="font-medium">{t("cron.emptyTitle")}</p>
                <p className="text-muted-foreground max-w-md text-sm">
                  {t("cron.emptyDescription")}
                </p>
                <Button onClick={openCreate} className="mt-2">
                  <IconPlus className="size-4" />
                  {t("cron.newJob")}
                </Button>
              </CardContent>
            </Card>
          ) : (
            <div className="grid gap-4">
              {sortedJobs.map((job) => (
                <Card key={job.id}>
                  <CardHeader className="gap-2">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                      <div className="min-w-0">
                        <CardTitle className="flex flex-wrap items-center gap-2">
                          <span className="truncate">{job.name}</span>
                          <Badge
                            variant={job.enabled ? "default" : "secondary"}
                          >
                            {job.enabled
                              ? t("cron.enabled")
                              : t("cron.disabled")}
                          </Badge>
                          <Badge variant="outline">{modeLabel(job)}</Badge>
                        </CardTitle>
                        <CardDescription className="mt-1">
                          {describeSchedule(job, t)}
                        </CardDescription>
                      </div>
                      <div className="flex items-center gap-2">
                        <Switch
                          checked={job.enabled}
                          disabled={busyID === job.id}
                          onCheckedChange={(checked) =>
                            void handleToggle(job, checked)
                          }
                          aria-label={t("cron.toggleJob")}
                        />
                        <Button
                          variant="outline"
                          size="icon"
                          disabled={busyID === job.id}
                          onClick={() => void handleRunNow(job)}
                          aria-label={t("cron.runNow")}
                          title={t("cron.runNow")}
                        >
                          <IconPlayerPlay className="size-4" />
                        </Button>
                        <Button
                          variant="outline"
                          size="icon"
                          onClick={() => openEdit(job)}
                          aria-label={t("cron.editJob")}
                        >
                          <IconPencil className="size-4" />
                        </Button>
                        <Button
                          variant="outline"
                          size="icon"
                          disabled={busyID === job.id}
                          onClick={() => handleDelete(job)}
                          aria-label={t("cron.deleteJob")}
                        >
                          <IconTrash className="size-4" />
                        </Button>
                      </div>
                    </div>
                  </CardHeader>
                  <CardContent className="grid gap-3 text-sm md:grid-cols-2">
                    <div>
                      <span className="text-muted-foreground">
                        {t("cron.target")}:
                      </span>{" "}
                      <span className="font-mono">
                        {job.payload.channel || "—"}:{job.payload.to || "—"}
                      </span>
                      {job.payload.chat_type && (
                        <span className="text-muted-foreground">
                          {" "}
                          ({job.payload.chat_type})
                        </span>
                      )}
                    </div>
                    <div>
                      <span className="text-muted-foreground">
                        {t("cron.nextRun")}:
                      </span>{" "}
                      {formatTime(job.state.nextRunAtMs)}
                    </div>
                    <div>
                      <span className="text-muted-foreground">
                        {t("cron.lastRun")}:
                      </span>{" "}
                      {formatTime(job.state.lastRunAtMs)}
                      {job.state.lastStatus && (
                        <Badge
                          variant={
                            job.state.lastStatus === "ok"
                              ? "secondary"
                              : "destructive"
                          }
                          className="ml-2"
                        >
                          {job.state.lastStatus}
                        </Badge>
                      )}
                    </div>
                    <div className="text-muted-foreground truncate">
                      {t("cron.message")}: {job.payload.message}
                    </div>
                    {job.state.lastError && (
                      <div className="text-destructive md:col-span-2">
                        {t("cron.lastError")}: {job.state.lastError}
                      </div>
                    )}
                    <div className="md:col-span-2">
                      <Button
                        variant="ghost"
                        size="sm"
                        className="h-auto px-0 py-1 text-xs"
                        onClick={() => toggleHistory(job.id)}
                      >
                        {expandedHistoryIDs[job.id] ? (
                          <IconChevronUp className="size-3.5" />
                        ) : (
                          <IconChevronDown className="size-3.5" />
                        )}
                        {t("cron.history")} ({job.state.history?.length ?? 0})
                      </Button>
                      {expandedHistoryIDs[job.id] && (
                        <div className="bg-muted/40 mt-2 rounded-md border p-3">
                          {!job.state.history ||
                          job.state.history.length === 0 ? (
                            <p className="text-muted-foreground text-xs">
                              {t("cron.historyEmpty")}
                            </p>
                          ) : (
                            <div className="space-y-2">
                              {[...job.state.history]
                                .reverse()
                                .map((record, index) => (
                                  <div
                                    key={`${record.startedAtMs}-${index}`}
                                    className="flex flex-wrap items-center justify-between gap-2 text-xs"
                                  >
                                    <div className="flex flex-wrap items-center gap-2">
                                      <span className="font-mono">
                                        {dayjs(record.startedAtMs).format(
                                          "YYYY-MM-DD HH:mm:ss",
                                        )}
                                      </span>
                                      <Badge
                                        variant={
                                          record.status === "ok"
                                            ? "secondary"
                                            : "destructive"
                                        }
                                      >
                                        {record.status}
                                      </Badge>
                                      <span className="text-muted-foreground">
                                        {t("cron.historyDuration", {
                                          ms: record.durationMs,
                                        })}
                                      </span>
                                    </div>
                                    {record.error && (
                                      <span className="text-destructive break-all">
                                        {record.error}
                                      </span>
                                    )}
                                  </div>
                                ))}
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  </CardContent>
                </Card>
              ))}
            </div>
          )}
        </div>
      </div>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>
              {editing ? t("cron.editJob") : t("cron.newJob")}
            </DialogTitle>
            <DialogDescription>{t("cron.dialogDescription")}</DialogDescription>
          </DialogHeader>

          <div className="grid gap-4">
            <div className="grid gap-2">
              <Label htmlFor="cron-name">{t("cron.name")}</Label>
              <Input
                id="cron-name"
                value={draft.name}
                onChange={(event) => updateDraft("name", event.target.value)}
                placeholder={t("cron.namePlaceholder")}
              />
            </div>

            <div className="grid gap-2">
              <Label htmlFor="cron-message">{t("cron.message")}</Label>
              <Textarea
                id="cron-message"
                value={draft.message}
                onChange={(event) => updateDraft("message", event.target.value)}
                placeholder={t("cron.messagePlaceholder")}
              />
            </div>

            <div className="grid gap-2 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="cron-channel">{t("cron.channel")}</Label>
                <Input
                  id="cron-channel"
                  value={draft.channel}
                  onChange={(event) =>
                    updateDraft("channel", event.target.value)
                  }
                  placeholder="qq"
                />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="cron-chat-id">{t("cron.chatId")}</Label>
                <Input
                  id="cron-chat-id"
                  value={draft.chatId}
                  onChange={(event) =>
                    updateDraft("chatId", event.target.value)
                  }
                  placeholder={t("cron.chatIdPlaceholder")}
                />
              </div>
            </div>

            <div className="grid gap-2">
              <Label>{t("cron.chatType")}</Label>
              <Select
                value={draft.chatType}
                onValueChange={(value) => updateDraft("chatType", value)}
              >
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="group">
                    {t("cron.chatTypeGroup")}
                  </SelectItem>
                  <SelectItem value="direct">
                    {t("cron.chatTypeDirect")}
                  </SelectItem>
                  <SelectItem value="channel">
                    {t("cron.chatTypeChannel")}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="grid gap-2">
              <Label>{t("cron.schedule")}</Label>
              <Select
                value={draft.scheduleKind}
                onValueChange={(value) =>
                  updateDraft("scheduleKind", value as CronScheduleKind)
                }
              >
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="every">{t("cron.kindEvery")}</SelectItem>
                  <SelectItem value="cron">{t("cron.kindCron")}</SelectItem>
                  <SelectItem value="at">{t("cron.kindAt")}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            {draft.scheduleKind === "every" && (
              <div className="grid gap-2">
                <Label htmlFor="cron-every">{t("cron.everySeconds")}</Label>
                <Input
                  id="cron-every"
                  type="number"
                  min={1}
                  value={draft.everySeconds}
                  onChange={(event) =>
                    updateDraft("everySeconds", event.target.value)
                  }
                />
              </div>
            )}

            {draft.scheduleKind === "cron" && (
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="grid gap-2">
                  <Label htmlFor="cron-expr">{t("cron.cronExpr")}</Label>
                  <Input
                    id="cron-expr"
                    value={draft.cronExpr}
                    onChange={(event) =>
                      updateDraft("cronExpr", event.target.value)
                    }
                    placeholder="0 9 * * *"
                  />
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="cron-tz">{t("cron.tz")}</Label>
                  <Input
                    id="cron-tz"
                    value={draft.tz}
                    onChange={(event) => updateDraft("tz", event.target.value)}
                    placeholder={t("cron.tzPlaceholder")}
                  />
                </div>
              </div>
            )}

            {draft.scheduleKind === "at" && (
              <div className="grid gap-2">
                <Label htmlFor="cron-at">{t("cron.runAt")}</Label>
                <Input
                  id="cron-at"
                  type="datetime-local"
                  value={draft.at}
                  onChange={(event) => updateDraft("at", event.target.value)}
                />
              </div>
            )}

            <div className="flex items-center justify-between gap-4">
              <div>
                <Label>{t("cron.deliver")}</Label>
                <p className="text-muted-foreground mt-1 text-xs">
                  {t("cron.deliverHint")}
                </p>
              </div>
              <Switch
                checked={draft.deliver}
                onCheckedChange={(checked) => updateDraft("deliver", checked)}
              />
            </div>

            <div className="flex items-center justify-between gap-4">
              <Label>{t("cron.enabled")}</Label>
              <Switch
                checked={draft.enabled}
                onCheckedChange={(checked) => updateDraft("enabled", checked)}
              />
            </div>
          </div>

          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setDialogOpen(false)}
              disabled={saving}
            >
              {t("common.cancel")}
            </Button>
            <Button onClick={() => void handleSave()} disabled={saving}>
              {saving ? t("common.saving") : t("common.save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deletingJob !== null}
        onOpenChange={(open) => {
          if (!open) setDeletingJob(null)
        }}
        title={t("cron.deleteJob")}
        description={
          deletingJob
            ? t("cron.deleteConfirm", { name: deletingJob.name })
            : undefined
        }
        confirmLabel={t("common.confirm")}
        cancelLabel={t("common.cancel")}
        confirmVariant="destructive"
        busy={deletingJob !== null && busyID === deletingJob.id}
        onConfirm={() => void confirmDelete()}
      />
    </div>
  )
}
