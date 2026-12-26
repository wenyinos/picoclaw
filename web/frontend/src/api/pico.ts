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

interface PicoUploadResponse {
  ok: boolean
  ref: string
  url: string
  filename: string
  content_type: string
  type: "image" | "audio" | "video" | "file"
  size: number
}

interface PicoApprovalResponse {
  ok: boolean
  approval_id: string
  status: "approved" | "rejected"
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

export async function resolvePicoApproval(
  approvalId: string,
  action: "approve" | "reject",
  sessionId?: string,
): Promise<PicoApprovalResponse> {
  return requestJson<PicoApprovalResponse>("/pico/approval", {
    method: "POST",
    body: JSON.stringify({
      approval_id: approvalId,
      action,
      ...(sessionId ? { session_id: sessionId } : {}),
    }),
  })
}

export async function uploadPicoFile(
  file: File,
  sessionId: string,
): Promise<PicoUploadResponse> {
  const formData = new FormData()
  formData.append("file", file)
  formData.append("session_id", sessionId)
  return requestJson<PicoUploadResponse>("/pico/media", {
    method: "POST",
    body: formData,
  })
}

export type {
  PicoApprovalResponse,
  PicoInfoResponse,
  PicoSetupResponse,
  PicoUploadResponse,
}
