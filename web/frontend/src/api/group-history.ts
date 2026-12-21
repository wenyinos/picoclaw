import { requestJson } from "@/api/http"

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

export async function getGroupHistorySettings(): Promise<GroupHistorySettings> {
  return requestJson<GroupHistorySettings>("/api/tools/group-history")
}

export async function saveGroupHistorySettings(
  settings: GroupHistorySettings,
): Promise<{ status: string }> {
  return requestJson<{ status: string }>("/api/tools/group-history", {
    method: "PUT",
    body: JSON.stringify(settings),
  })
}
