import {
  IconDownload,
  IconEdit,
  IconHistory,
  IconSearch,
  IconTrash,
} from "@tabler/icons-react"
import dayjs from "dayjs"
import { type RefObject, useState } from "react"
import { useTranslation } from "react-i18next"

import { type SessionSummary, getSessionExportUrl } from "@/api/sessions"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"

interface SessionHistoryMenuProps {
  sessions: SessionSummary[]
  activeSessionId: string
  hasMore: boolean
  loadError: boolean
  loadErrorMessage: string
  observerRef: RefObject<HTMLDivElement | null>
  searchQuery?: string
  onSearchChange?: (query: string) => void
  onOpenChange: (open: boolean) => void
  onSwitchSession: (sessionId: string) => void
  onDeleteSession: (sessionId: string) => void
  onRenameSession?: (sessionId: string, title: string) => void
}

export function SessionHistoryMenu({
  sessions,
  activeSessionId,
  hasMore,
  loadError,
  loadErrorMessage,
  observerRef,
  searchQuery = "",
  onSearchChange,
  onOpenChange,
  onSwitchSession,
  onDeleteSession,
  onRenameSession,
}: SessionHistoryMenuProps) {
  const { t } = useTranslation()
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editingTitle, setEditingTitle] = useState("")

  const commitRename = (sessionId: string) => {
    const trimmed = editingTitle.trim()
    setEditingId(null)
    if (trimmed && onRenameSession) {
      onRenameSession(sessionId, trimmed)
    }
  }

  return (
    <DropdownMenu onOpenChange={onOpenChange}>
      <DropdownMenuTrigger asChild>
        <Button variant="secondary" size="sm" className="h-9 gap-2">
          <IconHistory className="size-4" />
          <span className="hidden sm:inline">{t("chat.history")}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-80">
        {onSearchChange && (
          <div
            className="border-border/60 border-b p-2"
            onClick={(e) => e.stopPropagation()}
            onKeyDown={(e) => e.stopPropagation()}
          >
            <div className="relative">
              <IconSearch className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
              <Input
                value={searchQuery}
                onChange={(e) => onSearchChange(e.target.value)}
                placeholder={t("chat.searchSessionsPlaceholder")}
                className="h-8 pl-8 text-xs"
              />
            </div>
          </div>
        )}
        <ScrollArea className="max-h-[300px]">
          {loadError && (
            <DropdownMenuItem disabled>
              <span className="text-destructive text-xs">
                {loadErrorMessage}
              </span>
            </DropdownMenuItem>
          )}
          {sessions.length === 0 && !loadError ? (
            <DropdownMenuItem disabled>
              <span className="text-muted-foreground text-xs">
                {t("chat.noHistory")}
              </span>
            </DropdownMenuItem>
          ) : (
            sessions.map((session) => (
              <DropdownMenuItem
                key={session.id}
                className={`group relative my-0.5 flex flex-col items-start gap-0.5 pr-20 ${
                  session.id === activeSessionId ? "bg-accent" : ""
                }`}
                onClick={() => {
                  if (editingId !== session.id) {
                    onSwitchSession(session.id)
                  }
                }}
              >
                {editingId === session.id ? (
                  <Input
                    value={editingTitle}
                    autoFocus
                    onClick={(e) => e.stopPropagation()}
                    onKeyDown={(e) => {
                      e.stopPropagation()
                      if (e.key === "Enter") {
                        commitRename(session.id)
                      } else if (e.key === "Escape") {
                        setEditingId(null)
                      }
                    }}
                    onBlur={() => commitRename(session.id)}
                    onChange={(e) => setEditingTitle(e.target.value)}
                    className="h-7 w-full text-xs"
                  />
                ) : (
                  <span className="line-clamp-1 text-sm font-medium">
                    {session.title}
                  </span>
                )}
                <span className="text-muted-foreground text-xs">
                  {t("chat.messagesCount", {
                    count: session.message_count,
                  })}{" "}
                  · {dayjs(session.updated).fromNow()}
                </span>
                <div className="absolute top-1/2 right-1.5 flex -translate-y-1/2 items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100">
                  {onRenameSession && (
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t("chat.renameSession")}
                      title={t("chat.renameSession")}
                      className="text-muted-foreground hover:text-foreground h-6 w-6"
                      onClick={(e) => {
                        e.preventDefault()
                        e.stopPropagation()
                        setEditingId(session.id)
                        setEditingTitle(session.title)
                      }}
                    >
                      <IconEdit className="h-3.5 w-3.5" />
                    </Button>
                  )}
                  <a
                    href={getSessionExportUrl(session.id, "md")}
                    download
                    aria-label={t("chat.exportSession")}
                    title={t("chat.exportSession")}
                    className="text-muted-foreground hover:bg-muted hover:text-foreground inline-flex h-6 w-6 items-center justify-center rounded-md"
                    onClick={(e) => e.stopPropagation()}
                  >
                    <IconDownload className="h-3.5 w-3.5" />
                  </a>
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={t("chat.deleteSession")}
                    title={t("chat.deleteSession")}
                    className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive h-6 w-6"
                    onClick={(e) => {
                      e.preventDefault()
                      e.stopPropagation()
                      onDeleteSession(session.id)
                    }}
                  >
                    <IconTrash className="h-3.5 w-3.5" />
                  </Button>
                </div>
              </DropdownMenuItem>
            ))
          )}
          {hasMore && sessions.length > 0 && (
            <div ref={observerRef} className="py-2 text-center">
              <span className="text-muted-foreground animate-pulse text-xs">
                {t("chat.loadingMore")}
              </span>
            </div>
          )}
        </ScrollArea>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
