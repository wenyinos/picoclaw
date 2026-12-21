import { IconRefresh } from "@tabler/icons-react"
import { useState } from "react"

import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import { useGateway } from "@/hooks/use-gateway"

import { useMemoryT } from "./memory-shared"
import { EntriesTab } from "./tabs/entries-tab"
import { GovernanceTab } from "./tabs/governance-tab"
import { MigrationTab } from "./tabs/migration-tab"
import { OverviewTab } from "./tabs/overview-tab"
import { RelationshipTab } from "./tabs/relationship-tab"
import { RepairTab } from "./tabs/repair-tab"
import { ReviewTab } from "./tabs/review-tab"
import { SettingsTab } from "./tabs/settings-tab"

const TABS = [
  "overview",
  "database",
  "entries",
  "review",
  "relationship",
  "governance",
  "settings",
] as const
type Tab = (typeof TABS)[number]

const TAB_LABEL_KEYS: Record<Tab, string> = {
  overview: "tabs.overview",
  database: "tabs.database",
  entries: "tabs.entries",
  review: "tabs.review",
  relationship: "tabs.relationship",
  governance: "tabs.governance",
  settings: "tabs.settings",
}

const TAB_DESCRIPTION_KEYS: Record<Tab, string> = {
  overview: "tabDescriptions.overview",
  database: "tabDescriptions.database",
  entries: "tabDescriptions.entries",
  review: "tabDescriptions.review",
  relationship: "tabDescriptions.relationship",
  governance: "tabDescriptions.governance",
  settings: "tabDescriptions.settings",
}

export function MemoryPage() {
  const mt = useMemoryT()
  const [tab, setTab] = useState<Tab>("overview")
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")
  const {
    state: gatewayState,
    canStart,
    restartRequired,
    restart,
    loading: gatewayLoading,
  } = useGateway()

  const handleRestartGateway = () => {
    if (gatewayLoading || gatewayState !== "running" || !canStart) return
    void restart()
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader title={mt("title")}>
        {restartRequired && (
          <Button
            variant="secondary"
            className="bg-amber-500/15 text-amber-700 hover:bg-amber-500/25 hover:text-amber-800 dark:text-amber-300"
            onClick={handleRestartGateway}
            disabled={gatewayLoading || gatewayState !== "running" || !canStart}
          >
            <IconRefresh className="size-4" />
            {gatewayState === "restarting"
              ? mt("settings.restarting")
              : mt("settings.restartGateway")}
          </Button>
        )}
      </PageHeader>

      <div className="min-h-0 flex-1 [scrollbar-gutter:stable] overflow-y-auto">
        <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 p-6">
          <p className="text-muted-foreground text-sm">{mt("description")}</p>

          <div className="flex flex-wrap gap-2 border-b pb-3">
            {TABS.map((t) => (
              <button
                key={t}
                onClick={() => setTab(t)}
                className={`rounded-md px-3 py-1.5 text-sm transition-colors ${
                  tab === t
                    ? "bg-primary text-primary-foreground"
                    : "hover:bg-muted"
                }`}
              >
                {mt(TAB_LABEL_KEYS[t])}
              </button>
            ))}
          </div>

          <p className="text-muted-foreground text-sm">
            {mt(TAB_DESCRIPTION_KEYS[tab])}
          </p>

          {error && (
            <div className="rounded-md bg-red-500/10 p-3 text-sm text-red-500">
              {error}
            </div>
          )}
          {notice && (
            <div className="rounded-md bg-emerald-500/10 p-3 text-sm text-emerald-600">
              {notice}
            </div>
          )}

          {tab === "overview" && <OverviewTab onError={setError} />}
          {tab === "database" && (
            <DatabaseTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "entries" && (
            <EntriesTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "review" && (
            <ReviewTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "relationship" && (
            <RelationshipTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "governance" && (
            <GovernanceTab onError={setError} onNotice={setNotice} />
          )}
          {tab === "settings" && (
            <SettingsTab onError={setError} onNotice={setNotice} />
          )}
        </div>
      </div>
    </div>
  )
}

function DatabaseTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  return (
    <div className="flex flex-col gap-4">
      <div className="bg-muted/20 rounded-lg border p-4">
        <h2 className="text-sm font-semibold">{mt("database.title")}</h2>
        <p className="text-muted-foreground mt-1 text-sm">
          {mt("database.description")}
        </p>
      </div>
      <MigrationTab onError={onError} onNotice={onNotice} />
      <RepairTab onError={onError} onNotice={onNotice} />
    </div>
  )
}
