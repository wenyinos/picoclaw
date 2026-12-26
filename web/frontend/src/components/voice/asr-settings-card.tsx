import { IconDeviceFloppy } from "@tabler/icons-react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import {
  type MediaConfigResponse,
  type MediaConfigUpdate,
  type MediaProviderConfig,
  getMediaConfig,
  updateMediaConfig,
} from "@/api/tools"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { showSaveSuccessOrRestartToast } from "@/lib/restart-required"
import { refreshGatewayState } from "@/store/gateway"

interface ASRProviderDraft {
  base_url: string
  short_path: string
  model: string
  language: string
  timeout_seconds: number
  device_uuid: string
  api_key: string
  app_id: string
  api_key_set: boolean
  app_id_set: boolean
  clear_api_key: boolean
  clear_app_id: boolean
}

interface ASRDraft {
  auto_transcribe_inbound: boolean
  active_provider: string
  providers: Record<string, ASRProviderDraft>
}

function toASRProviderDraft(profile: MediaProviderConfig): ASRProviderDraft {
  return {
    base_url: profile.base_url ?? "",
    short_path: profile.short_path ?? "",
    model: profile.model ?? "",
    language: profile.language ?? "auto",
    timeout_seconds: profile.timeout_seconds ?? 600,
    device_uuid: profile.device_uuid ?? "",
    api_key: "",
    app_id: "",
    api_key_set: profile.api_key_set,
    app_id_set: profile.app_id_set,
    clear_api_key: false,
    clear_app_id: false,
  }
}

function buildDraft(data: MediaConfigResponse): ASRDraft {
  const providers: Record<string, ASRProviderDraft> = {}
  for (const [id, profile] of Object.entries(data.transcribe_audio.providers)) {
    providers[id] = toASRProviderDraft(profile)
  }
  return {
    auto_transcribe_inbound: data.transcribe_audio.auto_transcribe_inbound,
    active_provider: data.transcribe_audio.active_provider,
    providers,
  }
}

function buildUpdate(draft: ASRDraft): MediaConfigUpdate {
  const providers: Record<string, Record<string, unknown>> = {}
  for (const [id, provider] of Object.entries(draft.providers)) {
    providers[id] = {
      base_url: provider.base_url.trim(),
      short_path: provider.short_path.trim(),
      model: provider.model.trim(),
      language: provider.language.trim(),
      timeout_seconds: provider.timeout_seconds,
      device_uuid: provider.device_uuid.trim(),
      ...(provider.api_key.trim() ? { api_key: provider.api_key.trim() } : {}),
      ...(provider.app_id.trim() ? { app_id: provider.app_id.trim() } : {}),
      ...(provider.clear_api_key ? { clear_api_key: true } : {}),
      ...(provider.clear_app_id ? { clear_app_id: true } : {}),
    }
  }
  return {
    transcribe_audio: {
      auto_transcribe_inbound: draft.auto_transcribe_inbound,
      active_provider: draft.active_provider,
      providers: providers as never,
    },
  }
}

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

export function ASRSettingsCard() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: ["tools", "media-config"],
    queryFn: getMediaConfig,
  })
  const [localDraft, setLocalDraft] = useState<ASRDraft | null>(null)

  useEffect(() => {
    if (query.data) {
      setLocalDraft(buildDraft(query.data))
    }
  }, [query.data])

  const isDirty = useMemo(() => {
    if (!query.data || !localDraft) {
      return false
    }
    return (
      JSON.stringify(buildUpdate(localDraft)) !==
      JSON.stringify(stripEmpty(buildUpdate(buildDraft(query.data))))
    )
  }, [query.data, localDraft])

  const saveMutation = useMutation({
    mutationFn: updateMediaConfig,
    onSuccess: async (updated) => {
      queryClient.setQueryData(["tools", "media-config"], updated)
      const gateway = await refreshGatewayState({ force: true })
      showSaveSuccessOrRestartToast(
        t,
        t("voice.asr.save_success", "Speech settings saved successfully"),
        t("voice.asr.title", "Speech recognition"),
        gateway?.restartRequired === true,
      )
      void queryClient.invalidateQueries({
        queryKey: ["tools", "media-config"],
      })
      void queryClient.invalidateQueries({ queryKey: ["tools"] })
    },
    onError: (error) => {
      toast.error(
        error instanceof Error
          ? error.message
          : t("voice.asr.save_error", "Failed to save speech settings"),
      )
    },
  })

  if (query.isLoading) {
    return (
      <Card>
        <CardContent className="py-6">
          <Skeleton className="h-40 rounded-xl" />
        </CardContent>
      </Card>
    )
  }
  if (query.error || !localDraft) {
    return (
      <Card>
        <CardContent className="text-destructive py-6 text-sm">
          {t("voice.asr.load_error", "Failed to load speech settings")}
        </CardContent>
      </Card>
    )
  }

  const providerId = localDraft.active_provider
  const provider = localDraft.providers[providerId]
  if (!provider) {
    return null
  }

  const patchProvider = (
    updater: (current: ASRProviderDraft) => ASRProviderDraft,
  ) => {
    setLocalDraft((current) => {
      if (!current) return current
      return {
        ...current,
        providers: {
          ...current.providers,
          [providerId]: updater(current.providers[providerId]),
        },
      }
    })
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <CardTitle>{t("voice.asr.title", "Speech recognition")}</CardTitle>
            <CardDescription>
              {t(
                "voice.asr.description",
                "Configure speech recognition (TeleAI short ASR or MiMo ASR) for inbound voice messages and the transcribe_audio tool.",
              )}
            </CardDescription>
          </div>
          <Button
            onClick={() => saveMutation.mutate(buildUpdate(localDraft))}
            disabled={!isDirty || saveMutation.isPending}
          >
            <IconDeviceFloppy className="size-4" />
            {saveMutation.isPending
              ? t("common.saving", "Saving")
              : t("voice.asr.save", "Save speech settings")}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="grid gap-4 md:grid-cols-2">
          <div className="grid gap-2">
            <Label>{t("voice.asr.provider", "Provider")}</Label>
            <Select
              value={providerId}
              onValueChange={(value) =>
                setLocalDraft((current) =>
                  current ? { ...current, active_provider: value } : current,
                )
              }
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {Object.keys(localDraft.providers).map((id) => (
                  <SelectItem key={id} value={id}>
                    {id === "teleai"
                      ? t("voice.asr.provider_teleai", "TeleAI (short ASR)")
                      : id === "mimo"
                        ? t("voice.asr.provider_mimo", "MiMo ASR")
                        : id === "whisper"
                          ? t(
                              "voice.asr.provider_whisper",
                              "OpenAI Whisper (compatible)",
                            )
                          : id}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-2">
            <Label>{t("voice.asr.base_url", "Base URL")}</Label>
            <Input
              value={provider.base_url}
              onChange={(event) =>
                patchProvider((current) => ({
                  ...current,
                  base_url: event.target.value,
                }))
              }
            />
          </div>
          <div className="grid gap-2">
            <Label>{t("voice.asr.short_path", "Short ASR path")}</Label>
            <Input
              value={provider.short_path}
              onChange={(event) =>
                patchProvider((current) => ({
                  ...current,
                  short_path: event.target.value,
                }))
              }
            />
          </div>
          <div className="grid gap-2">
            <Label>{t("voice.asr.model", "Model")}</Label>
            <Input
              value={provider.model}
              onChange={(event) =>
                patchProvider((current) => ({
                  ...current,
                  model: event.target.value,
                }))
              }
            />
          </div>
          <div className="grid gap-2">
            <Label>{t("voice.asr.language", "Language")}</Label>
            <Select
              value={provider.language || "auto"}
              onValueChange={(value) =>
                patchProvider((current) => ({ ...current, language: value }))
              }
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">
                  {t("voice.asr.language_auto", "Auto detect")}
                </SelectItem>
                <SelectItem value="zh">
                  {t("voice.asr.language_zh", "Chinese")}
                </SelectItem>
                <SelectItem value="en">
                  {t("voice.asr.language_en", "English")}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-2">
            <Label>{t("voice.asr.timeout", "Timeout (seconds)")}</Label>
            <Input
              type="number"
              value={provider.timeout_seconds}
              onChange={(event) =>
                patchProvider((current) => ({
                  ...current,
                  timeout_seconds: Number(event.target.value) || 0,
                }))
              }
            />
          </div>
          <div className="grid gap-2">
            <Label>{t("voice.asr.device_uuid", "Device UUID")}</Label>
            <Input
              value={provider.device_uuid}
              onChange={(event) =>
                patchProvider((current) => ({
                  ...current,
                  device_uuid: event.target.value,
                }))
              }
            />
          </div>
          <div className="grid gap-2">
            <Label>{t("voice.asr.app_id", "App ID")}</Label>
            <Input
              value={provider.app_id}
              placeholder={
                provider.app_id_set
                  ? t(
                      "voice.asr.app_id_configured",
                      "Configured; leave blank to keep",
                    )
                  : ""
              }
              onChange={(event) =>
                patchProvider((current) => ({
                  ...current,
                  app_id: event.target.value,
                }))
              }
            />
          </div>
          <div className="grid gap-2">
            <Label>{t("voice.asr.api_key", "API Key")}</Label>
            <Input
              type="password"
              value={provider.api_key}
              placeholder={
                provider.api_key_set
                  ? t(
                      "voice.asr.api_key_configured",
                      "Configured; leave blank to keep",
                    )
                  : ""
              }
              onChange={(event) =>
                patchProvider((current) => ({
                  ...current,
                  api_key: event.target.value,
                }))
              }
            />
          </div>
        </div>

        <div className="flex items-center justify-between gap-4 border-t pt-4">
          <div className="max-w-lg space-y-1">
            <div className="text-sm font-medium">
              {t("voice.asr.auto_inbound", "Auto-transcribe inbound voice")}
            </div>
            <p className="text-muted-foreground text-xs">
              {t(
                "voice.asr.auto_inbound_hint",
                "Transcribe inbound audio messages when the transcribe_audio tool's chat scope allows the conversation.",
              )}
            </p>
          </div>
          <Switch
            checked={localDraft.auto_transcribe_inbound}
            onCheckedChange={(checked) =>
              setLocalDraft((current) =>
                current
                  ? { ...current, auto_transcribe_inbound: checked }
                  : current,
              )
            }
          />
        </div>

        <div className="flex flex-wrap gap-2 border-t pt-4">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() =>
              patchProvider((current) => ({
                ...current,
                api_key: "",
                api_key_set: false,
                clear_api_key: true,
              }))
            }
          >
            {t("voice.asr.clear_key", "Clear stored API key")}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() =>
              patchProvider((current) => ({
                ...current,
                app_id: "",
                app_id_set: false,
                clear_app_id: true,
              }))
            }
          >
            {t("voice.asr.clear_app_id", "Clear stored App ID")}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}
