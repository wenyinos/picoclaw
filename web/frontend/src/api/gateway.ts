import { requestJson } from "@/api/http"

// API client for gateway process management.

interface GatewayStatusResponse {
  gateway_status: "running" | "starting" | "restarting" | "stopped" | "error"
  gateway_start_allowed?: boolean
  gateway_start_reason?: string
  gateway_restart_required?: boolean
  pid?: number
  boot_default_model?: string
  config_default_model?: string
  [key: string]: unknown
}

interface GatewayLogsResponse {
  logs?: string[]
  log_total?: number
  log_run_id?: number
}

interface GatewayActionResponse {
  status: string
  pid?: number
  log_total?: number
  log_run_id?: number
}

export async function getGatewayStatus(): Promise<GatewayStatusResponse> {
  return requestJson<GatewayStatusResponse>("/api/gateway/status")
}

export async function getGatewayLogs(options?: {
  log_offset?: number
  log_run_id?: number
}): Promise<GatewayLogsResponse> {
  const params = new URLSearchParams()
  if (options?.log_offset !== undefined) {
    params.set("log_offset", options.log_offset.toString())
  }
  if (options?.log_run_id !== undefined) {
    params.set("log_run_id", options.log_run_id.toString())
  }
  const queryString = params.toString() ? `?${params.toString()}` : ""
  return requestJson<GatewayLogsResponse>(`/api/gateway/logs${queryString}`)
}

export async function startGateway(): Promise<GatewayActionResponse> {
  return requestJson<GatewayActionResponse>("/api/gateway/start", {
    method: "POST",
  })
}

export async function stopGateway(): Promise<GatewayActionResponse> {
  return requestJson<GatewayActionResponse>("/api/gateway/stop", {
    method: "POST",
  })
}

export async function restartGateway(): Promise<GatewayActionResponse> {
  return requestJson<GatewayActionResponse>("/api/gateway/restart", {
    method: "POST",
  })
}

export async function clearGatewayLogs(): Promise<GatewayActionResponse> {
  return requestJson<GatewayActionResponse>("/api/gateway/logs/clear", {
    method: "POST",
  })
}

export async function reloadGateway(): Promise<GatewayActionResponse> {
  return requestJson<GatewayActionResponse>("/api/gateway/reload", {
    method: "POST",
  })
}

interface SystemIsolationResponse {
  os: string
  arch: string
  isolation_enabled: boolean
  exec_isolation_enabled: boolean
  bwrap_available: boolean
  bwrap_path?: string
  status: "active" | "available" | "missing" | "unsupported"
}

export async function getSystemIsolation(): Promise<SystemIsolationResponse> {
  return requestJson<SystemIsolationResponse>("/api/system/isolation")
}

interface UpdateCheckResponse {
  channel: string
  current_version: string
  latest_version?: string
  update_available: boolean
  release_url?: string
  published_at?: string
  rollback_available: boolean
  error?: string
}

interface UpdateActionResponse {
  status: string
  message?: string
}

export async function checkForUpdate(
  channel: "stable" | "nightly" = "stable",
): Promise<UpdateCheckResponse> {
  const q = new URLSearchParams({ channel }).toString()
  return requestJson<UpdateCheckResponse>(`/api/update/check?${q}`)
}

export async function rollbackUpdate(): Promise<UpdateActionResponse> {
  return requestJson<UpdateActionResponse>("/api/update/rollback", {
    method: "POST",
  })
}

export type {
  GatewayStatusResponse,
  GatewayLogsResponse,
  GatewayActionResponse,
  SystemIsolationResponse,
  UpdateCheckResponse,
  UpdateActionResponse,
}
