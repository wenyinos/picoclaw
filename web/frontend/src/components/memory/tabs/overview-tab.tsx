import { useCallback, useEffect, useMemo, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import {
  type MemoryOverview,
  type RelationshipValue,
  memoryApi,
} from "@/lib/memory-api"

import { isAbortError, useMemoryT } from "../memory-shared"

export function OverviewTab({ onError }: { onError: (v: string) => void }) {
  const mt = useMemoryT()
  const [overview, setOverview] = useState<MemoryOverview | null>(null)
  const [relationship, setRelationship] = useState<RelationshipValue[]>([])
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const load = useCallback(() => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++requestSeqRef.current
    Promise.all([
      memoryApi.overview(controller.signal),
      memoryApi.relationship(controller.signal),
    ])
      .then(([o, r]) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setOverview(o)
        setRelationship(r.values || [])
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
    load()
    return () => {
      abortRef.current?.abort()
    }
  }, [load])

  const cards = useMemo(
    () => [
      { label: mt("overview.totalEntries"), value: overview?.total ?? 0 },
      { label: mt("overview.active"), value: overview?.active ?? 0 },
      { label: mt("overview.pendingReview"), value: overview?.pending ?? 0 },
      { label: mt("overview.archived"), value: overview?.archived ?? 0 },
      {
        label: mt("overview.dbSize"),
        value: `${Math.round((overview?.db_size ?? 0) / 1024)} KB`,
      },
      { label: mt("overview.revision"), value: overview?.revision ?? 0 },
    ],
    [overview, mt],
  )

  return (
    <div className="flex flex-col gap-6">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3">
        {cards.map((c) => (
          <div key={c.label} className="rounded-lg border p-4">
            <div className="text-muted-foreground text-xs">{c.label}</div>
            <div className="mt-1 text-2xl font-semibold">{c.value}</div>
          </div>
        ))}
      </div>

      <div className="rounded-lg border p-4">
        <h2 className="mb-3 text-sm font-semibold">
          {mt("overview.relationshipTitle")}
        </h2>
        {relationship.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {mt("overview.relationshipEmpty")}
          </p>
        ) : (
          <ul className="grid gap-2 text-sm md:grid-cols-2">
            {relationship.map((r) => (
              <li
                key={r.key}
                className="flex justify-between gap-3 border-b pb-1"
              >
                <span className="text-muted-foreground">{r.key}</span>
                <span className="font-medium">{r.value}</span>
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="flex gap-2">
        <Button variant="outline" onClick={load}>
          {mt("common.refresh")}
        </Button>
        <Button
          variant="outline"
          onClick={() =>
            memoryApi
              .compact()
              .then((r) =>
                alert(mt("overview.compactDone", { count: r.archived })),
              )
              .catch((e: Error) => onError(e.message))
          }
        >
          {mt("overview.compact")}
        </Button>
      </div>
    </div>
  )
}
