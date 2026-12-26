import { useCallback, useState } from "react"
import { useTranslation } from "react-i18next"

import { type MemoryChangePlan } from "@/lib/memory-api"

import {
  type ConfirmDialogState,
  MemoryConfirmDialog,
} from "./memory-confirm-dialog"

export type { ConfirmDialogState }

export type MemoryTranslate = (
  key: string,
  values?: Record<string, string | number>,
) => string

export function useMemoryT(): MemoryTranslate {
  const { t } = useTranslation()
  return (key, values) => String(t(`memory.${key}`, values))
}

export const PAGE_SIZE = 100

// Must match the backend catch-all value in pkg/memstore/predicate.go; only
// the comparison uses the literal, while the UI shows a localized label.
export const UNCATEGORIZED_PREDICATE = "待分类"

export function isAbortError(error: unknown): boolean {
  return (
    (error instanceof DOMException || error instanceof Error) &&
    error.name === "AbortError"
  )
}

export function fmtDate(ms?: number) {
  if (!ms) return "-"
  return new Date(ms).toLocaleString()
}

export function badge(value: string) {
  return (
    <span className="bg-muted text-muted-foreground inline-block max-w-full truncate rounded-full px-2 py-0.5 align-bottom text-[11px] whitespace-nowrap">
      {value}
    </span>
  )
}

export function isBoundaryPlan(plan: MemoryChangePlan) {
  return plan.action === "boundary_add" || plan.action === "boundary_correct"
}

export function isPreferencePlan(plan: MemoryChangePlan) {
  return (
    plan.action === "preference_add" || plan.action === "preference_correct"
  )
}

export function isProposalPlan(plan: MemoryChangePlan) {
  return isBoundaryPlan(plan) || isPreferencePlan(plan)
}

export function proposalPlanDetails(plan: MemoryChangePlan) {
  try {
    const parsed = JSON.parse(plan.payload || "{}") as Record<string, unknown>
    return {
      text: typeof parsed.text === "string" ? parsed.text : "",
      targetText:
        typeof parsed.target_text === "string" ? parsed.target_text : "",
      facet: typeof parsed.facet === "string" ? parsed.facet : "",
    }
  } catch {
    return { text: "", targetText: "", facet: "" }
  }
}

export function boundaryPlanDetails(plan: MemoryChangePlan) {
  return proposalPlanDetails(plan)
}

export function useConfirmDialog() {
  const [state, setState] = useState<ConfirmDialogState | null>(null)
  const confirm = useCallback(
    (
      message: string,
      onConfirm: () => void | Promise<void>,
      options?: { destructive?: boolean },
    ) => {
      setState({ message, onConfirm, destructive: options?.destructive })
    },
    [],
  )
  const close = useCallback(() => setState(null), [])
  const dialog = <MemoryConfirmDialog state={state} onClose={close} />
  return { confirm, dialog }
}
