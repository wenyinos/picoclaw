import { IconCheck, IconShieldCheck, IconX } from "@tabler/icons-react"
import { useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import { resolvePicoApproval } from "@/api/pico"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import type { ChatApprovalState } from "@/store/chat"

interface ApprovalCardProps {
  approval: ChatApprovalState
  sessionId: string
}

export function ApprovalCard({ approval, sessionId }: ApprovalCardProps) {
  const { t } = useTranslation()
  const [submitting, setSubmitting] = useState<"approve" | "reject" | null>(
    null,
  )

  const handleAction = async (action: "approve" | "reject") => {
    if (submitting || approval.status !== "pending") {
      return
    }
    setSubmitting(action)
    try {
      await resolvePicoApproval(approval.approvalId, action, sessionId)
    } catch (err) {
      const message =
        err instanceof Error ? err.message : t("chat.approvalFailed")
      toast.error(message)
    } finally {
      setSubmitting(null)
    }
  }

  const statusLabel =
    approval.status === "approved"
      ? t("chat.approvalStatusApproved")
      : approval.status === "rejected"
        ? t("chat.approvalStatusRejected")
        : approval.status === "expired"
          ? t("chat.approvalStatusExpired")
          : t("chat.approvalStatusPending")

  const statusClass =
    approval.status === "approved"
      ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
      : approval.status === "rejected"
        ? "border-destructive/30 bg-destructive/10 text-destructive"
        : approval.status === "expired"
          ? "border-border bg-muted text-muted-foreground"
          : "border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300"

  return (
    <div className="border-border/70 bg-card w-full max-w-xl rounded-xl border p-4 shadow-xs">
      <div className="flex items-start justify-between gap-3">
        <div className="flex items-center gap-2 text-sm font-medium">
          <IconShieldCheck className="text-primary size-4 shrink-0" />
          <span>{t("chat.approvalTitle")}</span>
          <span className="bg-muted rounded px-1.5 py-0.5 font-mono text-xs">
            {approval.tool}
          </span>
        </div>
        <span
          className={cn(
            "inline-flex shrink-0 items-center rounded-full border px-2 py-0.5 text-[11px] font-medium",
            statusClass,
          )}
        >
          {statusLabel}
        </span>
      </div>

      {approval.summary && (
        <pre className="bg-muted/50 border-border/50 mt-3 overflow-x-auto rounded-lg border px-3 py-2 font-mono text-xs break-words whitespace-pre-wrap">
          {approval.summary}
        </pre>
      )}

      {approval.status === "pending" && (
        <div className="mt-3 flex items-center justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={submitting !== null}
            onClick={() => void handleAction("reject")}
            className="gap-1.5"
          >
            <IconX className="size-3.5" />
            {t("chat.approvalReject")}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={submitting !== null}
            onClick={() => void handleAction("approve")}
            className="gap-1.5"
          >
            <IconCheck className="size-3.5" />
            {t("chat.approvalApprove")}
          </Button>
        </div>
      )}
    </div>
  )
}
