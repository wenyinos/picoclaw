const PICO_MEDIA_PREFIX = "/pico/media/"

export function isSafePicoMediaPath(raw?: string | null): boolean {
  if (!raw) {
    return false
  }
  const trimmed = raw.trim()
  if (
    !trimmed.startsWith(PICO_MEDIA_PREFIX) ||
    trimmed.includes("\\") ||
    trimmed.includes("..")
  ) {
    return false
  }

  try {
    const parsed = new URL(trimmed, "https://local.invalid")
    return (
      parsed.origin === "https://local.invalid" &&
      parsed.pathname.startsWith(PICO_MEDIA_PREFIX) &&
      !parsed.pathname.includes("..")
    )
  } catch {
    return false
  }
}

export function toSafeHttpUrl(raw?: string | null): string | null {
  if (!raw) {
    return null
  }
  const trimmed = raw.trim()
  if (!trimmed || trimmed.startsWith("//")) {
    return null
  }

  try {
    const url = new URL(trimmed)
    if (url.protocol === "http:" || url.protocol === "https:") {
      return url.href
    }
    return null
  } catch {
    return null
  }
}

export function toSafeAttachmentUrl(raw?: string | null): string | null {
  if (!raw) {
    return null
  }
  const trimmed = raw.trim()
  if (!trimmed) {
    return null
  }

  if (isSafePicoMediaPath(trimmed)) {
    return trimmed
  }

  if (trimmed.toLowerCase().startsWith("blob:")) {
    try {
      const url = new URL(trimmed)
      return url.protocol === "blob:" ? url.href : null
    } catch {
      return null
    }
  }

  return toSafeHttpUrl(trimmed)
}
