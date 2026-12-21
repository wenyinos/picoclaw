import { IconArrowsSort } from "@tabler/icons-react"
import { useTranslation } from "react-i18next"

import type { ModelInfo } from "@/api/models"
import { ConfigChangeNotice } from "@/components/config-change-notice"
import { Button } from "@/components/ui/button"

import type { ProviderGroup } from "./default-chain-logic"
import { ProviderSection } from "./provider-section"

interface DefaultChainSummaryCardProps {
  defaultModelLabel: string
  fallbackCount: number
  onManage: () => void
}

export function DefaultChainSummaryCard({
  defaultModelLabel,
  fallbackCount,
  onManage,
}: DefaultChainSummaryCardProps) {
  const { t } = useTranslation()
  return (
    <div className="bg-muted/30 mt-4 rounded-xl border px-4 py-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <p className="text-sm font-medium">
            {t("models.defaultChain.title")}
          </p>
          <p className="text-muted-foreground mt-1 text-sm">
            {defaultModelLabel
              ? t("models.defaultChain.summary", {
                  model: defaultModelLabel,
                  count: fallbackCount,
                })
              : t("models.defaultChain.noDefault")}
          </p>
        </div>
        <Button size="sm" variant="outline" onClick={onManage}>
          <IconArrowsSort className="size-4" />
          {t("models.defaultChain.manage")}
        </Button>
      </div>
    </div>
  )
}

interface ModelsProviderListProps {
  providerGroups: ProviderGroup[]
  onEdit: (model: ModelInfo) => void
  onSetDefault: (model: ModelInfo) => void
  onToggleFallback: (model: ModelInfo) => void
  onDelete: (model: ModelInfo) => void
  fallbackChain: string[]
  defaultModelName: string
  defaultModelEntryCount: number
  defaultChainAllowedModelNames: Set<string>
  fallbackDefaultConflictModelNames: Set<string>
}

export function ModelsProviderList({
  providerGroups,
  onEdit,
  onSetDefault,
  onToggleFallback,
  onDelete,
  fallbackChain,
  defaultModelName,
  defaultModelEntryCount,
  defaultChainAllowedModelNames,
  fallbackDefaultConflictModelNames,
}: ModelsProviderListProps) {
  return (
    <div className="pb-8">
      {providerGroups.map((providerGroup) => (
        <ProviderSection
          key={providerGroup.key}
          provider={providerGroup.provider}
          models={providerGroup.models}
          onEdit={onEdit}
          onSetDefault={onSetDefault}
          onToggleFallback={onToggleFallback}
          onDelete={onDelete}
          fallbackChain={fallbackChain}
          defaultModelName={defaultModelName}
          defaultModelEntryCount={defaultModelEntryCount}
          defaultChainAllowedModelNames={defaultChainAllowedModelNames}
          fallbackDefaultConflictModelNames={fallbackDefaultConflictModelNames}
        />
      ))}
    </div>
  )
}

interface UnsavedChainNoticeBarProps {
  disabled: boolean
  saving: boolean
  onReset: () => void
  onSave: () => void
}

export function UnsavedChainNoticeBar({
  disabled,
  saving,
  onReset,
  onSave,
}: UnsavedChainNoticeBarProps) {
  const { t } = useTranslation()
  return (
    <div className="border-border/70 bg-background/95 supports-backdrop-filter:bg-background/80 shrink-0 border-t px-4 py-3 shadow-[0_-12px_30px_rgba(15,23,42,0.10)] backdrop-blur">
      <div className="mx-auto flex w-full max-w-[1400px] flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex-1">
          <ConfigChangeNotice
            kind="save"
            title={t("common.saveChangesTitle")}
            description={t("models.defaultChain.unsaved")}
          />
        </div>
        <div className="flex items-center justify-end gap-2">
          <Button variant="outline" onClick={onReset} disabled={disabled}>
            {t("common.reset")}
          </Button>
          <Button onClick={onSave} disabled={disabled}>
            {saving ? t("common.saving") : t("common.save")}
          </Button>
        </div>
      </div>
    </div>
  )
}
