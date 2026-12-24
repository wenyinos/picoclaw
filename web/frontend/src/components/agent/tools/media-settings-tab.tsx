import { IconTrash } from "@tabler/icons-react"
import { useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import {
  type MediaConfigResponse,
  type MediaConfigUpdate,
  type MediaProviderConfig,
  type MediaProviderUpdate,
  cleanImageCache,
} from "@/api/tools"
import { ConfigChangeNotice } from "@/components/config-change-notice"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"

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
  file_base_url: string
  model: string
  task_id: number
  size: string
  timeout_seconds: number
  poll_interval_seconds: number
  download_timeout_seconds: number
  api_key: string
  app_id: string
  api_key_set: boolean
  app_id_set: boolean
  clear_api_key: boolean
  clear_app_id: boolean
}

interface ImageDraft {
  active_provider: string
  providers: Record<string, ProviderDraft>
}

function toProviderDraft(profile: MediaProviderConfig): ProviderDraft {
  return {
    base_url: profile.base_url ?? "",
    submit_path: profile.submit_path ?? "",
    query_path: profile.query_path ?? "",
    file_base_url: profile.file_base_url ?? "",
    model: profile.model ?? "",
    task_id: profile.task_id ?? 10001,
    size: profile.size ?? "",
    timeout_seconds: profile.timeout_seconds ?? 600,
    poll_interval_seconds: profile.poll_interval_seconds ?? 3,
    download_timeout_seconds: profile.download_timeout_seconds ?? 120,
    api_key: "",
    app_id: "",
    api_key_set: profile.api_key_set,
    app_id_set: profile.app_id_set,
    clear_api_key: false,
    clear_app_id: false,
  }
}

function buildDraft(data: MediaConfigResponse): ImageDraft {
  const providers: Record<string, ProviderDraft> = {}
  for (const [id, profile] of Object.entries(data.generate_image.providers)) {
    providers[id] = toProviderDraft(profile)
  }
  return {
    active_provider: data.generate_image.active_provider,
    providers,
  }
}

function providerUpdate(provider: ProviderDraft): MediaProviderUpdate {
  return {
    base_url: provider.base_url.trim(),
    submit_path: provider.submit_path.trim(),
    query_path: provider.query_path.trim(),
    file_base_url: provider.file_base_url.trim(),
    model: provider.model.trim(),
    task_id: provider.task_id,
    ...(provider.size.trim() ? { size: provider.size.trim() } : {}),
    timeout_seconds: provider.timeout_seconds,
    poll_interval_seconds: provider.poll_interval_seconds,
    download_timeout_seconds: provider.download_timeout_seconds,
    ...(provider.api_key.trim() ? { api_key: provider.api_key.trim() } : {}),
    ...(provider.app_id.trim() ? { app_id: provider.app_id.trim() } : {}),
    ...(provider.clear_api_key ? { clear_api_key: true } : {}),
    ...(provider.clear_app_id ? { clear_app_id: true } : {}),
  }
}

function buildUpdate(draft: ImageDraft): MediaConfigUpdate {
  const providers: Record<string, MediaProviderUpdate> = {}
  for (const [id, provider] of Object.entries(draft.providers)) {
    providers[id] = providerUpdate(provider)
  }
  return {
    generate_image: {
      active_provider: draft.active_provider,
      providers,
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

export function MediaSettingsTab({
  draft,
  isLoading,
  hasError,
  isSaving,
  onSave,
}: MediaSettingsTabProps) {
  const { t } = useTranslation()
  const [localDraft, setLocalDraft] = useState<ImageDraft | null>(null)
  const [cleaningCache, setCleaningCache] = useState(false)

  useEffect(() => {
    if (draft) {
      setLocalDraft(buildDraft(draft))
    }
  }, [draft])

  const handleCleanImageCache = async () => {
    setCleaningCache(true)
    try {
      const result = await cleanImageCache()
      toast.success(
        t("pages.agent.tools.media.cache_clean_success", {
          defaultValue: "Cleaned {{count}} cached images.",
          count: result.removed_files,
        }),
      )
    } catch (err) {
      toast.error(
        err instanceof Error
          ? err.message
          : t(
              "pages.agent.tools.media.cache_clean_error",
              "Failed to clean image cache",
            ),
      )
    } finally {
      setCleaningCache(false)
    }
  }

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
            "Failed to load image generation configuration",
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

  const providerId = localDraft.active_provider
  const provider = localDraft.providers[providerId]
  if (!provider) {
    return null
  }

  const patchProvider = (
    updater: (current: ProviderDraft) => ProviderDraft,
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
    <div className="animate-in fade-in slide-in-from-bottom-2 space-y-12 pt-2 duration-500">
      <div className="flex flex-col gap-6 sm:flex-row sm:items-start sm:justify-between">
        <div className="max-w-xl space-y-3">
          <h1 className="text-foreground/90 text-2xl font-semibold tracking-tight">
            {t(
              "pages.agent.tools.media.title",
              "Image Generation Configuration",
            )}
          </h1>
          <p className="text-muted-foreground/80 text-[14px] leading-relaxed">
            {t(
              "pages.agent.tools.media.description",
              "Configure the image generation provider. Credentials are stored in .security.yml and never shown here. Speech recognition is configured on the Voice page.",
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

      <div className="space-y-4">
        <h3 className="text-foreground/80 text-[13px] font-bold tracking-widest uppercase">
          {t("pages.agent.tools.media.image_section", "Image Generation")}
        </h3>
        <div className="bg-card border-border/40 space-y-5 rounded-2xl border p-5 shadow-sm">
          <div className="grid gap-5 sm:grid-cols-2">
            <Field label={t("pages.agent.tools.media.provider", "Provider")}>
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
                        ? t(
                            "pages.agent.tools.media.provider_teleai",
                            "TeleAI (Xing-Image2.0)",
                          )
                        : id === "agnes"
                          ? t(
                              "pages.agent.tools.media.provider_agnes",
                              "Agnes (Image 2.5 Flash)",
                            )
                          : id}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field label={t("pages.agent.tools.media.model", "Model")}>
              <Input
                value={provider.model}
                onChange={(e) =>
                  patchProvider((c) => ({ ...c, model: e.target.value }))
                }
              />
            </Field>
            <Field label={t("pages.agent.tools.media.base_url", "Base URL")}>
              <Input
                value={provider.base_url}
                onChange={(e) =>
                  patchProvider((c) => ({ ...c, base_url: e.target.value }))
                }
              />
            </Field>
            <Field
              label={t("pages.agent.tools.media.submit_path", "Submit path")}
            >
              <Input
                value={provider.submit_path}
                onChange={(e) =>
                  patchProvider((c) => ({ ...c, submit_path: e.target.value }))
                }
              />
            </Field>
            <Field
              label={t("pages.agent.tools.media.query_path", "Query path")}
            >
              <Input
                value={provider.query_path}
                onChange={(e) =>
                  patchProvider((c) => ({ ...c, query_path: e.target.value }))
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
                  patchProvider((c) => ({
                    ...c,
                    file_base_url: e.target.value,
                  }))
                }
              />
            </Field>
            <Field label={t("pages.agent.tools.media.task_id", "Task ID")}>
              <Input
                type="number"
                value={provider.task_id}
                onChange={(e) =>
                  patchProvider((c) => ({
                    ...c,
                    task_id: Number(e.target.value) || 0,
                  }))
                }
              />
            </Field>
            {providerId === "agnes" ? (
              <Field label={t("pages.agent.tools.media.size", "Image size")}>
                <Select
                  value={provider.size || "2K"}
                  onValueChange={(value) =>
                    patchProvider((c) => ({ ...c, size: value }))
                  }
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {["1K", "2K", "3K", "4K"].map((value) => (
                      <SelectItem key={value} value={value}>
                        {value}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            ) : null}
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
                  patchProvider((c) => ({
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
                  patchProvider((c) => ({
                    ...c,
                    poll_interval_seconds: Number(e.target.value) || 0,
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
                  patchProvider((c) => ({
                    ...c,
                    download_timeout_seconds: Number(e.target.value) || 0,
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
                  patchProvider((c) => ({ ...c, app_id: e.target.value }))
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
                  patchProvider((c) => ({ ...c, api_key: e.target.value }))
                }
              />
            </Field>
          </div>

          <div className="flex flex-wrap gap-3 border-t pt-4">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() =>
                patchProvider((c) => ({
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
                patchProvider((c) => ({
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

      <div className="space-y-4">
        <h3 className="text-foreground/80 text-[13px] font-bold tracking-widest uppercase">
          {t("pages.agent.tools.media.cache_section", "Image cache")}
        </h3>
        <div className="bg-card border-border/40 space-y-4 rounded-2xl border p-5 shadow-sm">
          <p className="text-muted-foreground text-sm leading-relaxed">
            {t(
              "pages.agent.tools.media.cache_description",
              "Removes generated image cache files older than one minute from the workspace media directory.",
            )}
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => void handleCleanImageCache()}
              disabled={cleaningCache}
            >
              <IconTrash className="size-4" />
              {cleaningCache
                ? t("pages.agent.tools.media.cleaning_cache", "Cleaning...")
                : t("pages.agent.tools.media.clean_cache", "Clean image cache")}
            </Button>
            <p className="text-muted-foreground text-xs">
              {t(
                "pages.agent.tools.media.clean_cache_hint",
                "Only generate-image-* image files older than one minute are removed.",
              )}
            </p>
          </div>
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
