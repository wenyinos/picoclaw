import { useCallback, useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { type MemoryEntry, memoryApi } from "@/lib/memory-api"

import { badge, fmtDate, isAbortError, useMemoryT } from "../memory-shared"

export function ReviewTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const [entries, setEntries] = useState<MemoryEntry[]>([])
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const load = useCallback(() => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++requestSeqRef.current
    return memoryApi
      .review("pending", controller.signal)
      .then((r) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setEntries(r.entries || [])
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== requestSeqRef.current
        ) {
          return
        }
        onError((e as Error).message)
      })
  }, [onError])

  useEffect(() => {
    void load()
    return () => {
      abortRef.current?.abort()
    }
  }, [load])

  const resolve = (id: string, action: string) =>
    memoryApi
      .resolveReview(id, action)
      .then(() => {
        onNotice(mt("common.processed"))
        load()
      })
      .catch((e: Error) => onError(e.message))

  return (
    <div className="flex flex-col gap-3">
      <p className="text-muted-foreground text-sm">
        {mt("review.description")}
      </p>
      {entries.map((e) => (
        <div key={e.id} className="rounded-lg border p-4">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            {badge(e.realm)}
            {badge(e.layer)}
            <span className="text-muted-foreground">
              {fmtDate(e.created_at)}
            </span>
          </div>
          <p className="mt-2 text-sm">{e.text}</p>
          <div className="mt-3 flex flex-wrap gap-2">
            <Button size="sm" onClick={() => resolve(e.id, "approve")}>
              {mt("review.confirmReal")}
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => resolve(e.id, "approve_fictional")}
            >
              {mt("review.markFictional")}
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => resolve(e.id, "approve_work")}
            >
              {mt("review.markWork")}
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => resolve(e.id, "archive")}
            >
              {mt("review.ignore")}
            </Button>
          </div>
        </div>
      ))}
      {entries.length === 0 && (
        <p className="text-muted-foreground text-sm">{mt("review.empty")}</p>
      )}
    </div>
  )
}
