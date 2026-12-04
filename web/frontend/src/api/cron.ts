import { launcherFetch } from "@/api/http"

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

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await launcherFetch(path, options)
  if (!res.ok) {
    let message = `API error: ${res.status} ${res.statusText}`
    try {
      const text = (await res.text()).trim()
      if (text !== "") message = text
    } catch {
      // Keep the default message when the body cannot be read.
    }
    throw new Error(message)
  }
  return res.json() as Promise<T>
}

export async function listCronJobs(): Promise<CronJob[]> {
  const data = await request<{ jobs: CronJob[] }>("/api/cron/jobs")
  return data.jobs ?? []
}

export async function createCronJob(input: CronJobInput): Promise<CronJob> {
  const data = await request<{ job: CronJob }>("/api/cron/jobs", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  })
  return data.job
}

export async function updateCronJob(
  id: string,
  update: CronJobUpdate,
): Promise<CronJob> {
  const data = await request<{ job: CronJob }>(
    `/api/cron/jobs/${encodeURIComponent(id)}`,
    {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(update),
    },
  )
  return data.job
}

export async function deleteCronJob(id: string): Promise<void> {
  await request<{ status: string }>(
    `/api/cron/jobs/${encodeURIComponent(id)}`,
    { method: "DELETE" },
  )
}
