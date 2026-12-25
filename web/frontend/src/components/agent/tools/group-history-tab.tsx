import { type ReactNode, useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"

import {
  type GroupHistorySettings,
  getGroupHistorySettings,
  saveGroupHistorySettings,
} from "@/api/group-history"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"

const defaults: GroupHistorySettings = {
  enabled: false,
  group_file_enabled: false,
  retention_days: 14,
  max_file_bytes: 104857600,
  inject_into_context: false,
  inject_recent_messages: 20,
  inject_max_chars: 4000,
  image_input: {
    enabled: true,
    max_source_bytes: 31457280,
    max_images_per_message: 20,
    max_model_image_bytes: 5242880,
    max_total_model_bytes: 20971520,
  },
}

export function GroupHistoryTab() {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<GroupHistorySettings>(defaults)
  const [initial, setInitial] = useState<GroupHistorySettings>(defaults)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState("")
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    let cancelled = false
    void getGroupHistorySettings()
      .then((value) => {
        if (!cancelled) {
          setDraft(value)
          setInitial(value)
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : String(err))
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [])

  const mb = (bytes: number) => Math.round((bytes / (1024 * 1024)) * 10) / 10
  const toBytes = (value: string) =>
    Math.round(Number(value || 0) * 1024 * 1024)

  const update = <K extends keyof GroupHistorySettings>(
    key: K,
    value: GroupHistorySettings[K],
  ) => {
    setSaved(false)
    setDraft((current) => ({ ...current, [key]: value }))
  }

  const updateImage = <K extends keyof GroupHistorySettings["image_input"]>(
    key: K,
    value: GroupHistorySettings["image_input"][K],
  ) => {
    setSaved(false)
    setDraft((current) => ({
      ...current,
      image_input: { ...current.image_input, [key]: value },
    }))
  }

  const dirty = useMemo(
    () => JSON.stringify(draft) !== JSON.stringify(initial),
    [draft, initial],
  )

  const handleSave = async () => {
    setSaving(true)
    setError("")
    try {
      const payload: GroupHistorySettings = {
        ...draft,
        retention_days: Math.max(1, Math.min(365, draft.retention_days)),
        inject_recent_messages: Math.max(
          1,
          Math.min(100, draft.inject_recent_messages),
        ),
        inject_max_chars: Math.max(1, Math.min(20000, draft.inject_max_chars)),
      }
      await saveGroupHistorySettings(payload)
      setDraft(payload)
      setInitial(payload)
      setSaved(true)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-28 w-full rounded-2xl" />
        <Skeleton className="h-56 w-full rounded-2xl" />
      </div>
    )
  }

  return (
    <div className="animate-in fade-in slide-in-from-bottom-2 space-y-6 duration-500">
      <Card className="border-border/50 bg-card/70 rounded-2xl border shadow-sm">
        <CardContent className="space-y-5 p-6">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">
              {t("pages.agent.tools.group_history.title", "Group history")}
            </h2>
            <p className="text-muted-foreground text-sm">
              {t(
                "pages.agent.tools.group_history.description",
                "Optionally archive group messages and files locally. Both the archive and prompt injection are off by default.",
              )}
            </p>
          </div>

          <SettingRow
            label={t(
              "pages.agent.tools.group_history.enabled",
              "Enable archive",
            )}
            hint={t(
              "pages.agent.tools.group_history.enabled_hint",
              "Captures Telegram, Discord, Slack, Feishu, QQ, DingTalk and WhatsApp native groups (including multi-bot instances).",
            )}
          >
            <Switch
              checked={draft.enabled}
              onCheckedChange={(value) => update("enabled", value)}
            />
          </SettingRow>

          <SettingRow
            label={t(
              "pages.agent.tools.group_history.file_tool",
              "Enable group_file",
            )}
            hint={t(
              "pages.agent.tools.group_history.file_tool_hint",
              "Allow the agent to copy one archived file into the workspace for reading.",
            )}
          >
            <Switch
              checked={draft.group_file_enabled}
              onCheckedChange={(value) => update("group_file_enabled", value)}
            />
          </SettingRow>

          <SettingRow
            label={t(
              "pages.agent.tools.group_history.retention",
              "Retention days",
            )}
            hint={t(
              "pages.agent.tools.group_history.retention_hint",
              "Rolling window for messages and files. 1-365 days.",
            )}
          >
            <Input
              className="w-28"
              type="number"
              min={1}
              max={365}
              value={draft.retention_days}
              onChange={(e) => update("retention_days", Number(e.target.value))}
            />
          </SettingRow>

          <SettingRow
            label={t(
              "pages.agent.tools.group_history.max_file",
              "Max file size (MB)",
            )}
            hint={t(
              "pages.agent.tools.group_history.max_file_hint",
              "Per-file archive limit; larger attachments keep metadata only.",
            )}
          >
            <Input
              className="w-28"
              type="number"
              min={0}
              value={mb(draft.max_file_bytes)}
              onChange={(e) =>
                update("max_file_bytes", toBytes(e.target.value))
              }
            />
          </SettingRow>
        </CardContent>
      </Card>

      <Card className="border-border/50 bg-card/70 rounded-2xl border shadow-sm">
        <CardContent className="space-y-5 p-6">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">
              {t(
                "pages.agent.tools.group_history.injection",
                "Optional context injection",
              )}
            </h2>
            <p className="text-muted-foreground text-sm">
              {t(
                "pages.agent.tools.group_history.injection_hint",
                "When enabled, recent group messages are prepended to prompts as quoted reference data. Off means the model can only query the archive through tools.",
              )}
            </p>
          </div>

          <SettingRow
            label={t(
              "pages.agent.tools.group_history.inject_enabled",
              "Inject recent messages",
            )}
            hint={t(
              "pages.agent.tools.group_history.inject_enabled_hint",
              "Group chats only. Applies to the next received message.",
            )}
          >
            <Switch
              checked={draft.inject_into_context}
              onCheckedChange={(value) => update("inject_into_context", value)}
            />
          </SettingRow>

          <div className="grid gap-4 sm:grid-cols-2">
            <label className="space-y-2 text-sm">
              <span className="font-medium">
                {t(
                  "pages.agent.tools.group_history.inject_count",
                  "Recent messages",
                )}
              </span>
              <Input
                type="number"
                min={1}
                max={100}
                value={draft.inject_recent_messages}
                onChange={(e) =>
                  update("inject_recent_messages", Number(e.target.value))
                }
              />
            </label>
            <label className="space-y-2 text-sm">
              <span className="font-medium">
                {t(
                  "pages.agent.tools.group_history.inject_chars",
                  "Character budget",
                )}
              </span>
              <Input
                type="number"
                min={1}
                max={20000}
                value={draft.inject_max_chars}
                onChange={(e) =>
                  update("inject_max_chars", Number(e.target.value))
                }
              />
            </label>
          </div>
        </CardContent>
      </Card>

      <Card className="border-border/50 bg-card/70 rounded-2xl border shadow-sm">
        <CardContent className="space-y-5 p-6">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">
              {t(
                "pages.agent.tools.group_history.image_input",
                "Inbound images",
              )}
            </h2>
            <p className="text-muted-foreground text-sm">
              {t(
                "pages.agent.tools.group_history.image_input_hint",
                "Limits and model-copy compression for images received from chats.",
              )}
            </p>
          </div>

          <SettingRow
            label={t(
              "pages.agent.tools.group_history.image_enabled",
              "Enable image policy",
            )}
            hint={t(
              "pages.agent.tools.group_history.image_enabled_hint",
              "Originals stay unchanged; only the model copy is resized.",
            )}
          >
            <Switch
              checked={draft.image_input.enabled}
              onCheckedChange={(value) => updateImage("enabled", value)}
            />
          </SettingRow>

          <div className="grid gap-4 sm:grid-cols-2">
            <NumberField
              label={t(
                "pages.agent.tools.group_history.image_source_mb",
                "Max source image (MB)",
              )}
              value={mb(draft.image_input.max_source_bytes)}
              onChange={(value) =>
                updateImage("max_source_bytes", toBytes(String(value)))
              }
            />
            <NumberField
              label={t(
                "pages.agent.tools.group_history.image_count",
                "Max images per message",
              )}
              value={draft.image_input.max_images_per_message}
              onChange={(value) => updateImage("max_images_per_message", value)}
            />
            <NumberField
              label={t(
                "pages.agent.tools.group_history.image_model_mb",
                "Max model copy (MB)",
              )}
              value={mb(draft.image_input.max_model_image_bytes)}
              onChange={(value) =>
                updateImage("max_model_image_bytes", toBytes(String(value)))
              }
            />
            <NumberField
              label={t(
                "pages.agent.tools.group_history.image_total_mb",
                "Max total model copies (MB)",
              )}
              value={mb(draft.image_input.max_total_model_bytes)}
              onChange={(value) =>
                updateImage("max_total_model_bytes", toBytes(String(value)))
              }
            />
          </div>
        </CardContent>
      </Card>

      {error ? <p className="text-destructive text-sm">{error}</p> : null}
      {saved ? (
        <p className="text-sm text-emerald-600 dark:text-emerald-400">
          {t("pages.agent.tools.group_history.saved", "Saved.")}
        </p>
      ) : null}

      <div className="flex justify-end">
        <Button
          onClick={() => void handleSave()}
          disabled={saving || !dirty}
          className="rounded-xl"
        >
          {saving
            ? t("pages.agent.tools.group_history.saving", "Saving...")
            : t("pages.agent.tools.group_history.save", "Save settings")}
        </Button>
      </div>
    </div>
  )
}

function SettingRow({
  label,
  hint,
  children,
}: {
  label: string
  hint?: string
  children: ReactNode
}) {
  return (
    <div className="flex items-start justify-between gap-6">
      <div className="space-y-1">
        <p className="text-sm font-medium">{label}</p>
        {hint ? <p className="text-muted-foreground text-xs">{hint}</p> : null}
      </div>
      {children}
    </div>
  )
}

function NumberField({
  label,
  value,
  onChange,
}: {
  label: string
  value: number
  onChange: (value: number) => void
}) {
  return (
    <label className="space-y-2 text-sm">
      <span className="font-medium">{label}</span>
      <Input
        type="number"
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
      />
    </label>
  )
}
