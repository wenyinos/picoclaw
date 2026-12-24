import { requestJson } from "@/api/http"

export type ChannelConfig = Record<string, unknown>
export type AppConfig = Record<string, unknown>

export interface SupportedChannel {
  name: string
  display_name?: string
  config_key: string
  variant?: string
  voice_capable?: boolean
  instance?: boolean
  type?: string
}

export interface ChannelConfigResponse {
  config: ChannelConfig
  configured_secrets: string[]
  config_key: string
  variant?: string
  agent_ids?: string[]
}

export interface ChannelTestResult {
  ok: boolean
  stage: string
  reason_code: string
  http_status?: number
  latency_ms: number
  detail?: string
}

interface ChannelsCatalogResponse {
  channels: SupportedChannel[]
}

interface ConfigActionResponse {
  status: string
  errors?: string[]
}

export async function getChannelsCatalog(): Promise<ChannelsCatalogResponse> {
  return requestJson<ChannelsCatalogResponse>("/api/channels/catalog")
}

export async function getAppConfig(): Promise<AppConfig> {
  return requestJson<AppConfig>("/api/config")
}

export async function getChannelConfig(
  channelName: string,
): Promise<ChannelConfigResponse> {
  return requestJson<ChannelConfigResponse>(
    `/api/channels/${encodeURIComponent(channelName)}/config`,
  )
}

export async function testChannel(
  channelName: string,
): Promise<ChannelTestResult> {
  return requestJson<ChannelTestResult>(
    `/api/channels/${encodeURIComponent(channelName)}/test`,
    { method: "POST" },
  )
}

export async function createChannelInstance(
  name: string,
  type: string,
): Promise<{ channel: SupportedChannel }> {
  return requestJson<{ channel: SupportedChannel }>("/api/channels/instances", {
    method: "POST",
    body: JSON.stringify({ name, type }),
  })
}

export async function deleteChannelInstance(
  name: string,
): Promise<{ status: string }> {
  return requestJson<{ status: string }>(
    `/api/channels/instances/${encodeURIComponent(name)}`,
    { method: "DELETE" },
  )
}

export async function patchAppConfig(
  patch: Record<string, unknown>,
): Promise<ConfigActionResponse> {
  return requestJson<ConfigActionResponse>("/api/config", {
    method: "PATCH",
    body: JSON.stringify(patch),
  })
}

export async function resetAppConfig(): Promise<ConfigActionResponse> {
  return requestJson<ConfigActionResponse>("/api/config/reset", {
    method: "POST",
  })
}

// WeChat QR login flow API

export interface WeixinFlowResponse {
  flow_id: string
  status: "wait" | "scaned" | "confirmed" | "expired" | "error"
  qr_data_uri?: string
  account_id?: string
  error?: string
}

export interface WecomFlowResponse {
  flow_id: string
  status: "wait" | "scaned" | "confirmed" | "expired" | "error"
  qr_data_uri?: string
  bot_id?: string
  error?: string
}

export async function startWeixinFlow(): Promise<WeixinFlowResponse> {
  return requestJson<WeixinFlowResponse>("/api/weixin/flows", {
    method: "POST",
  })
}

export async function pollWeixinFlow(
  flowID: string,
): Promise<WeixinFlowResponse> {
  return requestJson<WeixinFlowResponse>(
    `/api/weixin/flows/${encodeURIComponent(flowID)}`,
  )
}

export async function startWecomFlow(): Promise<WecomFlowResponse> {
  return requestJson<WecomFlowResponse>("/api/wecom/flows", { method: "POST" })
}

export async function pollWecomFlow(
  flowID: string,
): Promise<WecomFlowResponse> {
  return requestJson<WecomFlowResponse>(
    `/api/wecom/flows/${encodeURIComponent(flowID)}`,
  )
}

export interface PairingPending {
  code: string
  channel: string
  canonical_id: string
  platform?: string
  platform_id?: string
  username?: string
  display_name?: string
  created_at: string
  expires_at: string
  last_reply_at: string
}

export interface PairingApproved {
  canonical_id: string
  platform?: string
  platform_id?: string
  username?: string
  display_name?: string
  approved_at: string
}

export interface ChannelPairingResponse {
  channel: string
  dm_policy: "pairing" | "allowlist" | "open"
  exempt: boolean
  pending: PairingPending[]
  approved: PairingApproved[]
}

export async function getChannelPairing(
  name: string,
): Promise<ChannelPairingResponse> {
  return requestJson<ChannelPairingResponse>(
    `/api/channels/${encodeURIComponent(name)}/pairing`,
  )
}

export async function approveChannelPairing(
  name: string,
  code: string,
): Promise<ChannelPairingResponse> {
  return requestJson<ChannelPairingResponse>(
    `/api/channels/${encodeURIComponent(name)}/pairing/approve`,
    {
      method: "POST",
      body: JSON.stringify({ code }),
    },
  )
}

export async function rejectChannelPairing(
  name: string,
  code: string,
): Promise<ChannelPairingResponse> {
  return requestJson<ChannelPairingResponse>(
    `/api/channels/${encodeURIComponent(name)}/pairing/reject`,
    {
      method: "POST",
      body: JSON.stringify({ code }),
    },
  )
}

export async function revokeChannelPairing(
  name: string,
  canonicalId: string,
): Promise<ChannelPairingResponse> {
  return requestJson<ChannelPairingResponse>(
    `/api/channels/${encodeURIComponent(name)}/pairing/${encodeURIComponent(canonicalId)}`,
    {
      method: "DELETE",
    },
  )
}

export type { ChannelsCatalogResponse, ConfigActionResponse }
