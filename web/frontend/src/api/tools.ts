import { requestJson } from "@/api/http"

export interface ToolSupportItem {
  name: string
  description: string
  category: string
  config_key: string
  status: "enabled" | "disabled" | "blocked"
  reason_code?: string
  private_enabled: boolean
  group_enabled: boolean
  group_locked: boolean
}

interface ToolsResponse {
  tools: ToolSupportItem[]
}

interface ToolActionResponse {
  status: string
}

export interface WebSearchProviderOption {
  id: string
  label: string
  configured: boolean
  current: boolean
  requires_auth: boolean
}

export interface WebSearchProviderConfig {
  enabled: boolean
  max_results: number
  base_url?: string
  api_key?: string
  api_keys?: string[]
  model?: string
  api_key_set?: boolean
}

export interface WebSearchConfigResponse {
  provider: string
  current_service: string
  prefer_native: boolean
  proxy?: string
  providers: WebSearchProviderOption[]
  settings: Record<string, WebSearchProviderConfig>
}

export async function getTools(): Promise<ToolsResponse> {
  return requestJson<ToolsResponse>("/api/tools")
}

export async function setToolEnabled(
  name: string,
  enabled: boolean,
): Promise<ToolActionResponse> {
  return requestJson<ToolActionResponse>(
    `/api/tools/${encodeURIComponent(name)}/state`,
    {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    },
  )
}

export async function setToolScope(
  name: string,
  privateEnabled: boolean,
  groupEnabled: boolean,
): Promise<ToolActionResponse> {
  return requestJson<ToolActionResponse>(
    `/api/tools/${encodeURIComponent(name)}/state`,
    {
      method: "PUT",
      body: JSON.stringify({
        private_enabled: privateEnabled,
        group_enabled: groupEnabled,
      }),
    },
  )
}

export async function getWebSearchConfig(): Promise<WebSearchConfigResponse> {
  return requestJson<WebSearchConfigResponse>("/api/tools/web-search-config")
}

export async function updateWebSearchConfig(
  payload: WebSearchConfigResponse,
): Promise<WebSearchConfigResponse> {
  return requestJson<WebSearchConfigResponse>("/api/tools/web-search-config", {
    method: "PUT",
    body: JSON.stringify(payload),
  })
}

export interface MediaProviderConfig {
  base_url?: string
  submit_path?: string
  query_path?: string
  short_path?: string
  language?: string
  file_path?: string
  stream_path?: string
  file_base_url?: string
  model?: string
  task_id?: number
  size?: string
  timeout_seconds?: number
  poll_interval_seconds?: number
  download_timeout_seconds?: number
  public_base_url?: string
  device_uuid?: string
  api_key_set: boolean
  app_id_set: boolean
}

export interface MediaImageConfig {
  active_provider: string
  providers: Record<string, MediaProviderConfig>
}

export interface MediaASRConfig {
  auto_transcribe_inbound: boolean
  active_provider: string
  providers: Record<string, MediaProviderConfig>
}

export interface MediaConfigResponse {
  generate_image: MediaImageConfig
  transcribe_audio: MediaASRConfig
}

export interface MediaProviderUpdate {
  base_url?: string
  submit_path?: string
  query_path?: string
  short_path?: string
  language?: string
  file_path?: string
  stream_path?: string
  file_base_url?: string
  model?: string
  task_id?: number
  size?: string
  timeout_seconds?: number
  poll_interval_seconds?: number
  download_timeout_seconds?: number
  public_base_url?: string
  device_uuid?: string
  api_key?: string
  app_id?: string
  clear_api_key?: boolean
  clear_app_id?: boolean
}

export interface MediaConfigUpdate {
  generate_image?: {
    active_provider: string
    providers: Record<string, MediaProviderUpdate>
  }
  transcribe_audio?: {
    auto_transcribe_inbound: boolean
    active_provider: string
    providers: Record<string, MediaProviderUpdate>
  }
}

export async function getMediaConfig(): Promise<MediaConfigResponse> {
  return requestJson<MediaConfigResponse>("/api/tools/media-config")
}

export async function updateMediaConfig(
  payload: MediaConfigUpdate,
): Promise<MediaConfigResponse> {
  return requestJson<MediaConfigResponse>("/api/tools/media-config", {
    method: "PUT",
    body: JSON.stringify(payload),
  })
}

export interface ImageCacheCleanupResponse {
  removed_files: number
  freed_bytes: number
}

export async function cleanImageCache(): Promise<ImageCacheCleanupResponse> {
  return requestJson<ImageCacheCleanupResponse>(
    "/api/tools/image-cache/clean",
    {
      method: "POST",
    },
  )
}
