import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"

import {
  type ProactiveSettings,
  type ProactiveTarget,
  createProactiveTarget,
  deleteProactiveTarget,
  getProactiveSettings,
  listProactiveTargets,
  saveProactiveSettings,
  sendProactiveMessage,
} from "@/api/proactive"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"

const emptyDraft: ProactiveTarget = {
  bot_id: "",
  target_id: "",
  channel: "",
  chat_id: "",
  chat_type: "direct",
  label: "",
  sync_session: false,
}

export function ProactiveTab() {
  const { t } = useTranslation()
  const [targets, setTargets] = useState<ProactiveTarget[]>([])
  const [enabled, setEnabled] = useState(false)
  const [settings, setSettings] = useState<ProactiveSettings>({
    enabled: false,
    allow_http: false,
    mirror_user_input: false,
    deliver_model_answers: false,
  })
  const [settingsSaved, setSettingsSaved] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [draft, setDraft] = useState<ProactiveTarget>(emptyDraft)
  const [testText, setTestText] = useState("")
  const [testResult, setTestResult] = useState("")
  const [busy, setBusy] = useState(false)

  const load = async () => {
    setLoading(true)
    setError("")
    try {
      const [value, settingsValue] = await Promise.all([
        listProactiveTargets(),
        getProactiveSettings(),
      ])
      setTargets(value.targets ?? [])
      setEnabled(value.enabled)
      setSettings(settingsValue)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
  }, [])

  const update = (key: keyof ProactiveTarget, value: unknown) => {
    setDraft((current) => ({ ...current, [key]: value }))
  }

  const handleCreate = async () => {
    setBusy(true)
    setError("")
    try {
      const payload: ProactiveTarget = {
        ...draft,
        channel: draft.channel.trim() || draft.bot_id.trim(),
        bot_id: draft.bot_id.trim(),
        chat_id: draft.chat_id.trim(),
      }
      await createProactiveTarget(payload)
      setDraft(emptyDraft)
      await load()
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const handleDelete = async (target: ProactiveTarget) => {
    setBusy(true)
    try {
      await deleteProactiveTarget(target.bot_id, target.target_id)
      await load()
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const handleSend = async () => {
    if (!draft.bot_id || !draft.target_id || !testText.trim()) {
      setTestResult(
        t(
          "pages.agent.tools.proactive.need_fields",
          "Bot, target and text are required.",
        ),
      )
      return
    }
    setBusy(true)
    setTestResult("")
    try {
      const receipt = await sendProactiveMessage(
        draft.bot_id,
        draft.target_id,
        testText,
        "plain",
      )
      setTestResult(
        `${t("pages.agent.tools.proactive.sent", "Sent")}: ${receipt.outcome}`,
      )
    } catch (err: unknown) {
      setTestResult(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const handleSaveSettings = async () => {
    setBusy(true)
    setError("")
    setSettingsSaved(false)
    try {
      await saveProactiveSettings(settings)
      setEnabled(settings.enabled)
      setSettingsSaved(true)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  if (loading) {
    return <Skeleton className="h-64 w-full rounded-2xl" />
  }

  return (
    <div className="animate-in fade-in slide-in-from-bottom-2 space-y-6 duration-500">
      <Card className="border-border/50 bg-card/70 rounded-2xl border shadow-sm">
        <CardContent className="space-y-4 p-6">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">
              {t("pages.agent.tools.proactive.settings", "Delivery settings")}
            </h2>
            <p className="text-muted-foreground text-sm">
              {t(
                "pages.agent.tools.proactive.settings_hint",
                "Enable the send API and optional session mirroring. Changes apply after the gateway reloads or restarts.",
              )}
            </p>
          </div>
          {[
            {
              key: "enabled" as const,
              label: t(
                "pages.agent.tools.proactive.enable",
                "Enable proactive delivery",
              ),
            },
            {
              key: "allow_http" as const,
              label: t(
                "pages.agent.tools.proactive.allow_http",
                "Allow HTTP send API",
              ),
            },
            {
              key: "mirror_user_input" as const,
              label: t(
                "pages.agent.tools.proactive.mirror_input",
                "Mirror user input",
              ),
            },
            {
              key: "deliver_model_answers" as const,
              label: t(
                "pages.agent.tools.proactive.mirror_answers",
                "Mirror final answers",
              ),
            },
          ].map((item) => (
            <div
              key={item.key}
              className="flex items-center justify-between gap-4"
            >
              <p className="text-sm">{item.label}</p>
              <Switch
                checked={settings[item.key]}
                onCheckedChange={(value) => {
                  setSettingsSaved(false)
                  setSettings((current) => ({ ...current, [item.key]: value }))
                }}
              />
            </div>
          ))}
          <div className="flex items-center justify-between gap-4">
            <p className="text-muted-foreground text-xs">
              {settingsSaved
                ? t("pages.agent.tools.proactive.settings_saved", "Saved.")
                : ""}
            </p>
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => void handleSaveSettings()}
            >
              {t("pages.agent.tools.proactive.save_settings", "Save settings")}
            </Button>
          </div>
        </CardContent>
      </Card>

      {!enabled ? (
        <Card className="rounded-2xl border border-amber-500/30 bg-amber-500/5">
          <CardContent className="p-5 text-sm">
            {t(
              "pages.agent.tools.proactive.disabled",
              "Proactive delivery is disabled. Enable proactive_delivery.enabled in the configuration to use saved targets.",
            )}
          </CardContent>
        </Card>
      ) : null}

      <Card className="border-border/50 bg-card/70 rounded-2xl border shadow-sm">
        <CardContent className="space-y-4 p-6">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">
              {t("pages.agent.tools.proactive.title", "Proactive delivery")}
            </h2>
            <p className="text-muted-foreground text-sm">
              {t(
                "pages.agent.tools.proactive.description",
                "Send text to a saved botId+targetId pair. Targets are stable aliases for a channel chat.",
              )}
            </p>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <label className="space-y-1 text-sm">
              <span className="font-medium">
                {t("pages.agent.tools.proactive.bot", "Bot (channel name)")}
              </span>
              <Input
                value={draft.bot_id}
                placeholder="telegram"
                onChange={(e) => update("bot_id", e.target.value)}
              />
            </label>
            <label className="space-y-1 text-sm">
              <span className="font-medium">
                {t("pages.agent.tools.proactive.chat", "Chat ID")}
              </span>
              <Input
                value={draft.chat_id}
                placeholder="123456"
                onChange={(e) => update("chat_id", e.target.value)}
              />
            </label>
            <label className="space-y-1 text-sm">
              <span className="font-medium">
                {t("pages.agent.tools.proactive.type", "Chat type")}
              </span>
              <Input
                value={draft.chat_type}
                placeholder="direct"
                onChange={(e) => update("chat_type", e.target.value)}
              />
            </label>
            <label className="space-y-1 text-sm">
              <span className="font-medium">
                {t("pages.agent.tools.proactive.label", "Label")}
              </span>
              <Input
                value={draft.label}
                placeholder="owner"
                onChange={(e) => update("label", e.target.value)}
              />
            </label>
          </div>

          <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
            <div className="space-y-1">
              <p className="text-sm font-medium">
                {t(
                  "pages.agent.tools.proactive.sync",
                  "Mirror session text to this chat",
                )}
              </p>
              <p className="text-muted-foreground text-xs">
                {t(
                  "pages.agent.tools.proactive.sync_hint",
                  "Requires the global session-sync switches. Private text targets only.",
                )}
              </p>
            </div>
            <Switch
              checked={draft.sync_session === true}
              onCheckedChange={(value) => update("sync_session", value)}
            />
          </div>

          <div className="flex justify-end">
            <Button
              onClick={() => void handleCreate()}
              disabled={busy || !draft.bot_id.trim() || !draft.chat_id.trim()}
            >
              {t("pages.agent.tools.proactive.add", "Add target")}
            </Button>
          </div>
        </CardContent>
      </Card>

      <Card className="border-border/50 bg-card/70 rounded-2xl border shadow-sm">
        <CardContent className="space-y-4 p-6">
          <h2 className="text-lg font-semibold">
            {t("pages.agent.tools.proactive.targets", "Saved targets")}
          </h2>
          {targets.length === 0 ? (
            <p className="text-muted-foreground text-sm">
              {t("pages.agent.tools.proactive.empty", "No targets yet.")}
            </p>
          ) : (
            <div className="space-y-2">
              {targets.map((target) => (
                <div
                  key={`${target.bot_id}/${target.target_id}`}
                  className="flex items-center justify-between gap-4 rounded-lg border p-3 text-sm"
                >
                  <div className="min-w-0">
                    <p className="truncate font-medium">
                      {target.label || target.chat_id}
                    </p>
                    <p className="text-muted-foreground truncate text-xs">
                      {target.bot_id} · {target.channel} · {target.chat_id} ·{" "}
                      {target.target_id}
                    </p>
                  </div>
                  <div className="flex gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => update("target_id", target.target_id)}
                    >
                      {t("pages.agent.tools.proactive.use", "Use")}
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={busy}
                      onClick={() => void handleDelete(target)}
                    >
                      {t("common.delete", "Delete")}
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}

          <div className="space-y-2 border-t pt-4">
            <label className="space-y-1 text-sm">
              <span className="font-medium">
                {t("pages.agent.tools.proactive.target_id", "Target ID")}
              </span>
              <Input
                value={draft.target_id}
                placeholder="tgt_..."
                onChange={(e) => update("target_id", e.target.value)}
              />
            </label>
            <label className="space-y-1 text-sm">
              <span className="font-medium">
                {t("pages.agent.tools.proactive.test_text", "Test text")}
              </span>
              <Input
                value={testText}
                onChange={(e) => setTestText(e.target.value)}
              />
            </label>
            <div className="flex items-center justify-between gap-4">
              {testResult ? (
                <p className="text-muted-foreground text-xs">{testResult}</p>
              ) : (
                <span />
              )}
              <Button
                variant="outline"
                disabled={busy}
                onClick={() => void handleSend()}
              >
                {t("pages.agent.tools.proactive.test", "Send test")}
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>

      {error ? <p className="text-destructive text-sm">{error}</p> : null}
    </div>
  )
}
