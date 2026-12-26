import { useAtomValue } from "jotai"
import { useEffect, useRef, useState } from "react"

import { clearGatewayLogs, getGatewayLogs } from "@/api/gateway"
import { createGatewayLogStreamUrl } from "@/api/observability"
import { gatewayAtom } from "@/store/gateway"

const MAX_LOG_LINES = 2000
const LOG_POLL_INTERVAL_MS = 1000
const ACTIVE_GATEWAY_STATUSES = [
  "running",
  "starting",
  "restarting",
  "stopping",
]

export interface GatewayLogLine {
  id: number
  text: string
}

function keepRecentLogs(logs: GatewayLogLine[]): GatewayLogLine[] {
  if (logs.length <= MAX_LOG_LINES) {
    return logs
  }
  return logs.slice(logs.length - MAX_LOG_LINES)
}

export function useGatewayLogs() {
  const [logs, setLogs] = useState<GatewayLogLine[]>([])
  const [clearing, setClearing] = useState(false)
  const [streamEnabled, setStreamEnabled] = useState(false)
  const [streamConnected, setStreamConnected] = useState(false)
  const [streamFallback, setStreamFallback] = useState(false)
  const logOffsetRef = useRef(0)
  const logRunIdRef = useRef(-1)
  const syncTokenRef = useRef(0)
  const nextLineIdRef = useRef(1)

  const gateway = useAtomValue(gatewayAtom)

  const clearLogs = async () => {
    setClearing(true)
    try {
      const data = await clearGatewayLogs()
      syncTokenRef.current += 1
      setLogs([])
      logOffsetRef.current = data.log_total ?? 0
      if (data.log_run_id !== undefined) {
        logRunIdRef.current = data.log_run_id
      }
    } catch {
      // Ignore clear failures silently to avoid noisy transient errors.
    } finally {
      setClearing(false)
    }
  }

  useEffect(() => {
    if (
      !streamEnabled ||
      !ACTIVE_GATEWAY_STATUSES.includes(gateway.status) ||
      typeof EventSource === "undefined"
    ) {
      setStreamConnected(false)
      setStreamFallback(false)
      return
    }

    let closed = false
    const source = new EventSource(createGatewayLogStreamUrl(200), {
      withCredentials: true,
    })

    source.onopen = () => {
      if (closed) {
        return
      }
      setStreamConnected(true)
      setStreamFallback(false)
      setLogs([])
    }

    source.onmessage = (event) => {
      if (closed) {
        return
      }
      let text = event.data
      try {
        const parsed = JSON.parse(event.data) as unknown
        if (typeof parsed === "string") {
          text = parsed
        }
      } catch {
        // Keep raw payload if it is not JSON-encoded.
      }
      setLogs((prev) =>
        keepRecentLogs([...prev, { id: nextLineIdRef.current++, text }]),
      )
    }

    source.onerror = () => {
      if (closed) {
        return
      }
      setStreamConnected(false)
      setStreamFallback(true)
      source.close()
    }

    return () => {
      closed = true
      setStreamConnected(false)
      source.close()
    }
  }, [gateway.status, streamEnabled])

  useEffect(() => {
    if (
      !ACTIVE_GATEWAY_STATUSES.includes(gateway.status) ||
      (streamEnabled && !streamFallback)
    ) {
      return
    }

    let mounted = true
    let inFlight = false
    let timeout: ReturnType<typeof setTimeout> | null = null

    const clearScheduledPoll = () => {
      if (timeout !== null) {
        clearTimeout(timeout)
        timeout = null
      }
    }

    const scheduleNextPoll = () => {
      if (!mounted || document.visibilityState === "hidden") {
        return
      }
      clearScheduledPoll()
      timeout = setTimeout(() => {
        timeout = null
        void fetchLogs()
      }, LOG_POLL_INTERVAL_MS)
    }

    const fetchLogs = async () => {
      if (!mounted || document.visibilityState === "hidden" || inFlight) {
        return
      }

      clearScheduledPoll()
      inFlight = true

      try {
        const requestToken = syncTokenRef.current
        const requestOffset = logOffsetRef.current
        const requestRunId = logRunIdRef.current
        const data = await getGatewayLogs({
          log_offset: requestOffset,
          log_run_id: requestRunId,
        })

        if (!mounted || requestToken !== syncTokenRef.current) {
          return
        }

        if (data.log_run_id !== undefined && data.log_run_id !== requestRunId) {
          logRunIdRef.current = data.log_run_id
          logOffsetRef.current = 0
          if (data.logs) {
            const replaced: GatewayLogLine[] = data.logs.map((text) => ({
              id: nextLineIdRef.current++,
              text,
            }))
            setLogs(keepRecentLogs(replaced))
            logOffsetRef.current = data.log_total || data.logs.length
          }
        } else if (data.logs && data.logs.length > 0) {
          const nextLogs = data.logs
          const appended: GatewayLogLine[] = nextLogs.map((text) => ({
            id: nextLineIdRef.current++,
            text,
          }))
          setLogs((prev) => keepRecentLogs([...prev, ...appended]))
          logOffsetRef.current =
            data.log_total || logOffsetRef.current + nextLogs.length
        }
      } catch {
        // Ignore simple fetch errors during polling.
      } finally {
        inFlight = false
        scheduleNextPoll()
      }
    }

    const handleVisibilityChange = () => {
      if (document.visibilityState === "hidden") {
        clearScheduledPoll()
        return
      }
      void fetchLogs()
    }

    document.addEventListener("visibilitychange", handleVisibilityChange)
    void fetchLogs()

    return () => {
      mounted = false
      clearScheduledPoll()
      document.removeEventListener("visibilitychange", handleVisibilityChange)
    }
  }, [gateway.status, streamEnabled, streamFallback])

  return {
    clearLogs,
    clearing,
    logs,
    streamConnected,
    streamEnabled,
    streamFallback,
    setStreamEnabled,
  }
}
