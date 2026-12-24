import type { ToolSupportItem, WebSearchConfigResponse } from "@/api/tools"

export type ToolsPageTab =
  | "library"
  | "web-search"
  | "media-settings"
  | "group-history"
  | "proactive"
  | "approval"
export type ToolStatusFilter = "all" | ToolSupportItem["status"]
export type GroupedTools = Array<[string, ToolSupportItem[]]>

export type WebSearchDraftUpdater = (
  updater: (current: WebSearchConfigResponse) => WebSearchConfigResponse,
) => void
