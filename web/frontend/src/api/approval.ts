import { launcherFetch } from "@/api/http"

export interface ApprovalSettings {
  enabled: boolean
  tools: string[]
  timeout_seconds: number
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await launcherFetch(path, options)
  if (!res.ok) {
    let message = `API error: ${res.status} ${res.statusText}`
    try {
      const body = (await res.json()) as { error?: string }
      if (typeof body.error === "string" && body.error.trim() !== "") {
        message = body.error
      }
    } catch {
      // ignore
    }
    throw new Error(message)
  }
  return res.json() as Promise<T>
}

export async function getApprovalSettings(): Promise<ApprovalSettings> {
  return request<ApprovalSettings>("/api/tools/approval")
}

export async function saveApprovalSettings(
  settings: ApprovalSettings,
): Promise<{ status: string }> {
  return request<{ status: string }>("/api/tools/approval", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(settings),
  })
}
