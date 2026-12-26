import { requestJson } from "@/api/http"

export interface SessionSummary {
  id: string
  title: string
  preview: string
  message_count: number
  created: string
  updated: string
}

export interface SessionDetail {
  id: string
  messages: {
    role: "user" | "assistant"
    content: string
    created_at?: string
    kind?: "normal" | "thought" | "tool_calls"
    model_name?: string
    media?: string[]
    attachments?: {
      type?: "image" | "audio" | "video" | "file"
      url: string
      filename?: string
      content_type?: string
    }[]
    tool_calls?: {
      id?: string
      type?: string
      function?: {
        name?: string
        arguments?: string
      }
      extra_content?: {
        tool_feedback_explanation?: string
      }
    }[]
  }[]
  summary: string
  created: string
  updated: string
  has_more?: boolean
  next_cursor?: string | number | null
}

export async function getSessions(
  offset: number = 0,
  limit: number = 20,
  query: string = "",
): Promise<SessionSummary[]> {
  const params = new URLSearchParams({
    offset: offset.toString(),
    limit: limit.toString(),
  })
  const trimmedQuery = query.trim()
  if (trimmedQuery) {
    params.set("q", trimmedQuery)
  }

  return requestJson<SessionSummary[]>(`/api/sessions?${params.toString()}`, {
    formatError: (res) => `Failed to fetch sessions: ${res.status}`,
  })
}

export async function renameSession(
  id: string,
  title: string,
): Promise<{ ok: boolean; id: string; title: string }> {
  return requestJson<{ ok: boolean; id: string; title: string }>(
    `/api/sessions/${encodeURIComponent(id)}`,
    {
      method: "PATCH",
      body: JSON.stringify({ title }),
      formatError: (res) => `Failed to rename session ${id}: ${res.status}`,
    },
  )
}

export function getSessionExportUrl(
  id: string,
  format: "md" | "json" = "md",
): string {
  return `/api/sessions/${encodeURIComponent(id)}/export?format=${format}`
}

export async function forkSession(
  id: string,
  messageIndex?: number,
  title?: string,
): Promise<{
  ok: boolean
  id: string
  key: string
  title: string
  message_count: number
}> {
  return requestJson<{
    ok: boolean
    id: string
    key: string
    title: string
    message_count: number
  }>(`/api/sessions/${encodeURIComponent(id)}/fork`, {
    method: "POST",
    body: JSON.stringify({
      ...(messageIndex !== undefined ? { message_index: messageIndex } : {}),
      ...(title ? { title } : {}),
    }),
    formatError: (res) => `Failed to fork session ${id}: ${res.status}`,
  })
}

export async function truncateSession(
  id: string,
  messageIndex: number,
): Promise<{
  ok: boolean
  id: string
  kept_messages: number
  gateway_synced: boolean
}> {
  return requestJson<{
    ok: boolean
    id: string
    kept_messages: number
    gateway_synced: boolean
  }>(`/api/sessions/${encodeURIComponent(id)}/truncate`, {
    method: "POST",
    body: JSON.stringify({ message_index: messageIndex }),
    formatError: (res) => `Failed to truncate session ${id}: ${res.status}`,
  })
}

export async function getSessionHistory(
  id: string,
  options?: { limit?: number; before?: string | null },
): Promise<SessionDetail> {
  const params = new URLSearchParams()
  if (options?.limit) {
    params.set("limit", String(options.limit))
  }
  if (options?.before) {
    params.set("before", options.before)
  }
  const query = params.toString()
  return requestJson<SessionDetail>(
    `/api/sessions/${encodeURIComponent(id)}${query ? `?${query}` : ""}`,
    {
      formatError: (res) => `Failed to fetch session ${id}: ${res.status}`,
    },
  )
}

export async function deleteSession(id: string): Promise<void> {
  await requestJson<void>(`/api/sessions/${encodeURIComponent(id)}`, {
    method: "DELETE",
    expectEmpty: true,
    formatError: (res) => `Failed to delete session ${id}: ${res.status}`,
  })
}
