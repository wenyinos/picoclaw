import { requestJson } from "@/api/http"

// API client for Pico Channel configuration.

interface PicoInfoResponse {
  ws_url: string
  enabled: boolean
  configured?: boolean
}

interface PicoSetupResponse {
  ws_url: string
  enabled: boolean
  configured?: boolean
  changed: boolean
}

export async function getPicoInfo(): Promise<PicoInfoResponse> {
  return requestJson<PicoInfoResponse>("/api/pico/info")
}

export async function regenPicoToken(): Promise<PicoInfoResponse> {
  return requestJson<PicoInfoResponse>("/api/pico/token", { method: "POST" })
}

export async function setupPico(): Promise<PicoSetupResponse> {
  return requestJson<PicoSetupResponse>("/api/pico/setup", { method: "POST" })
}

export type { PicoInfoResponse, PicoSetupResponse }
