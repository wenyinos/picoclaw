import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"

import {
  type ApprovalSettings,
  getApprovalSettings,
  saveApprovalSettings,
} from "@/api/approval"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { showSaveSuccessOrRestartToast } from "@/lib/restart-required"
import { refreshGatewayState } from "@/store/gateway"

const defaults: ApprovalSettings = {
  enabled: false,
  tools: [],
  timeout_seconds: 60,
}

export function ApprovalTab() {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<ApprovalSettings>(defaults)
  const [initial, setInitial] = useState<ApprovalSettings>(defaults)
  const [toolsText, setToolsText] = useState("")
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    let active = true
    void getApprovalSettings()
      .then((value) => {
        if (!active) return
        setDraft(value)
        setInitial(value)
        setToolsText((value.tools ?? []).join(", "))
      })
      .catch((err: unknown) => {
        if (active) setError(err instanceof Error ? err.message : String(err))
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [])

  const handleSave = async () => {
    setBusy(true)
    setError("")
    setSaved(false)
    const tools = toolsText
      .split(",")
      .map((item) => item.trim())
      .filter(Boolean)
    try {
      const payload = {
        ...draft,
        tools,
        timeout_seconds: Math.max(0, Math.min(600, draft.timeout_seconds)),
      }
      await saveApprovalSettings(payload)
      setDraft(payload)
      setInitial(payload)
      setSaved(true)
      const gateway = await refreshGatewayState({ force: true })
      showSaveSuccessOrRestartToast(
        t,
        t("pages.agent.tools.approval.saved", "Saved."),
        t("pages.agent.tools.approval.title", "Tool approvals"),
        gateway?.restartRequired === true,
      )
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  if (loading) {
    return <Skeleton className="h-64 w-full rounded-2xl" />
  }

  const dirty =
    JSON.stringify({ ...draft, toolsText }) !==
    JSON.stringify({ ...initial, toolsText: initial.tools.join(", ") })

  return (
    <div className="animate-in fade-in slide-in-from-bottom-2 space-y-6 duration-500">
      <Card className="border-border/50 bg-card/70 rounded-2xl border shadow-sm">
        <CardContent className="space-y-5 p-6">
          <div className="space-y-1">
            <h2 className="text-lg font-semibold">
              {t("pages.agent.tools.approval.title", "Tool approvals")}
            </h2>
            <p className="text-muted-foreground text-sm">
              {t(
                "pages.agent.tools.approval.description",
                "Ask the active chat to approve selected tools with a redacted parameter summary. Discord, Telegram, Feishu and QQ show native Approve/Reject buttons; other channels fall back to text.",
              )}
            </p>
          </div>

          <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
            <div className="space-y-1">
              <p className="text-sm font-medium">
                {t("pages.agent.tools.approval.enabled", "Enable approvals")}
              </p>
              <p className="text-muted-foreground text-xs">
                {t(
                  "pages.agent.tools.approval.enabled_hint",
                  "Only the requester may approve or reject. Timed-out requests are denied.",
                )}
              </p>
            </div>
            <Switch
              checked={draft.enabled}
              onCheckedChange={(value) => {
                setSaved(false)
                setDraft((current) => ({ ...current, enabled: value }))
              }}
            />
          </div>

          <label className="space-y-2 text-sm">
            <span className="font-medium">
              {t("pages.agent.tools.approval.tools", "Tools (comma separated)")}
            </span>
            <Input
              value={toolsText}
              placeholder="exec, write_file"
              onChange={(e) => {
                setSaved(false)
                setToolsText(e.target.value)
              }}
            />
          </label>

          <label className="space-y-2 text-sm">
            <span className="font-medium">
              {t("pages.agent.tools.approval.timeout", "Timeout (seconds)")}
            </span>
            <Input
              type="number"
              min={0}
              max={600}
              value={draft.timeout_seconds}
              onChange={(e) => {
                setSaved(false)
                setDraft((current) => ({
                  ...current,
                  timeout_seconds: Number(e.target.value),
                }))
              }}
            />
          </label>
        </CardContent>
      </Card>

      {error ? <p className="text-destructive text-sm">{error}</p> : null}
      {saved ? (
        <p className="text-sm text-emerald-600 dark:text-emerald-400">
          {t("pages.agent.tools.approval.saved", "Saved.")}
        </p>
      ) : null}

      <div className="flex justify-end">
        <Button
          onClick={() => void handleSave()}
          disabled={busy || !dirty}
          className="rounded-xl"
        >
          {busy
            ? t("pages.agent.tools.approval.saving", "Saving...")
            : t("pages.agent.tools.approval.save", "Save settings")}
        </Button>
      </div>
    </div>
  )
}
