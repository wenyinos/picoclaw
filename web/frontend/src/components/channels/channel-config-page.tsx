import { IconLoader2 } from "@tabler/icons-react"
import { Link, useNavigate } from "@tanstack/react-router"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { useTranslation } from "react-i18next"

import {
  type ChannelConfig,
  type ChannelTestResult,
  type SupportedChannel,
  createChannelInstance,
  deleteChannelInstance,
  getChannelConfig,
  getChannelsCatalog,
  patchAppConfig,
  testChannel,
} from "@/api/channels"
import { type ArrayFieldFlusher } from "@/components/channels/channel-array-list-field"
import {
  normalizeAllowFromValues,
  serializeStringArrayForSubmit,
} from "@/components/channels/channel-array-utils"
import {
  SECRET_FIELD_MAP,
  buildEditConfig,
  getFieldValueForValidation,
  isSecretField,
} from "@/components/channels/channel-config-fields"
import { getChannelDisplayName } from "@/components/channels/channel-display-name"
import { DingTalkForm } from "@/components/channels/channel-forms/dingtalk-form"
import { DiscordForm } from "@/components/channels/channel-forms/discord-form"
import { FeishuForm } from "@/components/channels/channel-forms/feishu-form"
import { GenericForm } from "@/components/channels/channel-forms/generic-form"
import { MqttForm } from "@/components/channels/channel-forms/mqtt-form"
import { QqForm } from "@/components/channels/channel-forms/qq-form"
import { SlackForm } from "@/components/channels/channel-forms/slack-form"
import { TelegramForm } from "@/components/channels/channel-forms/telegram-form"
import { WecomForm } from "@/components/channels/channel-forms/wecom-form"
import { WeixinForm } from "@/components/channels/channel-forms/weixin-form"
import { ChannelPairingPanel } from "@/components/channels/channel-pairing-panel"
import { ConfigChangeNotice } from "@/components/config-change-notice"
import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { useGateway } from "@/hooks/use-gateway"
import { showSaveSuccessOrRestartToast } from "@/lib/restart-required"
import { refreshGatewayState } from "@/store/gateway"

interface ChannelConfigPageProps {
  channelName: string
}

function asRecord(value: unknown): Record<string, unknown> {
  if (value && typeof value === "object" && !Array.isArray(value)) {
    return value as Record<string, unknown>
  }
  return {}
}

function asString(value: unknown): string {
  return typeof value === "string" ? value : ""
}

function asBool(value: unknown): boolean {
  return value === true
}

function setRecordValueByPath(
  source: Record<string, unknown>,
  pathSegments: string[],
  value: unknown,
): Record<string, unknown> {
  const [segment, ...rest] = pathSegments
  if (!segment) {
    return source
  }
  if (rest.length === 0) {
    return { ...source, [segment]: value }
  }
  return {
    ...source,
    [segment]: setRecordValueByPath(asRecord(source[segment]), rest, value),
  }
}

function setConfigValueByPath(
  source: ChannelConfig,
  fieldPath: string,
  value: unknown,
): ChannelConfig {
  return setRecordValueByPath(source, fieldPath.split("."), value)
}

function serializeGroupTriggerForSubmit(value: unknown): unknown {
  const groupTrigger = asRecord(value)
  if (Object.keys(groupTrigger).length === 0) {
    return value
  }
  return {
    ...groupTrigger,
    prefixes: serializeStringArrayForSubmit(groupTrigger.prefixes),
  }
}

const CHANNEL_COMMON_CONFIG_KEYS = new Set([
  "agent_id",
  "alias",
  "allow_from",
  "dm_policy",
  "group_trigger",
  "placeholder",
  "reasoning_channel_id",
  "typing",
  "voice_enabled",
  "message_mode",
  "context_enhancement",
])

const DM_PAIRING_EXEMPT_TYPES = new Set([
  "pico",
  "pico_client",
  "maixcam",
  "mqtt",
  "slack_webhook",
  "teams_webhook",
])

function normalizeConfig(
  channel: SupportedChannel,
  rawConfig: ChannelConfig,
): ChannelConfig {
  const config = { ...rawConfig }
  if (channel.name === "whatsapp_native") {
    config.use_native = true
  }
  if (channel.name === "whatsapp") {
    config.use_native = false
  }
  return config
}

function buildSavePayload(
  channel: SupportedChannel,
  editConfig: ChannelConfig,
  enabled: boolean,
): ChannelConfig {
  const payload: ChannelConfig = {
    enabled,
    type: channel.type || channel.config_key,
  }
  const settings: ChannelConfig = {}

  for (const [key, value] of Object.entries(editConfig)) {
    if (key.startsWith("_")) continue
    if (key === "enabled") continue
    if (CHANNEL_COMMON_CONFIG_KEYS.has(key)) {
      if (key === "allow_from") {
        payload[key] = serializeStringArrayForSubmit(
          normalizeAllowFromValues(value),
        )
      } else if (key === "group_trigger") {
        payload[key] = serializeGroupTriggerForSubmit(value)
      } else {
        payload[key] = value
      }
      continue
    }
    if (isSecretField(key)) continue

    settings[key] = serializeStringArrayForSubmit(value)
  }

  for (const [secretKey, editKey] of Object.entries(SECRET_FIELD_MAP)) {
    const incoming = asString(editConfig[editKey])
    if (incoming !== "") {
      settings[secretKey] = incoming
      continue
    }
    const existing = asString(editConfig[secretKey]).trim()
    if (existing !== "") {
      settings[secretKey] = existing
    }
  }

  if (channel.name === "whatsapp_native") {
    settings.use_native = true
  }
  if (channel.name === "whatsapp") {
    settings.use_native = false
  }

  if (Object.keys(settings).length > 0) {
    payload.settings = settings
  }

  return payload
}

function isConfigured(
  channel: SupportedChannel,
  config: ChannelConfig,
  configuredSecrets: readonly string[],
): boolean {
  const hasValue = (key: string) =>
    !isMissingRequiredValue(
      getFieldValueForValidation(config, configuredSecrets, key),
    )

  switch (channel.name) {
    case "telegram":
      return hasValue("token")
    case "discord":
      return hasValue("token")
    case "slack":
      return hasValue("bot_token")
    case "feishu":
      return hasValue("app_id") && hasValue("app_secret")
    case "dingtalk":
      return hasValue("client_id") && hasValue("client_secret")
    case "line":
      return hasValue("channel_secret") && hasValue("channel_access_token")
    case "qq":
      return hasValue("app_id") && hasValue("app_secret")
    case "onebot":
      return hasValue("ws_url")
    case "weixin":
      return hasValue("account_id")
    case "wecom":
      return hasValue("bot_id")
    case "wecom_app":
      return (
        hasValue("corp_id") &&
        hasValue("agent_id") &&
        hasValue("secret") &&
        hasValue("token") &&
        hasValue("encoding_aes_key")
      )
    case "email":
      return (
        hasValue("imap_host") &&
        hasValue("smtp_host") &&
        hasValue("username") &&
        hasValue("password")
      )
    case "matrix":
      return (
        hasValue("homeserver") &&
        hasValue("user_id") &&
        (hasValue("access_token") || hasValue("password"))
      )
    case "imessage":
      return true
    case "whatsapp":
      return hasValue("bridge_url")
    case "whatsapp_native":
      return asBool(config.use_native)
    case "pico":
      return hasValue("token")
    case "maixcam":
      return hasValue("host")
    case "irc":
      return hasValue("server")
    case "mqtt":
      return hasValue("broker") && hasValue("agent_id")
    default:
      return false
  }
}

function getRequiredFieldKeys(channelName: string): string[] {
  switch (channelName) {
    case "telegram":
      return ["token"]
    case "discord":
      return ["token"]
    case "slack":
      return ["bot_token"]
    case "feishu":
      return ["app_id", "app_secret"]
    case "dingtalk":
      return ["client_id", "client_secret"]
    case "line":
      return ["channel_secret", "channel_access_token"]
    case "qq":
      return ["app_id", "app_secret"]
    case "onebot":
      return ["ws_url"]
    case "wecom":
      return []
    case "wecom_app":
      return ["corp_id", "agent_id", "secret", "token", "encoding_aes_key"]
    case "email":
      return ["imap_host", "smtp_host", "username", "password"]
    case "matrix":
      return ["homeserver", "user_id"]
    case "imessage":
      return []
    case "whatsapp":
      return ["bridge_url"]
    case "pico":
      return ["token"]
    case "maixcam":
      return ["host"]
    case "irc":
      return ["server"]
    case "mqtt":
      return ["broker", "agent_id"]
    default:
      return []
  }
}

function isMissingRequiredValue(value: unknown): boolean {
  if (value === null || value === undefined) {
    return true
  }
  if (typeof value === "string") {
    return value.trim() === ""
  }
  if (Array.isArray(value)) {
    return value.length === 0
  }
  return false
}

function getChannelDocSlug(channelName: string): string {
  return channelName.replaceAll("_", "-")
}

export function ChannelConfigPage({ channelName }: ChannelConfigPageProps) {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const { state: gatewayState } = useGateway()

  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [fetchError, setFetchError] = useState("")
  const [serverError, setServerError] = useState("")
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const [channel, setChannel] = useState<SupportedChannel | null>(null)
  const [baseConfig, setBaseConfig] = useState<ChannelConfig>({})
  const [editConfig, setEditConfig] = useState<ChannelConfig>({})
  const [configuredSecrets, setConfiguredSecrets] = useState<string[]>([])
  const [enabled, setEnabled] = useState(false)
  const [agentIDs, setAgentIDs] = useState<string[]>([])
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<ChannelTestResult | null>(null)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const [deletingInstance, setDeletingInstance] = useState(false)
  const [arrayFieldResetVersion, setArrayFieldResetVersion] = useState(0)
  const arrayFieldFlushersRef = useRef(new Map<string, ArrayFieldFlusher>())
  const loadRequestIdRef = useRef(0)

  const resetPageState = useCallback(() => {
    arrayFieldFlushersRef.current.clear()
    setChannel(null)
    setBaseConfig({})
    setEditConfig({})
    setConfiguredSecrets([])
    setEnabled(false)
    setAgentIDs([])
    setTestResult(null)
    setFetchError("")
    setServerError("")
    setFieldErrors({})
    setArrayFieldResetVersion((version) => version + 1)
  }, [])

  const loadData = useCallback(
    async (silent = false) => {
      const requestId = loadRequestIdRef.current + 1
      loadRequestIdRef.current = requestId
      if (!silent) setLoading(true)
      try {
        const catalog = await getChannelsCatalog()
        if (loadRequestIdRef.current !== requestId) return
        const matched =
          catalog.channels.find((item) => item.name === channelName) ?? null

        if (!matched) {
          resetPageState()
          setFetchError(
            t("channels.page.notFound", {
              name: channelName,
            }),
          )
          return
        }

        const channelConfig = await getChannelConfig(channelName)
        if (loadRequestIdRef.current !== requestId) return
        const raw = asRecord(channelConfig.config)
        const normalized = normalizeConfig(matched, raw)

        setChannel(matched)
        setBaseConfig(normalized)
        setEditConfig(buildEditConfig(matched.name, normalized))
        setConfiguredSecrets(channelConfig.configured_secrets ?? [])
        setAgentIDs(channelConfig.agent_ids ?? [])
        setTestResult(null)
        setEnabled(asBool(normalized.enabled))
        setFetchError("")
        setServerError("")
        setFieldErrors({})
      } catch (e) {
        if (loadRequestIdRef.current !== requestId) return
        setConfiguredSecrets([])
        setFetchError(e instanceof Error ? e.message : t("channels.loadError"))
      } finally {
        if (!silent && loadRequestIdRef.current === requestId) {
          setLoading(false)
        }
      }
    },
    [channelName, resetPageState, t],
  )

  useEffect(() => {
    resetPageState()
    setLoading(true)
    loadData()
  }, [loadData, resetPageState])

  const previousGatewayStatusRef = useRef(gatewayState)
  useEffect(() => {
    const previousStatus = previousGatewayStatusRef.current
    if (previousStatus !== "running" && gatewayState === "running") {
      void loadData()
    }
    previousGatewayStatusRef.current = gatewayState
  }, [gatewayState, loadData])

  const configured = useMemo(() => {
    if (!channel) return false
    return isConfigured(channel, editConfig, configuredSecrets)
  }, [channel, configuredSecrets, editConfig])

  const isDirty = useMemo(() => {
    if (loading || !channel || channel.name !== channelName) return false
    const basePayload = buildSavePayload(
      channel,
      buildEditConfig(channel.name, baseConfig),
      asBool(baseConfig.enabled),
    )
    const currentPayload = buildSavePayload(channel, editConfig, enabled)
    return JSON.stringify(basePayload) !== JSON.stringify(currentPayload)
  }, [baseConfig, channel, channelName, editConfig, enabled, loading])

  const docsUrl = useMemo(() => {
    if (!channel) return ""
    const language = (
      i18n.resolvedLanguage ??
      i18n.language ??
      ""
    ).toLowerCase()
    const base = language.startsWith("zh")
      ? "https://wenyinos.github.io/picoclaw/zh-Hans/docs/channels"
      : "https://wenyinos.github.io/picoclaw/docs/channels"
    return `${base}/${getChannelDocSlug(channel.name)}`
  }, [channel, i18n.language, i18n.resolvedLanguage])

  const channelDisplayName = useMemo(() => {
    if (!channel) return channelName
    return getChannelDisplayName(channel, t)
  }, [channel, channelName, t])

  const handleAddInstance = async () => {
    if (!channel) return
    const name = window
      .prompt(
        t(
          "channels.page.instanceNamePrompt",
          "Name for the new bot instance (letters, numbers, - and _):",
        ),
      )
      ?.trim()
    if (!name) return
    try {
      await createChannelInstance(name, channel.type ?? channel.config_key)
      void navigate({ to: "/channels/$name", params: { name } })
    } catch (err: unknown) {
      setServerError(err instanceof Error ? err.message : String(err))
    }
  }

  const handleDeleteInstance = () => {
    if (!channel?.instance) return
    setDeleteConfirmOpen(true)
  }

  const confirmDeleteInstance = async () => {
    if (!channel?.instance) return
    setDeletingInstance(true)
    try {
      await deleteChannelInstance(channel.name)
      setDeleteConfirmOpen(false)
      void navigate({ to: "/channels" })
    } catch (err: unknown) {
      setServerError(err instanceof Error ? err.message : String(err))
    } finally {
      setDeletingInstance(false)
    }
  }

  const handleTestConnection = async () => {
    setTesting(true)
    setTestResult(null)
    try {
      setTestResult(await testChannel(channelName))
    } catch (err: unknown) {
      setTestResult({
        ok: false,
        stage: "request",
        reason_code: "request_failed",
        latency_ms: 0,
        detail: err instanceof Error ? err.message : String(err),
      })
    } finally {
      setTesting(false)
    }
  }

  const copyTestResult = async () => {
    if (!testResult) return
    try {
      await navigator.clipboard.writeText(JSON.stringify(testResult, null, 2))
    } catch {
      // Clipboard access is best effort; the result stays visible on screen.
    }
  }

  const hidesPageLevelEnableToggle = channel?.name === "wecom"
  const voiceCapable = channel?.voice_capable !== false
  const voiceEnabled = asBool(editConfig.voice_enabled)
  const channelAlias = asString(editConfig.alias)
  const channelAgentID = asString(editConfig.agent_id)
  const messageMode = asString(editConfig.message_mode) || "steer"
  const dmPolicy = asString(editConfig.dm_policy) || "pairing"
  const supportsDMPairing =
    channel != null &&
    !DM_PAIRING_EXEMPT_TYPES.has((channel.config_key || "").toLowerCase()) &&
    !DM_PAIRING_EXEMPT_TYPES.has((channel.name || "").toLowerCase()) &&
    !DM_PAIRING_EXEMPT_TYPES.has((channel.type || "").toLowerCase())
  const contextEnhancement = asRecord(editConfig.context_enhancement)
  const groupScene = asRecord(contextEnhancement.group)
  const privateScene = asRecord(contextEnhancement.private)
  const updateScene = (
    scene: "group" | "private",
    key: string,
    value: unknown,
  ) => {
    handleChange("context_enhancement", {
      ...contextEnhancement,
      [scene]: { ...asRecord(contextEnhancement[scene]), [key]: value },
    })
  }

  const hiddenKeys = useMemo(() => {
    if (!channel) return []
    if (channel.name === "whatsapp") {
      return ["use_native"]
    }
    if (channel.name === "whatsapp_native") {
      return ["use_native", "bridge_url"]
    }
    return []
  }, [channel])
  const requiredKeys = useMemo(
    () => getRequiredFieldKeys(channelName),
    [channelName],
  )

  const handleChange = useCallback((key: string, value: unknown) => {
    const normalizedKey = key.startsWith("_") ? key.slice(1) : key
    setEditConfig((prev) => ({ ...prev, [key]: value }))
    setFieldErrors((prev) => {
      if (!(key in prev) && !(normalizedKey in prev)) {
        return prev
      }
      const next = { ...prev }
      delete next[key]
      delete next[normalizedKey]
      return next
    })
  }, [])

  const registerArrayFieldFlusher = useCallback(
    (fieldPath: string, flusher: ArrayFieldFlusher | null) => {
      if (flusher) {
        arrayFieldFlushersRef.current.set(fieldPath, flusher)
        return
      }
      arrayFieldFlushersRef.current.delete(fieldPath)
    },
    [],
  )

  const flushPendingArrayFieldDrafts = useCallback(
    (sourceConfig: ChannelConfig): ChannelConfig => {
      let nextConfig = sourceConfig
      for (const [fieldPath, flusher] of arrayFieldFlushersRef.current) {
        const flushedValue = flusher()
        if (flushedValue === null) {
          continue
        }
        nextConfig = setConfigValueByPath(nextConfig, fieldPath, flushedValue)
      }
      return nextConfig
    },
    [],
  )

  const handleReset = () => {
    if (!channel) return
    setEditConfig(buildEditConfig(channel.name, baseConfig))
    setEnabled(asBool(baseConfig.enabled))
    setServerError("")
    setFieldErrors({})
    setArrayFieldResetVersion((version) => version + 1)
  }

  const handleSave = async () => {
    if (!channel) return

    const preparedEditConfig = flushPendingArrayFieldDrafts(editConfig)
    if (preparedEditConfig !== editConfig) {
      setEditConfig(preparedEditConfig)
    }

    const missingRequiredFields = requiredKeys.filter((key) =>
      isMissingRequiredValue(
        getFieldValueForValidation(preparedEditConfig, configuredSecrets, key),
      ),
    )
    if (missingRequiredFields.length > 0) {
      const requiredFieldError = t("channels.validation.requiredField")
      const nextFieldErrors: Record<string, string> = {}
      for (const key of missingRequiredFields) {
        nextFieldErrors[key] = requiredFieldError
      }
      setFieldErrors(nextFieldErrors)
      setServerError("")
      return
    }

    setSaving(true)
    setServerError("")
    setFieldErrors({})
    try {
      const savePayload = buildSavePayload(channel, preparedEditConfig, enabled)
      await patchAppConfig({
        channel_list: {
          [channel.config_key]: savePayload,
        },
      })
      await loadData()
      const gateway = await refreshGatewayState({ force: true })
      showSaveSuccessOrRestartToast(
        t,
        t("channels.page.saveSuccess"),
        channelDisplayName,
        gateway?.restartRequired === true,
      )
    } catch (e) {
      const message =
        e instanceof Error ? e.message : t("channels.page.saveError")
      setServerError(message)
    } finally {
      setSaving(false)
    }
  }

  const handleWeixinBindSuccess = useCallback(async () => {
    try {
      setEnabled(true)
      await Promise.all([loadData(true), refreshGatewayState({ force: true })])
    } catch (e) {
      const message =
        e instanceof Error ? e.message : t("channels.page.saveError")
      setServerError(message)
      await loadData(true)
    }
  }, [loadData, t])

  const handleWecomBindSuccess = useCallback(async () => {
    try {
      setEnabled(true)
      await Promise.all([loadData(true), refreshGatewayState({ force: true })])
    } catch (e) {
      const message =
        e instanceof Error ? e.message : t("channels.page.saveError")
      setServerError(message)
      await loadData(true)
    }
  }, [loadData, t])

  const handleWecomEnabledChange = useCallback(
    async (nextEnabled: boolean) => {
      try {
        setEnabled(nextEnabled)
        await Promise.all([
          loadData(true),
          refreshGatewayState({ force: true }),
        ])
      } catch (e) {
        const message =
          e instanceof Error ? e.message : t("channels.page.saveError")
        setServerError(message)
        await loadData(true)
      }
    },
    [loadData, t],
  )

  const renderForm = () => {
    if (!channel) return null
    const isEdit = configured

    switch (channel.name) {
      case "telegram":
        return (
          <TelegramForm
            config={editConfig}
            onChange={handleChange}
            configuredSecrets={configuredSecrets}
            fieldErrors={fieldErrors}
            registerArrayFieldFlusher={registerArrayFieldFlusher}
            arrayFieldResetVersion={arrayFieldResetVersion}
          />
        )
      case "discord":
        return (
          <DiscordForm
            config={editConfig}
            onChange={handleChange}
            configuredSecrets={configuredSecrets}
            fieldErrors={fieldErrors}
            registerArrayFieldFlusher={registerArrayFieldFlusher}
            arrayFieldResetVersion={arrayFieldResetVersion}
          />
        )
      case "slack":
        return (
          <SlackForm
            config={editConfig}
            onChange={handleChange}
            configuredSecrets={configuredSecrets}
            fieldErrors={fieldErrors}
            registerArrayFieldFlusher={registerArrayFieldFlusher}
            arrayFieldResetVersion={arrayFieldResetVersion}
          />
        )
      case "feishu":
        return (
          <FeishuForm
            config={editConfig}
            onChange={handleChange}
            configuredSecrets={configuredSecrets}
            fieldErrors={fieldErrors}
            registerArrayFieldFlusher={registerArrayFieldFlusher}
            arrayFieldResetVersion={arrayFieldResetVersion}
          />
        )
      case "qq":
        return (
          <QqForm
            config={editConfig}
            onChange={handleChange}
            configuredSecrets={configuredSecrets}
            fieldErrors={fieldErrors}
            registerArrayFieldFlusher={registerArrayFieldFlusher}
            arrayFieldResetVersion={arrayFieldResetVersion}
          />
        )
      case "dingtalk":
        return (
          <>
            <DingTalkForm config={editConfig} onChange={handleChange} />
            <GenericForm
              config={editConfig}
              onChange={handleChange}
              configuredSecrets={configuredSecrets}
              hiddenKeys={[...hiddenKeys, "reply_format", "card_menu"]}
              requiredKeys={requiredKeys}
              supportsStreaming
              fieldErrors={fieldErrors}
              registerArrayFieldFlusher={registerArrayFieldFlusher}
              arrayFieldResetVersion={arrayFieldResetVersion}
            />
          </>
        )
      case "mqtt":
        return (
          <MqttForm
            config={editConfig}
            onChange={handleChange}
            configuredSecrets={configuredSecrets}
            fieldErrors={fieldErrors}
          />
        )
      case "weixin":
        return (
          <WeixinForm
            config={editConfig}
            onChange={handleChange}
            isEdit={isEdit}
            onBindSuccess={() => void handleWeixinBindSuccess()}
            registerArrayFieldFlusher={registerArrayFieldFlusher}
            arrayFieldResetVersion={arrayFieldResetVersion}
          />
        )
      case "wecom":
        return (
          <>
            <WecomForm
              config={editConfig}
              isEdit={isEdit}
              onBindSuccess={() => void handleWecomBindSuccess()}
              onEnabledChange={(nextEnabled) =>
                void handleWecomEnabledChange(nextEnabled)
              }
            />
            <GenericForm
              config={editConfig}
              onChange={handleChange}
              configuredSecrets={configuredSecrets}
              hiddenKeys={[...hiddenKeys, "bot_id"]}
              requiredKeys={requiredKeys}
              supportsStreaming
              fieldErrors={fieldErrors}
              registerArrayFieldFlusher={registerArrayFieldFlusher}
              arrayFieldResetVersion={arrayFieldResetVersion}
            />
          </>
        )
      default:
        return (
          <GenericForm
            config={editConfig}
            onChange={handleChange}
            configuredSecrets={configuredSecrets}
            hiddenKeys={hiddenKeys}
            requiredKeys={requiredKeys}
            supportsStreaming={channel?.name === "pico"}
            fieldErrors={fieldErrors}
            registerArrayFieldFlusher={registerArrayFieldFlusher}
            arrayFieldResetVersion={arrayFieldResetVersion}
          />
        )
    }
  }

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        title={channelDisplayName}
        titleExtra={
          channel &&
          docsUrl && (
            <a
              href={docsUrl}
              target="_blank"
              rel="noreferrer"
              className="text-muted-foreground hover:text-foreground text-xs underline underline-offset-2"
            >
              {t("channels.page.docLink")}
            </a>
          )
        }
      />

      <div className="flex min-h-0 flex-1 justify-center overflow-y-auto px-4 pb-8 sm:px-6">
        {loading ? (
          <div className="flex items-center justify-center py-20">
            <IconLoader2 className="text-muted-foreground size-6 animate-spin" />
          </div>
        ) : fetchError ? (
          <div className="text-destructive bg-destructive/10 rounded-lg px-4 py-3 text-sm">
            {fetchError}
          </div>
        ) : (
          <div className="w-full max-w-4xl space-y-6 pt-5">
            {!hidesPageLevelEnableToggle && (
              <div className="bg-card text-card-foreground border-border/60 flex items-center justify-between rounded-xl border px-6 py-4 shadow-sm">
                <p className="text-sm font-medium">
                  {t("channels.page.enableLabel")}
                </p>
                <Switch checked={enabled} onCheckedChange={setEnabled} />
              </div>
            )}

            <div className="bg-card text-card-foreground border-border/60 flex flex-wrap items-center justify-between gap-4 rounded-xl border px-6 py-4 shadow-sm">
              <div className="space-y-1">
                <p className="text-sm font-medium">
                  {t("channels.page.multiBotLabel", "Multiple bots")}
                </p>
                <p className="text-muted-foreground text-sm">
                  {t(
                    "channels.page.multiBotHint",
                    "Add another instance of this channel with its own settings and session.",
                  )}
                </p>
              </div>
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  onClick={() => void handleAddInstance()}
                >
                  {t("channels.page.addInstance", "Add bot")}
                </Button>
                {channel?.instance ? (
                  <Button
                    variant="outline"
                    className="text-destructive"
                    onClick={handleDeleteInstance}
                  >
                    {t("channels.page.deleteInstance", "Delete instance")}
                  </Button>
                ) : null}
              </div>
            </div>

            <div className="bg-card text-card-foreground border-border/60 space-y-4 rounded-xl border px-6 py-5 shadow-sm">
              <div className="space-y-1">
                <p className="text-sm font-medium">
                  {t("channels.page.botIdentityLabel", "Bot identity")}
                </p>
                <p className="text-muted-foreground text-sm">
                  {t(
                    "channels.page.botIdentityHint",
                    "The alias is only shown in this console. The agent binding applies when a chat has no /workspace override.",
                  )}
                </p>
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="space-y-1">
                  <p className="text-muted-foreground text-xs font-medium">
                    {t("channels.page.aliasLabel", "Console alias")}
                  </p>
                  <Input
                    value={channelAlias}
                    onChange={(e) => handleChange("alias", e.target.value)}
                    placeholder={t(
                      "channels.page.aliasPlaceholder",
                      "e.g. Support bot",
                    )}
                    maxLength={64}
                  />
                </div>
                <div className="space-y-1">
                  <p className="text-muted-foreground text-xs font-medium">
                    {t("channels.page.agentBindingLabel", "Bound agent")}
                  </p>
                  <Select
                    value={channelAgentID || "__default__"}
                    onValueChange={(value) =>
                      handleChange(
                        "agent_id",
                        value === "__default__" ? "" : value,
                      )
                    }
                  >
                    <SelectTrigger className="h-9">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="__default__">
                        {t(
                          "channels.page.agentBindingDefault",
                          "Default routing",
                        )}
                      </SelectItem>
                      {agentIDs.map((id) => (
                        <SelectItem key={id} value={id}>
                          {id}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <div className="border-border/50 flex flex-wrap items-center gap-3 border-t pt-4">
                <Button
                  variant="outline"
                  disabled={testing}
                  onClick={() => void handleTestConnection()}
                >
                  {testing ? (
                    <IconLoader2 className="size-4 animate-spin" />
                  ) : null}
                  {t("channels.page.testConnection", "Test connection")}
                </Button>
                <p className="text-muted-foreground text-xs">
                  {t(
                    "channels.page.testConnectionHint",
                    "Uses the saved configuration; no agent session or model call is created.",
                  )}
                </p>
              </div>
              {testResult ? (
                <div className="bg-muted/40 space-y-2 rounded-lg border px-4 py-3 text-xs">
                  <div className="flex flex-wrap items-center gap-3">
                    <span
                      className={
                        testResult.ok ? "text-emerald-600" : "text-destructive"
                      }
                    >
                      {testResult.ok
                        ? t("channels.page.testResultOk", "Connected")
                        : t("channels.page.testResultFail", "Failed")}
                    </span>
                    <span className="font-mono">{testResult.reason_code}</span>
                    <span className="font-mono">{testResult.stage}</span>
                    <span className="font-mono">{testResult.latency_ms}ms</span>
                    {testResult.http_status ? (
                      <span className="font-mono">
                        HTTP {testResult.http_status}
                      </span>
                    ) : null}
                    <Button
                      variant="ghost"
                      size="sm"
                      className="ml-auto h-6 px-2 text-xs"
                      onClick={() => void copyTestResult()}
                    >
                      {t("channels.page.testResultCopy", "Copy diagnostics")}
                    </Button>
                  </div>
                  {testResult.detail ? (
                    <p className="text-muted-foreground break-words">
                      {testResult.detail}
                    </p>
                  ) : null}
                </div>
              ) : null}
            </div>

            <div className="bg-card text-card-foreground border-border/60 flex items-center justify-between gap-6 rounded-xl border px-6 py-4 shadow-sm">
              <div className="space-y-1">
                <p className="text-sm font-medium">
                  {t("channels.page.voiceLabel", "Allow voice replies")}
                </p>
                <p className="text-muted-foreground text-sm">
                  {voiceCapable
                    ? t(
                        "channels.page.voiceHint",
                        "Requires a voice provider configured on the Voice page.",
                      )
                    : t(
                        "channels.page.voiceUnsupported",
                        "This channel cannot send audio.",
                      )}
                </p>
                <Link
                  to="/voice"
                  className="text-muted-foreground hover:text-foreground text-xs underline underline-offset-2"
                >
                  {t("channels.page.voiceSettings", "Open voice settings")}
                </Link>
              </div>
              <Switch
                checked={voiceEnabled}
                disabled={!voiceCapable}
                onCheckedChange={(checked) =>
                  handleChange("voice_enabled", checked)
                }
              />
            </div>

            <div className="bg-card text-card-foreground border-border/60 space-y-5 rounded-xl border px-6 py-5 shadow-sm">
              <div className="flex items-start justify-between gap-6">
                <div className="space-y-1">
                  <p className="text-sm font-medium">
                    {t(
                      "channels.page.messageModeLabel",
                      "New messages while a task is running",
                    )}
                  </p>
                  <p className="text-muted-foreground text-sm">
                    {t(
                      "channels.page.messageModeHint",
                      "Steer injects the message at the next step; queue waits for the current task to finish.",
                    )}
                  </p>
                </div>
                <Select
                  value={messageMode}
                  onValueChange={(value) => handleChange("message_mode", value)}
                >
                  <SelectTrigger className="w-40">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="steer">
                      {t("channels.page.messageModeSteer", "Steer")}
                    </SelectItem>
                    <SelectItem value="queue">
                      {t("channels.page.messageModeQueue", "Queue")}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="border-border/50 space-y-4 border-t pt-4">
                <div className="space-y-1">
                  <p className="text-sm font-medium">
                    {t(
                      "channels.page.contextEnhancementLabel",
                      "Context enhancement",
                    )}
                  </p>
                  <p className="text-muted-foreground text-sm">
                    {t(
                      "channels.page.contextEnhancementHint",
                      "Optionally prepend source metadata and guidance to inbound messages. Off by default.",
                    )}
                  </p>
                </div>

                {(["group", "private"] as const).map((scene) => {
                  const sceneConfig =
                    scene === "group" ? groupScene : privateScene
                  const enabled = asBool(sceneConfig.enabled)
                  const fields = Array.isArray(sceneConfig.fields)
                    ? (sceneConfig.fields as string[]).join(", ")
                    : ""
                  return (
                    <div
                      key={scene}
                      className="space-y-3 rounded-lg border p-4"
                    >
                      <div className="flex items-center justify-between">
                        <p className="text-sm font-medium">
                          {scene === "group"
                            ? t("channels.page.contextGroup", "Group chats")
                            : t(
                                "channels.page.contextPrivate",
                                "Private chats",
                              )}
                        </p>
                        <Switch
                          checked={enabled}
                          onCheckedChange={(checked) =>
                            updateScene(scene, "enabled", checked)
                          }
                        />
                      </div>
                      {enabled ? (
                        <>
                          <label className="block space-y-1 text-xs">
                            <span className="text-muted-foreground">
                              {t(
                                "channels.page.contextFields",
                                "Fields (comma separated)",
                              )}
                            </span>
                            <input
                              className="border-input bg-background w-full rounded-md border px-3 py-2 text-sm"
                              value={fields}
                              placeholder="senderId"
                              onChange={(e) =>
                                updateScene(
                                  scene,
                                  "fields",
                                  e.target.value
                                    .split(",")
                                    .map((value) => value.trim())
                                    .filter(Boolean),
                                )
                              }
                            />
                          </label>
                          <Textarea
                            value={asString(sceneConfig.prompt)}
                            placeholder={t(
                              "channels.page.contextPrompt",
                              "Optional guidance appended as quoted source context.",
                            )}
                            onChange={(e) =>
                              updateScene(scene, "prompt", e.target.value)
                            }
                          />
                        </>
                      ) : null}
                    </div>
                  )
                })}
              </div>
            </div>

            {supportsDMPairing && channel && (
              <ChannelPairingPanel
                channelName={channel.config_key || channel.name}
                dmPolicy={dmPolicy}
                onPolicyChange={(value) => handleChange("dm_policy", value)}
              />
            )}

            {renderForm()}

            {serverError && (
              <p className="text-destructive text-sm">{serverError}</p>
            )}

            {isDirty && (
              <ConfigChangeNotice
                kind="save"
                title={t("common.saveChangesTitle")}
                description={t("channels.page.savePrompt")}
              />
            )}

            <div className="border-border/60 flex justify-end gap-2 border-t py-4">
              <Button
                variant="outline"
                onClick={handleReset}
                disabled={!isDirty || saving}
              >
                {t("common.reset")}
              </Button>
              <Button onClick={handleSave} disabled={!isDirty || saving}>
                {saving ? t("common.saving") : t("common.save")}
              </Button>
            </div>
          </div>
        )}
      </div>

      <ConfirmDialog
        open={deleteConfirmOpen}
        onOpenChange={setDeleteConfirmOpen}
        title={t("channels.page.deleteInstance", "Delete instance")}
        description={t(
          "channels.page.deleteInstanceConfirm",
          "Delete this bot instance from the configuration?",
        )}
        confirmLabel={t("common.confirm")}
        cancelLabel={t("common.cancel")}
        confirmVariant="destructive"
        busy={deletingInstance}
        onConfirm={() => void confirmDeleteInstance()}
      />
    </div>
  )
}
