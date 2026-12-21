import { requestJson } from "@/api/http"

export interface ApprovalSettings {
  enabled: boolean
  tools: string[]
  timeout_seconds: number
}

export async function getApprovalSettings(): Promise<ApprovalSettings> {
  return requestJson<ApprovalSettings>("/api/tools/approval")
}

export async function saveApprovalSettings(
  settings: ApprovalSettings,
): Promise<{ status: string }> {
  return requestJson<{ status: string }>("/api/tools/approval", {
    method: "PUT",
    body: JSON.stringify(settings),
  })
}
