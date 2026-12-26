import { IconRefresh } from "@tabler/icons-react"
import { useCallback, useEffect, useState } from "react"
import { useTranslation } from "react-i18next"

import {
  type UsageBucket,
  type UsageSummaryResponse,
  type UsageWindow,
  getUsageSummary,
} from "@/api/observability"
import { Button } from "@/components/ui/button"

const WINDOWS: UsageWindow[] = ["24h", "7d", "30d", "all"]

function formatTokenCount(value: number): string {
  if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  }
  if (value >= 1_000) {
    return `${(value / 1_000).toFixed(1)}k`
  }
  return String(value)
}

function BucketList({
  title,
  items,
  emptyLabel,
}: {
  title: string
  items: UsageBucket[]
  emptyLabel: string
}) {
  return (
    <div className="border-border/70 bg-muted/20 rounded-md border p-3">
      <div className="text-muted-foreground mb-2 text-xs font-medium">
        {title}
      </div>
      {items.length === 0 ? (
        <div className="text-muted-foreground text-xs">{emptyLabel}</div>
      ) : (
        <div className="space-y-1.5">
          {items.slice(0, 5).map((item) => (
            <div
              key={item.key}
              className="flex items-center justify-between gap-2 text-xs"
            >
              <span className="truncate font-mono">{item.key}</span>
              <span className="text-muted-foreground shrink-0 tabular-nums">
                {formatTokenCount(item.total_tokens)} ({item.requests})
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

export function TokenUsageCard() {
  const { t } = useTranslation()
  const [window, setWindow] = useState<UsageWindow>("24h")
  const [data, setData] = useState<UsageSummaryResponse | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true)
      setError(null)
      try {
        const res = await getUsageSummary(window, signal)
        setData(res)
      } catch (err) {
        if (err instanceof DOMException && err.name === "AbortError") {
          return
        }
        setError(t("pages.logs.usage_error"))
      } finally {
        setLoading(false)
      }
    },
    [t, window],
  )

  useEffect(() => {
    const controller = new AbortController()
    void load(controller.signal)
    return () => controller.abort()
  }, [load])

  const summary = data?.summary

  return (
    <section className="border-border bg-card rounded-lg border p-4 shadow-xs">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <h2 className="text-sm font-semibold">
            {t("pages.logs.usage_title")}
          </h2>
          {data && (
            <span className="text-muted-foreground bg-muted rounded px-1.5 py-0.5 text-[11px]">
              {data.source === "gateway"
                ? t("pages.logs.usage_source_gateway")
                : t("pages.logs.usage_source_local")}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          {WINDOWS.map((win) => (
            <Button
              key={win}
              variant={window === win ? "secondary" : "ghost"}
              size="sm"
              className="h-7 px-2 text-xs"
              onClick={() => setWindow(win)}
            >
              {t(`pages.logs.usage_window_${win}`)}
            </Button>
          ))}
          <Button
            variant="outline"
            size="sm"
            className="h-7 px-2"
            onClick={() => void load()}
            disabled={loading}
          >
            <IconRefresh className="size-3.5" />
          </Button>
        </div>
      </div>

      {error && <div className="text-destructive mb-3 text-xs">{error}</div>}

      <div className="mb-3 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div className="border-border/70 bg-muted/20 rounded-md border p-2.5">
          <div className="text-muted-foreground text-[11px]">
            {t("pages.logs.usage_total")}
          </div>
          <div className="text-lg font-semibold tabular-nums">
            {summary ? formatTokenCount(summary.total_tokens) : "—"}
          </div>
        </div>
        <div className="border-border/70 bg-muted/20 rounded-md border p-2.5">
          <div className="text-muted-foreground text-[11px]">
            {t("pages.logs.usage_prompt")}
          </div>
          <div className="text-lg font-semibold tabular-nums">
            {summary ? formatTokenCount(summary.prompt_tokens) : "—"}
          </div>
        </div>
        <div className="border-border/70 bg-muted/20 rounded-md border p-2.5">
          <div className="text-muted-foreground text-[11px]">
            {t("pages.logs.usage_completion")}
          </div>
          <div className="text-lg font-semibold tabular-nums">
            {summary ? formatTokenCount(summary.completion_tokens) : "—"}
          </div>
        </div>
        <div className="border-border/70 bg-muted/20 rounded-md border p-2.5">
          <div className="text-muted-foreground text-[11px]">
            {t("pages.logs.usage_cache")}
          </div>
          <div className="text-lg font-semibold tabular-nums">
            {summary
              ? formatTokenCount(
                  summary.cache_read_tokens + summary.cache_creation_tokens,
                )
              : "—"}
          </div>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <BucketList
          title={t("pages.logs.usage_by_model")}
          items={summary?.by_model ?? []}
          emptyLabel={t("pages.logs.usage_empty")}
        />
        <BucketList
          title={t("pages.logs.usage_by_purpose")}
          items={summary?.by_purpose ?? []}
          emptyLabel={t("pages.logs.usage_empty")}
        />
      </div>
    </section>
  )
}
