import { requestJson } from "@/api/http"

export type UsageWindow = "24h" | "7d" | "30d" | "all"

export interface UsageBucket {
  key: string
  requests: number
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
}

export interface UsageSummary {
  window: string
  since_unix_ms?: number
  requests: number
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
  daily_total_tokens: number
  by_model: UsageBucket[]
  by_provider: UsageBucket[]
  by_purpose: UsageBucket[]
}

export interface UsageSummaryResponse {
  source: "gateway" | "local"
  summary: UsageSummary
}

export function getUsageSummary(
  window: UsageWindow = "24h",
  signal?: AbortSignal,
): Promise<UsageSummaryResponse> {
  const params = new URLSearchParams({ window })
  return requestJson<UsageSummaryResponse>(
    `/api/usage/summary?${params.toString()}`,
    { signal },
  )
}

export function createGatewayLogStreamUrl(tail = 200): string {
  const params = new URLSearchParams({ tail: String(tail) })
  return `/api/gateway/logs/stream?${params.toString()}`
}

export function createGatewayEventStreamUrl(): string {
  return "/api/gateway/events/stream"
}
