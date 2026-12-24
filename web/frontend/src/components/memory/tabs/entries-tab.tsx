import { useCallback, useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { type MemoryEntry, memoryApi } from "@/lib/memory-api"

import {
  PAGE_SIZE,
  UNCATEGORIZED_PREDICATE,
  badge,
  fmtDate,
  isAbortError,
  useMemoryT,
} from "../memory-shared"

export function EntriesTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const [entries, setEntries] = useState<MemoryEntry[]>([])
  const [query, setQuery] = useState("")
  const [realm, setRealm] = useState("")
  const [layer, setLayer] = useState("")
  const [status, setStatus] = useState("")
  const [page, setPage] = useState(1)
  const [hasMore, setHasMore] = useState(false)
  const [loading, setLoading] = useState(false)
  const [selected, setSelected] = useState<MemoryEntry | null>(null)
  const [draft, setDraft] = useState("")
  const [importance, setImportance] = useState(0.7)
  const [predicate, setPredicate] = useState("")
  const [facet, setFacet] = useState("")
  const listRef = useRef<HTMLDivElement>(null)
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const loadPage = useCallback(
    (
      nextPage: number,
      filters: { query: string; realm: string; layer: string; status: string },
      scroll: boolean,
    ) => {
      abortRef.current?.abort()
      const controller = new AbortController()
      abortRef.current = controller
      const seq = ++requestSeqRef.current
      const targetPage = Math.max(1, nextPage)
      const params: Record<string, string> = {
        limit: String(PAGE_SIZE + 1),
        offset: String((targetPage - 1) * PAGE_SIZE),
      }
      if (filters.query) params.q = filters.query
      if (filters.realm) params.realm = filters.realm
      if (filters.layer) params.layer = filters.layer
      if (filters.status) params.status = filters.status

      setLoading(true)
      memoryApi
        .entries(params, controller.signal)
        .then((r) => {
          if (controller.signal.aborted || seq !== requestSeqRef.current) return
          const list = r.entries || []
          setEntries(list.slice(0, PAGE_SIZE))
          setHasMore(list.length > PAGE_SIZE)
          setPage(targetPage)
          if (scroll) {
            requestAnimationFrame(() =>
              listRef.current?.scrollIntoView({ block: "start" }),
            )
          }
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
        .finally(() => {
          if (seq === requestSeqRef.current) {
            setLoading(false)
          }
        })
    },
    [onError],
  )

  const load = (
    nextPage = page,
    filters: { query: string; realm: string; layer: string; status: string } = {
      query,
      realm,
      layer,
      status,
    },
    scroll = nextPage !== page,
  ) => {
    loadPage(nextPage, filters, scroll)
  }

  useEffect(() => {
    loadPage(1, { query: "", realm: "", layer: "", status: "" }, false)
    return () => {
      abortRef.current?.abort()
    }
  }, [loadPage])

  const select = (e: MemoryEntry) => {
    setSelected(e)
    setDraft(e.text)
    setImportance(e.importance)
    setPredicate(e.predicate || "")
    setFacet(e.facet || "")
  }

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_340px]">
      <div className="flex min-w-0 flex-col gap-3">
        <div className="flex flex-wrap gap-2">
          <Input
            placeholder={mt("entries.searchPlaceholder")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter")
                load(1, { query, realm, layer, status }, true)
            }}
            className="w-48"
          />
          <select
            className="h-9 rounded-md border bg-transparent px-2 text-sm"
            value={realm}
            onChange={(e) => {
              const value = e.target.value
              setRealm(value)
              load(1, { query, realm: value, layer, status }, true)
            }}
          >
            <option value="">{mt("entries.allRealms")}</option>
            <option value="real">real</option>
            <option value="fictional">fictional</option>
            <option value="work">work</option>
            <option value="unknown">unknown</option>
          </select>
          <select
            className="h-9 rounded-md border bg-transparent px-2 text-sm"
            value={layer}
            onChange={(e) => {
              const value = e.target.value
              setLayer(value)
              load(1, { query, realm, layer: value, status }, true)
            }}
          >
            <option value="">{mt("entries.allLayers")}</option>
            <option value="profile">profile</option>
            <option value="relationship">relationship</option>
            <option value="episodic">episodic</option>
            <option value="procedural">procedural</option>
            <option value="boundary">boundary</option>
          </select>
          <select
            className="h-9 rounded-md border bg-transparent px-2 text-sm"
            value={status}
            onChange={(e) => {
              const value = e.target.value
              setStatus(value)
              load(1, { query, realm, layer, status: value }, true)
            }}
          >
            <option value="">{mt("entries.allStatuses")}</option>
            <option value="active">active</option>
            <option value="pending_review">pending</option>
            <option value="superseded">superseded</option>
            <option value="archived">archived</option>
          </select>
          <Button
            variant="outline"
            onClick={() => load(1, { query, realm, layer, status }, true)}
            disabled={loading}
          >
            {mt("common.search")}
          </Button>
        </div>

        <div ref={listRef} className="overflow-x-auto rounded-lg border">
          <table className="w-full table-fixed text-left text-sm">
            <colgroup>
              <col className="w-[44%]" />
              <col className="w-[30%]" />
              <col className="w-[10%]" />
              <col className="w-[16%]" />
            </colgroup>
            <thead className="bg-muted sticky top-0 z-10">
              <tr>
                <th className="p-2">{mt("common.content")}</th>
                <th className="p-2">{mt("common.type")}</th>
                <th className="p-2">{mt("common.importance")}</th>
                <th className="p-2">{mt("common.status")}</th>
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr
                  key={e.id}
                  className="hover:bg-muted/40 cursor-pointer border-t"
                  onClick={() => select(e)}
                >
                  <td className="min-w-0 truncate p-2" title={e.text}>
                    {e.text}
                  </td>
                  <td className="min-w-0 p-2">
                    <div className="flex min-w-0 flex-wrap gap-1">
                      {badge(e.realm)}
                      {badge(e.layer)}
                      {e.predicate
                        ? badge(
                            e.predicate === UNCATEGORIZED_PREDICATE
                              ? mt("entries.uncategorized")
                              : e.predicate,
                          )
                        : null}
                      {e.facet ? badge(e.facet) : null}
                    </div>
                  </td>
                  <td className="p-2 whitespace-nowrap">
                    {e.importance.toFixed(2)}
                  </td>
                  <td className="p-2 whitespace-nowrap">{badge(e.status)}</td>
                </tr>
              ))}
              {entries.length === 0 && (
                <tr>
                  <td
                    className="text-muted-foreground p-4 text-center"
                    colSpan={4}
                  >
                    {loading ? mt("common.loading") : mt("entries.noMatches")}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
          <span className="text-muted-foreground">
            {loading
              ? mt("common.loading")
              : mt("common.pageSize", { size: PAGE_SIZE })}
          </span>
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => load(page - 1)}
              disabled={page <= 1 || loading}
            >
              {mt("common.previousPage")}
            </Button>
            <span className="min-w-16 text-center">
              {mt("common.pageNumber", { page })}
            </span>
            <Button
              variant="outline"
              size="sm"
              onClick={() => load(page + 1)}
              disabled={!hasMore || loading}
            >
              {mt("common.nextPage")}
            </Button>
          </div>
        </div>
      </div>

      <div className="min-w-0 self-start rounded-lg border p-4 lg:sticky lg:top-4 lg:max-h-[calc(100vh-2rem)] lg:overflow-y-auto lg:overscroll-contain">
        {!selected ? (
          <p className="text-muted-foreground text-sm">
            {mt("common.selectEntry")}
          </p>
        ) : (
          <div className="flex flex-col gap-3">
            <div className="text-muted-foreground text-xs">{selected.id}</div>
            <Textarea
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              className="min-h-32"
            />
            <label className="text-sm">
              {mt("common.importance")}
              <Input
                type="number"
                min={0}
                max={1}
                step={0.05}
                value={importance}
                onChange={(e) => setImportance(Number(e.target.value))}
                className="mt-1"
              />
            </label>
            <div className="grid grid-cols-2 gap-2">
              <label className="text-sm">
                predicate
                <Input
                  value={predicate}
                  onChange={(e) => setPredicate(e.target.value)}
                  className="mt-1"
                />
              </label>
              <label className="text-sm">
                facet
                <Input
                  value={facet}
                  onChange={(e) => setFacet(e.target.value)}
                  className="mt-1"
                />
              </label>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button
                onClick={() =>
                  memoryApi
                    .updateEntry(selected.id, {
                      text: draft,
                      importance,
                      predicate,
                      facet,
                    })
                    .then((e) => {
                      setSelected(e)
                      onNotice(mt("common.saved"))
                      load(page)
                    })
                    .catch((err: Error) => onError(err.message))
                }
              >
                {mt("common.save")}
              </Button>
              <Button
                variant="outline"
                onClick={() =>
                  memoryApi
                    .archiveEntry(selected.id)
                    .then(() => {
                      onNotice(mt("common.archived"))
                      setSelected(null)
                      load(page)
                    })
                    .catch((err: Error) => onError(err.message))
                }
              >
                {mt("common.archive")}
              </Button>
              <Button
                variant="outline"
                onClick={() =>
                  memoryApi
                    .restoreEntry(selected.id)
                    .then(() => {
                      onNotice(mt("common.restored"))
                      load(page)
                    })
                    .catch((err: Error) => onError(err.message))
                }
              >
                {mt("common.restore")}
              </Button>
            </div>
            <div className="text-muted-foreground text-xs">
              {mt("common.sourceUpdated", {
                source: selected.sources?.[0]?.source_type || "-",
                date: fmtDate(selected.updated_at),
              })}
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
