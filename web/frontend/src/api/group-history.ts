import { launcherFetch } from "@/api/http"

export interface GroupHistoryImageInput {
  enabled: boolean
  max_source_bytes: number
  max_images_per_message: number
  max_model_image_bytes: number
  max_total_model_bytes: number
}

export interface GroupHistorySettings {
  enabled: boolean
  group_file_enabled: boolean
  retention_days: number
  max_file_bytes: number
  inject_into_context: boolean
  inject_recent_messages: number
  inject_max_chars: number
  image_input: GroupHistoryImageInput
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
      // ignore invalid body
    }
    throw new Error(message)
  }
  return res.json() as Promise<T>
}

export async function getGroupHistorySettings(): Promise<GroupHistorySettings> {
  return request<GroupHistorySettings>("/api/tools/group-history")
}

export async function saveGroupHistorySettings(
  settings: GroupHistorySettings,
): Promise<{ status: string }> {
  return request<{ status: string }>("/api/tools/group-history", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(settings),
  })
}
