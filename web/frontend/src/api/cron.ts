import { requestJson } from "@/api/http"

export type CronScheduleKind = "at" | "every" | "cron"

export interface CronSchedule {
  kind: CronScheduleKind
  atMs?: number
  everyMs?: number
  expr?: string
  tz?: string
}

export interface CronPayload {
  kind: string
  message: string
  command?: string
  channel?: string
  to?: string
  chat_type?: string
  deliver?: boolean
}

export interface CronJobState {
  nextRunAtMs?: number
  lastRunAtMs?: number
  lastStatus?: string
  lastError?: string
}

export interface CronJob {
  id: string
  name: string
  enabled: boolean
  schedule: CronSchedule
  payload: CronPayload
  state: CronJobState
  createdAtMs: number
  updatedAtMs: number
  deleteAfterRun: boolean
}

export interface CronJobInput {
  name: string
  message: string
  channel: string
  chat_id: string
  chat_type: string
  schedule: CronSchedule
  deliver: boolean
  enabled: boolean
}

export type CronJobUpdate = Partial<CronJobInput>

export async function listCronJobs(): Promise<CronJob[]> {
  const data = await requestJson<{ jobs: CronJob[] }>("/api/cron/jobs")
  return data.jobs ?? []
}

export async function createCronJob(input: CronJobInput): Promise<CronJob> {
  const data = await requestJson<{ job: CronJob }>("/api/cron/jobs", {
    method: "POST",
    body: JSON.stringify(input),
  })
  return data.job
}

export async function updateCronJob(
  id: string,
  update: CronJobUpdate,
): Promise<CronJob> {
  const data = await requestJson<{ job: CronJob }>(
    `/api/cron/jobs/${encodeURIComponent(id)}`,
    {
      method: "PATCH",
      body: JSON.stringify(update),
    },
  )
  return data.job
}

export async function deleteCronJob(id: string): Promise<void> {
  await requestJson<{ status: string }>(
    `/api/cron/jobs/${encodeURIComponent(id)}`,
    { method: "DELETE" },
  )
}
