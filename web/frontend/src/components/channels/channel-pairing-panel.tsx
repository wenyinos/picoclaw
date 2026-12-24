import { IconLoader2, IconRefresh } from "@tabler/icons-react"
import { useCallback, useEffect, useState } from "react"
import { useTranslation } from "react-i18next"

import {
  type ChannelPairingResponse,
  approveChannelPairing,
  getChannelPairing,
  rejectChannelPairing,
  revokeChannelPairing,
} from "@/api/channels"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"

interface ChannelPairingPanelProps {
  channelName: string
  dmPolicy: string
  onPolicyChange: (policy: string) => void
}

function formatTimestamp(raw: string): string {
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString()
}

export function ChannelPairingPanel({
  channelName,
  dmPolicy,
  onPolicyChange,
}: ChannelPairingPanelProps) {
  const { t } = useTranslation()
  const [data, setData] = useState<ChannelPairingResponse | null>(null)
  const [loading, setLoading] = useState(false)
  const [busyKey, setBusyKey] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const loadPairing = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const next = await getChannelPairing(channelName)
      setData(next)
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : t("channels.pairing.loadFailed", "Failed to load pairing list."),
      )
    } finally {
      setLoading(false)
    }
  }, [channelName, t])

  useEffect(() => {
    void loadPairing()
  }, [loadPairing])

  const handleApprove = async (code: string) => {
    setBusyKey(`approve:${code}`)
    setError(null)
    try {
      const next = await approveChannelPairing(channelName, code)
      setData(next)
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : t("channels.pairing.actionFailed", "Pairing action failed."),
      )
    } finally {
      setBusyKey(null)
    }
  }

  const handleReject = async (code: string) => {
    setBusyKey(`reject:${code}`)
    setError(null)
    try {
      const next = await rejectChannelPairing(channelName, code)
      setData(next)
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : t("channels.pairing.actionFailed", "Pairing action failed."),
      )
    } finally {
      setBusyKey(null)
    }
  }

  const handleRevoke = async (canonicalID: string) => {
    setBusyKey(`revoke:${canonicalID}`)
    setError(null)
    try {
      const next = await revokeChannelPairing(channelName, canonicalID)
      setData(next)
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : t("channels.pairing.actionFailed", "Pairing action failed."),
      )
    } finally {
      setBusyKey(null)
    }
  }

  const pending = data?.pending ?? []
  const approved = data?.approved ?? []

  return (
    <div className="bg-card text-card-foreground border-border/60 space-y-5 rounded-xl border px-6 py-5 shadow-sm">
      <div className="flex items-start justify-between gap-6">
        <div className="space-y-1">
          <p className="text-sm font-medium">
            {t("channels.pairing.policyLabel", "Direct message access policy")}
          </p>
          <p className="text-muted-foreground text-sm">
            {t(
              "channels.pairing.policyHint",
              "Controls how unauthorized direct chats are handled. Pairing replies with a one-time code until approved here.",
            )}
          </p>
        </div>
        <Select value={dmPolicy} onValueChange={onPolicyChange}>
          <SelectTrigger className="w-44">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="pairing">
              {t("channels.pairing.policyPairing", "Pairing code (default)")}
            </SelectItem>
            <SelectItem value="allowlist">
              {t("channels.pairing.policyAllowlist", "Allowlist only")}
            </SelectItem>
            <SelectItem value="open">
              {t("channels.pairing.policyOpen", "Open to all DMs")}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div className="border-border/50 space-y-4 border-t pt-4">
        <div className="flex items-center justify-between gap-3">
          <div>
            <p className="text-sm font-medium">
              {t("channels.pairing.pendingTitle", "Pending pairing requests")}
            </p>
            <p className="text-muted-foreground text-xs">
              {t(
                "channels.pairing.pendingHint",
                "Approving a code authorizes this sender immediately without restarting the gateway.",
              )}
            </p>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void loadPairing()}
            disabled={loading || busyKey !== null}
          >
            {loading ? (
              <IconLoader2 className="size-4 animate-spin" />
            ) : (
              <IconRefresh className="size-4" />
            )}
            {t("channels.pairing.refresh", "Refresh")}
          </Button>
        </div>

        {error && <p className="text-destructive text-sm">{error}</p>}

        {pending.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {t("channels.pairing.pendingEmpty", "No pending pairing requests.")}
          </p>
        ) : (
          <div className="space-y-2">
            {pending.map((item) => {
              const display =
                item.display_name || item.username || item.canonical_id
              const approveBusy = busyKey === `approve:${item.code}`
              const rejectBusy = busyKey === `reject:${item.code}`
              return (
                <div
                  key={item.code}
                  className="border-border/60 flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3 py-2.5"
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <code className="bg-muted rounded px-2 py-0.5 font-mono text-sm font-semibold">
                        {item.code}
                      </code>
                      <span className="truncate text-sm font-medium">
                        {display}
                      </span>
                    </div>
                    <p className="text-muted-foreground truncate text-xs">
                      {item.canonical_id} ·{" "}
                      {t("channels.pairing.expiresAt", "Expires")}{" "}
                      {formatTimestamp(item.expires_at)}
                    </p>
                  </div>
                  <div className="flex items-center gap-2">
                    <Button
                      type="button"
                      size="sm"
                      disabled={busyKey !== null}
                      onClick={() => void handleApprove(item.code)}
                    >
                      {approveBusy && (
                        <IconLoader2 className="size-3.5 animate-spin" />
                      )}
                      {t("channels.pairing.approve", "Approve")}
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={busyKey !== null}
                      onClick={() => void handleReject(item.code)}
                    >
                      {rejectBusy && (
                        <IconLoader2 className="size-3.5 animate-spin" />
                      )}
                      {t("channels.pairing.reject", "Reject")}
                    </Button>
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>

      <div className="border-border/50 space-y-3 border-t pt-4">
        <p className="text-sm font-medium">
          {t("channels.pairing.approvedTitle", "Paired users")}
        </p>
        {approved.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {t(
              "channels.pairing.approvedEmpty",
              "No users approved via pairing yet.",
            )}
          </p>
        ) : (
          <div className="space-y-2">
            {approved.map((item) => {
              const display =
                item.display_name || item.username || item.canonical_id
              const revokeBusy = busyKey === `revoke:${item.canonical_id}`
              return (
                <div
                  key={item.canonical_id}
                  className="border-border/60 flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3 py-2.5"
                >
                  <div className="min-w-0 space-y-0.5">
                    <p className="truncate text-sm font-medium">{display}</p>
                    <p className="text-muted-foreground truncate text-xs">
                      {item.canonical_id} ·{" "}
                      {t("channels.pairing.approvedAt", "Approved")}{" "}
                      {formatTimestamp(item.approved_at)}
                    </p>
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={busyKey !== null}
                    onClick={() => void handleRevoke(item.canonical_id)}
                  >
                    {revokeBusy && (
                      <IconLoader2 className="size-3.5 animate-spin" />
                    )}
                    {t("channels.pairing.revoke", "Revoke")}
                  </Button>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
