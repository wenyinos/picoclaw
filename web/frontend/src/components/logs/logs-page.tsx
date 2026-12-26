import { IconBolt, IconTrash } from "@tabler/icons-react"
import { useTranslation } from "react-i18next"

import { LogLevelSelect } from "@/components/logs/log-level-select"
import { LogsPanel } from "@/components/logs/logs-panel"
import { TokenUsageCard } from "@/components/logs/token-usage-card"
import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import { useGatewayLogs } from "@/hooks/use-gateway-logs"
import { useLogWrapColumns } from "@/hooks/use-log-wrap-columns"

export function LogsPage() {
  const { t } = useTranslation()
  const {
    clearLogs,
    clearing,
    logs,
    streamConnected,
    streamEnabled,
    streamFallback,
    setStreamEnabled,
  } = useGatewayLogs()
  const { contentRef, measureRef, wrapColumns } = useLogWrapColumns()

  const streamLabel = streamEnabled
    ? streamConnected
      ? t("pages.logs.stream_live")
      : streamFallback
        ? t("pages.logs.stream_fallback")
        : t("pages.logs.stream_connecting")
    : t("pages.logs.stream_toggle")

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        title={t("navigation.logs")}
        children={
          <>
            <LogLevelSelect />

            <Button
              variant={streamEnabled ? "secondary" : "outline"}
              size="sm"
              onClick={() => setStreamEnabled((prev) => !prev)}
            >
              <IconBolt className="size-4" />
              {streamLabel}
            </Button>

            <Button
              variant="outline"
              size="sm"
              onClick={clearLogs}
              disabled={logs.length === 0 || clearing}
            >
              <IconTrash className="size-4" />
              {t("pages.logs.clear")}
            </Button>
          </>
        }
      />

      <div className="flex flex-1 flex-col gap-4 overflow-hidden p-4 sm:p-8">
        <TokenUsageCard />
        <LogsPanel
          logs={logs}
          wrapColumns={wrapColumns}
          contentRef={contentRef}
          measureRef={measureRef}
        />
      </div>
    </div>
  )
}
