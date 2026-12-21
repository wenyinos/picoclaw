import { isLauncherAuthPathname } from "@/lib/launcher-login-path"

function isLauncherAuthPath(): boolean {
  if (typeof globalThis.location === "undefined") {
    return false
  }
  if (isLauncherAuthPathname(globalThis.location.pathname || "/")) {
    return true
  }
  try {
    return isLauncherAuthPathname(
      new URL(globalThis.location.href).pathname || "/",
    )
  } catch {
    return false
  }
}

const JSON_CONTENT_TYPE_METHODS = new Set(["POST", "PUT", "PATCH", "DELETE"])

/**
 * Same-origin fetch that sends cookies; redirects to launcher login on 401 JSON responses.
 * Skips redirect while already on an auth page (login or setup) to avoid reload loops.
 */
export async function launcherFetch(
  input: RequestInfo | URL,
  init?: RequestInit,
): Promise<Response> {
  const method = (init?.method ?? "GET").toUpperCase()
  const headers = new Headers(init?.headers)
  const isFormDataBody =
    typeof FormData !== "undefined" && init?.body instanceof FormData
  if (
    JSON_CONTENT_TYPE_METHODS.has(method) &&
    !isFormDataBody &&
    !headers.has("Content-Type")
  ) {
    headers.set("Content-Type", "application/json")
  }

  const res = await fetch(input, {
    credentials: "same-origin",
    ...init,
    headers,
  })
  if (res.status === 401) {
    const ct = res.headers.get("content-type") || ""
    if (
      ct.includes("application/json") &&
      typeof globalThis.location !== "undefined" &&
      !isLauncherAuthPath()
    ) {
      globalThis.location.assign("/launcher-login")
    }
  }
  return res
}

export interface RequestJsonOptions extends RequestInit {
  /**
   * Optional custom error message formatter for non-2xx responses.
   */
  formatError?: (res: Response, rawText: string) => string
  /**
   * Optional fallback error message when the response body is empty or unreadable.
   */
  fallbackError?: (res: Response) => string
  /**
   * When true, skips JSON parsing and resolves to `undefined`.
   */
  expectEmpty?: boolean
}

function extractErrorFromJson(raw: string): string | null {
  try {
    const body = JSON.parse(raw) as unknown
    if (typeof body !== "object" || body === null) {
      return null
    }
    const record = body as Record<string, unknown>
    if (Array.isArray(record.errors) && record.errors.length > 0) {
      const items = record.errors.filter(
        (item): item is string =>
          typeof item === "string" && item.trim() !== "",
      )
      if (items.length > 0) {
        return items.join("; ")
      }
    }
    if (typeof record.error === "string" && record.error.trim() !== "") {
      return record.error
    }
    if (typeof record.message === "string" && record.message.trim() !== "") {
      return record.message
    }
    if (typeof record.code === "string" && record.code.trim() !== "") {
      return record.code
    }
    return null
  } catch {
    return null
  }
}

/**
 * Shared JSON request helper built on top of `launcherFetch`.
 * Handles error message extraction and 204 / empty response bodies safely.
 */
export async function requestJson<T>(
  input: RequestInfo | URL,
  init?: RequestJsonOptions,
): Promise<T> {
  const { formatError, fallbackError, expectEmpty, ...fetchInit } = init ?? {}
  const res = await launcherFetch(input, fetchInit)
  if (!res.ok) {
    let raw = ""
    try {
      raw = await res.text()
    } catch {
      // Keep status-based fallback message when the body cannot be read.
    }
    if (formatError) {
      throw new Error(formatError(res, raw))
    }
    const defaultMsg = fallbackError
      ? fallbackError(res)
      : `API error: ${res.status} ${res.statusText}`
    const trimmed = raw.trim()
    if (trimmed === "") {
      throw new Error(defaultMsg)
    }
    throw new Error(extractErrorFromJson(trimmed) ?? trimmed)
  }
  if (expectEmpty || res.status === 204 || res.status === 205) {
    return undefined as T
  }
  const text = await res.text()
  if (text.trim() === "") {
    return undefined as T
  }
  return JSON.parse(text) as T
}
