import { launcherFetch } from "@/api/http"

export interface VoiceProviderConfig {
  base_url: string
  model: string
  design_model?: string
  default_mode: string
  default_voice: string
  default_style?: string
  voice_design?: string
  default_instruction?: string
  optimize_text_preview: boolean
  sample_rate?: number
  api_key_set: boolean
  supported_modes: string[]
}

export interface VoiceProviderPreset {
  id: string
  base_url: string
  model: string
  design_model?: string
  default_voice: string
  sample_rate?: number
  supported_modes: string[]
}

export interface VoiceCleanupConfig {
  enabled: boolean
  max_age_minutes: number
  interval_minutes: number
}

export interface VoiceConfig {
  enabled: boolean
  active_provider: string
  providers: Record<string, VoiceProviderConfig>
  presets: VoiceProviderPreset[]
  media_cleanup: VoiceCleanupConfig
  ready: boolean
  reason?: string
}

export interface VoiceProviderUpdate {
  base_url: string
  model: string
  design_model?: string
  default_mode: string
  default_voice: string
  default_style?: string
  voice_design?: string
  default_instruction?: string
  optimize_text_preview: boolean
  sample_rate?: number
  api_key?: string
  clear_api_key?: boolean
}

export interface VoiceConfigUpdate {
  enabled: boolean
  active_provider: string
  providers: Record<string, VoiceProviderUpdate>
  media_cleanup: VoiceCleanupConfig
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await launcherFetch(path, options)
  if (!res.ok) {
    let message = `API error: ${res.status} ${res.statusText}`
    try {
      const text = (await res.text()).trim()
      if (text !== "") message = text
    } catch {
      // Keep the default message when the body cannot be read.
    }
    throw new Error(message)
  }
  return res.json() as Promise<T>
}

export async function getVoiceConfig(): Promise<VoiceConfig> {
  return request<VoiceConfig>("/api/voice/config")
}

export async function updateVoiceConfig(
  update: VoiceConfigUpdate,
): Promise<{ status: string }> {
  return request<{ status: string }>("/api/voice/config", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(update),
  })
}
