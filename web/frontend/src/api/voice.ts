import { requestJson } from "@/api/http"

export interface VoiceProviderConfig {
  base_url: string
  model: string
  design_model?: string
  default_mode: string
  default_voice: string
  default_style?: string
  voice_design?: string
  voice_design_mode?: string
  default_instruction?: string
  instruction_mode?: string
  optimize_text_preview: boolean
  sample_rate?: number
  api_key_set: boolean
  supported_modes: string[]
}

export interface VoiceProviderVoiceOption {
  id: string
  label: string
  language?: string
  gender?: string
}

export interface VoiceProviderPreset {
  id: string
  base_url: string
  model: string
  design_model?: string
  default_voice: string
  sample_rate?: number
  supported_modes: string[]
  voices?: VoiceProviderVoiceOption[]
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
  voice_design_mode?: string
  default_instruction?: string
  instruction_mode?: string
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

export interface VoiceTestRequest {
  provider: string
  profile: VoiceProviderUpdate
}

export interface VoiceTestResponse {
  ok: boolean
  provider: string
  latency_ms: number
  audio_bytes: number
}

export interface VoiceCacheCleanupResponse {
  removed_files: number
  freed_bytes: number
}

export async function getVoiceConfig(): Promise<VoiceConfig> {
  return requestJson<VoiceConfig>("/api/voice/config")
}

export async function updateVoiceConfig(
  update: VoiceConfigUpdate,
): Promise<{ status: string }> {
  return requestJson<{ status: string }>("/api/voice/config", {
    method: "PUT",
    body: JSON.stringify(update),
  })
}

export async function testVoiceConfig(
  test: VoiceTestRequest,
): Promise<VoiceTestResponse> {
  return requestJson<VoiceTestResponse>("/api/voice/test", {
    method: "POST",
    body: JSON.stringify(test),
  })
}

export async function cleanVoiceCache(): Promise<VoiceCacheCleanupResponse> {
  return requestJson<VoiceCacheCleanupResponse>("/api/voice/cache/clean", {
    method: "POST",
  })
}
