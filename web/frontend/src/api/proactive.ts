import { requestJson } from "@/api/http"

export interface ProactiveTarget {
  bot_id: string
  target_id: string
  channel: string
  chat_id: string
  chat_type?: string
  thread_id?: string
  label?: string
  sync_session?: boolean
  created_at?: string
}

interface TargetsResponse {
  enabled: boolean
  targets: ProactiveTarget[]
}

export interface ProactiveSettings {
  enabled: boolean
  allow_http: boolean
  mirror_user_input: boolean
  deliver_model_answers: boolean
}

export async function getProactiveSettings(): Promise<ProactiveSettings> {
  return requestJson<ProactiveSettings>("/api/proactive/settings")
}

export async function saveProactiveSettings(
  settings: ProactiveSettings,
): Promise<{ status: string }> {
  return requestJson<{ status: string }>("/api/proactive/settings", {
    method: "PUT",
    body: JSON.stringify(settings),
  })
}

export async function listProactiveTargets(): Promise<TargetsResponse> {
  return requestJson<TargetsResponse>("/api/proactive/targets")
}

export async function createProactiveTarget(
  target: ProactiveTarget,
): Promise<{ target: ProactiveTarget }> {
  return requestJson<{ target: ProactiveTarget }>("/api/proactive/targets", {
    method: "POST",
    body: JSON.stringify(target),
  })
}

export async function updateProactiveTarget(
  target: ProactiveTarget,
): Promise<{ target: ProactiveTarget }> {
  return requestJson<{ target: ProactiveTarget }>("/api/proactive/targets", {
    method: "PUT",
    body: JSON.stringify(target),
  })
}

export async function deleteProactiveTarget(
  botId: string,
  targetId: string,
): Promise<{ ok: boolean }> {
  const params = new URLSearchParams({ bot_id: botId, target_id: targetId })
  return requestJson<{ ok: boolean }>(`/api/proactive/targets?${params}`, {
    method: "DELETE",
  })
}

export async function sendProactiveMessage(
  botId: string,
  targetId: string,
  text: string,
  format: "plain" | "markdown" = "plain",
): Promise<{ ok: boolean; outcome: string; message_id: string }> {
  return requestJson<{ ok: boolean; outcome: string; message_id: string }>(
    "/api/proactive/send",
    {
      method: "POST",
      body: JSON.stringify({
        bot_id: botId,
        target_id: targetId,
        text,
        format,
      }),
    },
  )
}
