import { useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"

import type {
  MediaConfigResponse,
  MediaConfigUpdate,
  MediaProviderConfig,
  MediaProviderUpdate,
} from "@/api/tools"
import { ConfigChangeNotice } from "@/components/config-change-notice"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"

interface MediaSettingsTabProps {
  draft: MediaConfigResponse | null
  isLoading: boolean
  hasError: boolean
  isSaving: boolean
  onSave: (update: MediaConfigUpdate) => void
}

interface ProviderDraft {
  base_url: string
  submit_path: string
  query_path: string
  file_path: string
  stream_path: string
  file_base_url: string
  model: string
  task_id: number
  timeout_seconds: number
  poll_interval_seconds: number
  download_timeout_seconds: number
  public_base_url: string
  device_uuid: string
  api_key: string
  app_id: string
  api_key_set: boolean
  app_id_set: boolean
  clear_api_key: boolean
  clear_app_id: boolean
}

interface MediaDraft {
  generate_image: {
    active_provider: string
    providers: Record<string, ProviderDraft>
  }
  transcribe_audio: {
    auto_transcribe_inbound: boolean
    active_provider: string
    providers: Record<string, ProviderDraft>
  }
}

function toProviderDraft(profile: MediaProviderConfig): ProviderDraft {
  return {
    base_url: profile.base_url ?? "",
    submit_path: profile.submit_path ?? "",
    query_path: profile.query_path ?? "",
    file_path: profile.file_path ?? "",
    stream_path: profile.stream_path ?? "",
    file_base_url: profile.file_base_url ?? "",
    model: profile.model ?? "",
    task_id: profile.task_id ?? 10001,
    timeout_seconds: profile.timeout_seconds ?? 600,
    poll_interval_seconds: profile.poll_interval_seconds ?? 3,
    download_timeout_seconds: profile.download_timeout_seconds ?? 120,
    public_base_url: profile.public_base_url ?? "",
    device_uuid: profile.device_uuid ?? "",
    api_key: "",
    app_id: "",
    api_key_set: profile.api_key_set,
    app_id_set: profile.app_id_set,
    clear_api_key: false,
    clear_app_id: false,
  }
}

function buildDraft(data: MediaConfigResponse): MediaDraft {
  const imageProviders: Record<string, ProviderDraft> = {}
  for (const [id, profile] of Object.entries(data.generate_image.providers)) {
    imageProviders[id] = toProviderDraft(profile)
  }
  const asrProviders: Record<string, ProviderDraft> = {}
  for (const [id, profile] of Object.entries(data.transcribe_audio.providers)) {
    asrProviders[id] = toProviderDraft(profile)
  }
  return {
    generate_image: {
      active_provider: data.generate_image.active_provider,
      providers: imageProviders,
    },
    transcribe_audio: {
      auto_transcribe_inbound: data.transcribe_audio.auto_transcribe_inbound,
      active_provider: data.transcribe_audio.active_provider,
      providers: asrProviders,
    },
  }
}

function providerUpdate(provider: ProviderDraft): MediaProviderUpdate {
  return {
    base_url: provider.base_url.trim(),
    submit_path: provider.submit_path.trim(),
    query_path: provider.query_path.trim(),
    file_path: provider.file_path.trim(),
    stream_path: provider.stream_path.trim(),
    file_base_url: provider.file_base_url.trim(),
    model: provider.model.trim(),
    task_id: provider.task_id,
    timeout_seconds: provider.timeout_seconds,
    poll_interval_seconds: provider.poll_interval_seconds,
    download_timeout_seconds: provider.download_timeout_seconds,
    public_base_url: provider.public_base_url.trim(),
    device_uuid: provider.device_uuid.trim(),
    ...(provider.api_key.trim() ? { api_key: provider.api_key.trim() } : {}),
    ...(provider.app_id.trim() ? { app_id: provider.app_id.trim() } : {}),
    ...(provider.clear_api_key ? { clear_api_key: true } : {}),
    ...(provider.clear_app_id ? { clear_app_id: true } : {}),
  }
}

function buildUpdate(draft: MediaDraft): MediaConfigUpdate {
  const imageProviders: Record<string, MediaProviderUpdate> = {}
  for (const [id, provider] of Object.entries(draft.generate_image.providers)) {
    imageProviders[id] = providerUpdate(provider)
  }
  const asrProviders: Record<string, MediaProviderUpdate> = {}
  for (const [id, provider] of Object.entries(
    draft.transcribe_audio.providers,
  )) {
    asrProviders[id] = providerUpdate(provider)
  }
  return {
    generate_image: {
      active_provider: draft.generate_image.active_provider,
      providers: imageProviders,
    },
    transcribe_audio: {
      auto_transcribe_inbound: draft.transcribe_audio.auto_transcribe_inbound,
      active_provider: draft.transcribe_audio.active_provider,
      providers: asrProviders,
    },
  }
}

export function MediaSettingsTab({
  draft,
  isLoading,
  hasError,
  isSaving,
  onSave,
}: MediaSettingsTabProps) {
  const { t } = useTranslation()
  const [localDraft, setLocalDraft] = useState<MediaDraft | null>(null)

  useEffect(() => {
    if (draft) {
      setLocalDraft(buildDraft(draft))
    }
  }, [draft])

  const isDirty = useMemo(() => {
    if (!draft || !localDraft) {
      return false
    }
    return (
      JSON.stringify(buildUpdate(localDraft)) !==
      JSON.stringify(stripEmpty(buildUpdate(buildDraft(draft))))
    )
  }, [draft, localDraft])

  if (hasError) {
    return (
      <div className="py-20 text-center">
        <p className="text-destructive font-medium">
          {t(
            "pages.agent.tools.media.load_error",
            "Failed to load media and speech configuration",
          )}
        </p>
      </div>
    )
  }
  if (isLoading || !localDraft) {
    return (
      <div className="space-y-8">
        <Skeleton className="h-24 rounded-2xl" />
        <Skeleton className="h-64 rounded-2xl" />
      </div>
    )
  }

  const patchImageProvider = (
    id: string,
    updater: (current: ProviderDraft) => ProviderDraft,
  ) => {
    setLocalDraft((current) => {
      if (!current) return current
      return {
        ...current,
        generate_image: {
          ...current.generate_image,
          providers: {
            ...current.generate_image.providers,
            [id]: updater(current.generate_image.providers[id]),
          },
        },
      }
    })
  }

  const patchASRProvider = (
    id: string,
    updater: (current: ProviderDraft) => ProviderDraft,
  ) => {
    setLocalDraft((current) => {
      if (!current) return current
      return {
        ...current,
        transcribe_audio: {
          ...current.transcribe_audio,
          providers: {
            ...current.transcribe_audio.providers,
            [id]: updater(current.transcribe_audio.providers[id]),
          },
        },
      }
    })
  }

  return (
    <div className="animate-in fade-in slide-in-from-bottom-2 space-y-12 pt-2 duration-500">
      <div className="flex flex-col gap-6 sm:flex-row sm:items-start sm:justify-between">
        <div className="max-w-xl space-y-3">
          <h1 className="text-foreground/90 text-2xl font-semibold tracking-tight">
            {t("pages.agent.tools.media.title", "Media & Speech Configuration")}
          </h1>
          <p className="text-muted-foreground/80 text-[14px] leading-relaxed">
            {t(
              "pages.agent.tools.media.description",
              "Configure the image generation and speech recognition providers. Credentials are stored in .security.yml and never shown here.",
            )}
          </p>
        </div>
        <Button
          onClick={() => onSave(buildUpdate(localDraft))}
          disabled={!isDirty || isSaving}
          className="h-10 shrink-0 rounded-xl px-6 shadow-sm transition-all active:scale-95"
        >
          {t("pages.agent.tools.media.save", "Save Changes")}
        </Button>
      </div>

      {isDirty && (
        <ConfigChangeNotice
          kind="save"
          title={t("common.saveChangesTitle")}
          description={t(
            "pages.agent.tools.media.unsaved_prompt",
            "You have unsaved changes.",
          )}
        />
      )}

      <ProviderSection
        title={t("pages.agent.tools.media.image_section", "Image Generation")}
        providerId={localDraft.generate_image.active_provider}
        provider={
          localDraft.generate_image.providers[
            localDraft.generate_image.active_provider
          ]
        }
        kind="image"
        onPatch={(updater) =>
          patchImageProvider(localDraft.generate_image.active_provider, updater)
        }
      />

      <ProviderSection
        title={t("pages.agent.tools.media.asr_section", "Speech Recognition")}
        providerId={localDraft.transcribe_audio.active_provider}
        provider={
          localDraft.transcribe_audio.providers[
            localDraft.transcribe_audio.active_provider
          ]
        }
        kind="asr"
        autoTranscribe={localDraft.transcribe_audio.auto_transcribe_inbound}
        onAutoTranscribeChange={(checked) =>
          setLocalDraft((current) =>
            current
              ? {
                  ...current,
                  transcribe_audio: {
                    ...current.transcribe_audio,
                    auto_transcribe_inbound: checked,
                  },
                }
              : current,
          )
        }
        onPatch={(updater) =>
          patchASRProvider(localDraft.transcribe_audio.active_provider, updater)
        }
      />
    </div>
  )
}

// stripEmpty removes undefined values and empty-string secret inputs from a
// payload so dirtiness comparison ignores untouched fields.
function stripEmpty(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value.map(stripEmpty)
  }
  if (value && typeof value === "object") {
    const out: Record<string, unknown> = {}
    for (const [key, item] of Object.entries(
      value as Record<string, unknown>,
    )) {
      if (item === undefined) continue
      if (typeof item === "string" && item === "") continue
      out[key] = stripEmpty(item)
    }
    return out
  }
  return value
}

interface ProviderSectionProps {
  title: string
  providerId: string
  provider: ProviderDraft | undefined
  kind: "image" | "asr"
  autoTranscribe?: boolean
  onAutoTranscribeChange?: (checked: boolean) => void
  onPatch: (updater: (current: ProviderDraft) => ProviderDraft) => void
}

function ProviderSection({
  title,
  providerId,
  provider,
  kind,
  autoTranscribe,
  onAutoTranscribeChange,
  onPatch,
}: ProviderSectionProps) {
  const { t } = useTranslation()
  if (!provider) {
    return null
  }
  return (
    <div className="space-y-4">
      <h3 className="text-foreground/80 text-[13px] font-bold tracking-widest uppercase">
        {title}
      </h3>
      <div className="bg-card border-border/40 space-y-5 rounded-2xl border p-5 shadow-sm">
        <div className="grid gap-5 sm:grid-cols-2">
          <Field label={t("pages.agent.tools.media.provider", "Provider")}>
            <Input value={providerId} readOnly disabled />
          </Field>
          <Field label={t("pages.agent.tools.media.model", "Model")}>
            <Input
              value={provider.model}
              onChange={(e) =>
                onPatch((c) => ({ ...c, model: e.target.value }))
              }
            />
          </Field>
          <Field label={t("pages.agent.tools.media.base_url", "Base URL")}>
            <Input
              value={provider.base_url}
              onChange={(e) =>
                onPatch((c) => ({ ...c, base_url: e.target.value }))
              }
            />
          </Field>
          <Field label={t("pages.agent.tools.media.query_path", "Query path")}>
            <Input
              value={provider.query_path}
              onChange={(e) =>
                onPatch((c) => ({ ...c, query_path: e.target.value }))
              }
            />
          </Field>
          {kind === "image" ? (
            <>
              <Field
                label={t("pages.agent.tools.media.submit_path", "Submit path")}
              >
                <Input
                  value={provider.submit_path}
                  onChange={(e) =>
                    onPatch((c) => ({ ...c, submit_path: e.target.value }))
                  }
                />
              </Field>
              <Field
                label={t(
                  "pages.agent.tools.media.file_base_url",
                  "File base URL",
                )}
              >
                <Input
                  value={provider.file_base_url}
                  onChange={(e) =>
                    onPatch((c) => ({ ...c, file_base_url: e.target.value }))
                  }
                />
              </Field>
              <Field label={t("pages.agent.tools.media.task_id", "Task ID")}>
                <Input
                  type="number"
                  value={provider.task_id}
                  onChange={(e) =>
                    onPatch((c) => ({
                      ...c,
                      task_id: Number(e.target.value) || 0,
                    }))
                  }
                />
              </Field>
              <Field
                label={t(
                  "pages.agent.tools.media.download_timeout_seconds",
                  "Download timeout (seconds)",
                )}
              >
                <Input
                  type="number"
                  value={provider.download_timeout_seconds}
                  onChange={(e) =>
                    onPatch((c) => ({
                      ...c,
                      download_timeout_seconds: Number(e.target.value) || 0,
                    }))
                  }
                />
              </Field>
            </>
          ) : (
            <>
              <Field
                label={t("pages.agent.tools.media.file_path", "File path")}
              >
                <Input
                  value={provider.file_path}
                  onChange={(e) =>
                    onPatch((c) => ({ ...c, file_path: e.target.value }))
                  }
                />
              </Field>
              <Field
                label={t("pages.agent.tools.media.stream_path", "Stream path")}
              >
                <Input
                  value={provider.stream_path}
                  onChange={(e) =>
                    onPatch((c) => ({ ...c, stream_path: e.target.value }))
                  }
                />
              </Field>
              <Field
                label={t(
                  "pages.agent.tools.media.public_base_url",
                  "Public base URL",
                )}
                hint={t(
                  "pages.agent.tools.media.public_base_url_hint",
                  "Public gateway origin used to expose local audio via short-lived signed URLs. Leave empty to disable local-file transcription.",
                )}
              >
                <Input
                  value={provider.public_base_url}
                  placeholder="https://bot.example.com"
                  onChange={(e) =>
                    onPatch((c) => ({ ...c, public_base_url: e.target.value }))
                  }
                />
              </Field>
              <Field
                label={t("pages.agent.tools.media.device_uuid", "Device UUID")}
              >
                <Input
                  value={provider.device_uuid}
                  onChange={(e) =>
                    onPatch((c) => ({ ...c, device_uuid: e.target.value }))
                  }
                />
              </Field>
            </>
          )}
          <Field
            label={t(
              "pages.agent.tools.media.timeout_seconds",
              "Timeout (seconds)",
            )}
          >
            <Input
              type="number"
              value={provider.timeout_seconds}
              onChange={(e) =>
                onPatch((c) => ({
                  ...c,
                  timeout_seconds: Number(e.target.value) || 0,
                }))
              }
            />
          </Field>
          <Field
            label={t(
              "pages.agent.tools.media.poll_interval_seconds",
              "Poll interval (seconds)",
            )}
          >
            <Input
              type="number"
              value={provider.poll_interval_seconds}
              onChange={(e) =>
                onPatch((c) => ({
                  ...c,
                  poll_interval_seconds: Number(e.target.value) || 0,
                }))
              }
            />
          </Field>
          <Field label={t("pages.agent.tools.media.app_id", "App ID")}>
            <Input
              value={provider.app_id}
              placeholder={
                provider.app_id_set
                  ? t(
                      "pages.agent.tools.media.app_id_configured",
                      "Configured; leave blank to keep",
                    )
                  : ""
              }
              onChange={(e) =>
                onPatch((c) => ({ ...c, app_id: e.target.value }))
              }
            />
          </Field>
          <Field label={t("pages.agent.tools.media.api_key", "API Key")}>
            <Input
              type="password"
              value={provider.api_key}
              placeholder={
                provider.api_key_set
                  ? t(
                      "pages.agent.tools.media.api_key_configured",
                      "Configured; leave blank to keep",
                    )
                  : ""
              }
              onChange={(e) =>
                onPatch((c) => ({ ...c, api_key: e.target.value }))
              }
            />
          </Field>
        </div>

        {kind === "asr" && (
          <div className="flex items-center justify-between gap-4 border-t pt-4">
            <div className="max-w-lg space-y-1">
              <div className="text-sm font-medium">
                {t(
                  "pages.agent.tools.media.auto_transcribe_inbound",
                  "Auto-transcribe inbound voice",
                )}
              </div>
              <p className="text-muted-foreground text-xs">
                {t(
                  "pages.agent.tools.media.auto_transcribe_inbound_hint",
                  "Automatically transcribe inbound audio messages when the tool's chat scope allows it.",
                )}
              </p>
            </div>
            <Switch
              checked={Boolean(autoTranscribe)}
              onCheckedChange={(checked) => onAutoTranscribeChange?.(checked)}
            />
          </div>
        )}

        <div className="flex flex-wrap gap-3 border-t pt-4">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() =>
              onPatch((c) => ({
                ...c,
                api_key: "",
                api_key_set: false,
                clear_api_key: true,
              }))
            }
          >
            {t("pages.agent.tools.media.clear_key", "Clear stored API key")}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() =>
              onPatch((c) => ({
                ...c,
                app_id: "",
                app_id_set: false,
                clear_app_id: true,
              }))
            }
          >
            {t("pages.agent.tools.media.clear_app_id", "Clear stored App ID")}
          </Button>
        </div>
      </div>
    </div>
  )
}

function Field({
  label,
  hint,
  children,
}: {
  label: string
  hint?: string
  children: React.ReactNode
}) {
  return (
    <label className="flex flex-col gap-1.5">
      <span className="text-foreground/80 text-[13px] font-medium">
        {label}
      </span>
      {children}
      {hint ? (
        <span className="text-muted-foreground text-xs leading-relaxed">
          {hint}
        </span>
      ) : null}
    </label>
  )
}
