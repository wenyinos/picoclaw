import { requestJson } from "@/api/http"

export interface InstructionPreset {
  id: string
  name: string
  prompt: string
}

export interface InstructionsLimits {
  max_presets: number
  max_prompt_runes: number
  max_name_runes: number
}

export interface InstructionsDocument {
  enabled: boolean
  active: string
  presets: InstructionPreset[]
  path?: string
  limits?: InstructionsLimits
  revision?: string
}

export interface InstructionsPayload {
  enabled: boolean
  active: string
  presets: InstructionPreset[]
}

export const INSTRUCTIONS_LIMITS: InstructionsLimits = {
  max_presets: 10,
  max_prompt_runes: 8000,
  max_name_runes: 60,
}

export function fetchInstructions(): Promise<InstructionsDocument> {
  return requestJson<InstructionsDocument>("/api/instructions")
}

export function saveInstructions(
  payload: InstructionsPayload,
  expectedRevision: string,
): Promise<{ status: string; path: string; revision?: string }> {
  return requestJson<{ status: string; path: string; revision?: string }>(
    "/api/instructions",
    {
      method: "PUT",
      headers: {
        "If-Match": expectedRevision,
      },
      body: JSON.stringify(payload),
    },
  )
}
