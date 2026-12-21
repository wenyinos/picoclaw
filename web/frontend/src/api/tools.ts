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
