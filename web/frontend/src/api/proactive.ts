import { launcherFetch } from "@/api/http"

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

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await launcherFetch(path, options)
  if (!res.ok) {
    let message = `API error: ${res.status} ${res.statusText}`
    try {
      const body = (await res.json()) as { error?: string; code?: string }
      if (typeof body.error === "string" && body.error.trim() !== "") {
        message = body.error
      } else if (typeof body.code === "string") {
        message = body.code
      }
    } catch {
      // ignore
    }
    throw new Error(message)
  }
  return res.json() as Promise<T>
}

export interface ProactiveSettings {
  enabled: boolean
  allow_http: boolean
  mirror_user_input: boolean
  deliver_model_answers: boolean
}

export async function getProactiveSettings(): Promise<ProactiveSettings> {
  return request<ProactiveSettings>("/api/proactive/settings")
}

export async function saveProactiveSettings(
  settings: ProactiveSettings,
): Promise<{ status: string }> {
  return request<{ status: string }>("/api/proactive/settings", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(settings),
  })
}

export async function listProactiveTargets(): Promise<TargetsResponse> {
  return request<TargetsResponse>("/api/proactive/targets")
}

export async function createProactiveTarget(
  target: ProactiveTarget,
): Promise<{ target: ProactiveTarget }> {
  return request<{ target: ProactiveTarget }>("/api/proactive/targets", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(target),
  })
}

export async function updateProactiveTarget(
  target: ProactiveTarget,
): Promise<{ target: ProactiveTarget }> {
  return request<{ target: ProactiveTarget }>("/api/proactive/targets", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(target),
  })
}

export async function deleteProactiveTarget(
  botId: string,
  targetId: string,
): Promise<{ ok: boolean }> {
  const params = new URLSearchParams({ bot_id: botId, target_id: targetId })
  return request<{ ok: boolean }>(`/api/proactive/targets?${params}`, {
    method: "DELETE",
  })
}

export async function sendProactiveMessage(
  botId: string,
  targetId: string,
  text: string,
  format: "plain" | "markdown" = "plain",
): Promise<{ ok: boolean; outcome: string; message_id: string }> {
  return request("/api/proactive/send", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      bot_id: botId,
      target_id: targetId,
      text,
      format,
    }),
  })
}
