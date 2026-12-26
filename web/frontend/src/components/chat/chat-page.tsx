import { IconPlus } from "@tabler/icons-react"
import { useVirtualizer } from "@tanstack/react-virtual"
import { useAtom } from "jotai"
import {
  type ChangeEvent,
  type ClipboardEvent,
  type DragEvent,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import { uploadPicoFile } from "@/api/pico"
import { forkSession, truncateSession } from "@/api/sessions"
import { AssistantMessage } from "@/components/chat/assistant-message"
import {
  ChatComposer,
  type ChatInputDisabledReason,
} from "@/components/chat/chat-composer"
import { ChatEmptyState } from "@/components/chat/chat-empty-state"
import { ModelSelector } from "@/components/chat/model-selector"
import { SessionHistoryMenu } from "@/components/chat/session-history-menu"
import { TypingIndicator } from "@/components/chat/typing-indicator"
import { UserMessage } from "@/components/chat/user-message"
import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  CHAT_IMAGE_ACCEPT,
  buildChatImageAttachments,
  getTransferredFiles,
  hasFileTransfer,
} from "@/features/chat/image-input"
import {
  estimateChatRowHeight,
  visibleChatMessages,
} from "@/features/chat/virtualize"
import { useChatModels } from "@/hooks/use-chat-models"
import { useGateway } from "@/hooks/use-gateway"
import { usePicoChat } from "@/hooks/use-pico-chat"
import { useSessionHistory } from "@/hooks/use-session-history"
import type { AssistantDetailVisibility } from "@/store/chat"
import type { ConnectionState } from "@/store/chat"
import type { ChatAttachment } from "@/store/chat"
import {
  assistantDetailVisibilityAtom,
  shouldShowAssistantMessage,
} from "@/store/chat"
import type { GatewayState } from "@/store/gateway"

function resolveChatInputDisabledReason({
  hasDefaultModel,
  connectionState,
  gatewayState,
}: {
  hasDefaultModel: boolean
  connectionState: ConnectionState
  gatewayState: GatewayState
}): ChatInputDisabledReason | null {
  if (gatewayState === "unknown") {
    return "gatewayUnknown"
  }

  if (gatewayState === "starting") {
    return "gatewayStarting"
  }

  if (gatewayState === "restarting") {
    return "gatewayRestarting"
  }

  if (gatewayState === "stopping") {
    return "gatewayStopping"
  }

  if (gatewayState === "stopped") {
    return "gatewayStopped"
  }

  if (gatewayState === "error") {
    return "gatewayError"
  }

  if (connectionState === "connecting") {
    return "websocketConnecting"
  }

  if (connectionState === "error") {
    return "websocketError"
  }

  if (connectionState === "disconnected") {
    return "websocketDisconnected"
  }

  if (!hasDefaultModel) {
    return "noDefaultModel"
  }

  return null
}

export function ChatPage() {
  const { t } = useTranslation()
  const scrollRef = useRef<HTMLDivElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const docFileInputRef = useRef<HTMLInputElement>(null)
  const dragDepthRef = useRef(0)
  const [isAtBottom, setIsAtBottom] = useState(true)
  const [hasScrolled, setHasScrolled] = useState(false)
  const [attachments, setAttachments] = useState<ChatAttachment[]>([])
  const [isDragActive, setIsDragActive] = useState(false)
  const [assistantDetailVisibility, setAssistantDetailVisibility] = useAtom(
    assistantDetailVisibilityAtom,
  )

  const assistantDetailVisibilityOptions: Array<{
    value: AssistantDetailVisibility
    label: string
  }> = [
    { value: "none", label: t("chat.assistantDetailVisibility.none") },
    { value: "thought", label: t("chat.assistantDetailVisibility.thought") },
    {
      value: "tool_calls",
      label: t("chat.assistantDetailVisibility.toolCalls"),
    },
    { value: "all", label: t("chat.assistantDetailVisibility.all") },
  ]

  const {
    messages,
    connectionState,
    isTyping,
    activeSessionId,
    contextUsage,
    historyHasMore,
    isLoadingOlder,
    sendMessage,
    stopGeneration,
    switchSession,
    newChat,
    loadOlderMessages,
  } = usePicoChat()
  const pendingPrependRef = useRef<{
    firstIndex: number
    totalCount: number
  } | null>(null)

  const visibleMessages = useMemo(
    () =>
      visibleChatMessages(
        messages,
        assistantDetailVisibility,
        shouldShowAssistantMessage,
      ),
    [messages, assistantDetailVisibility],
  )

  const virtualizer = useVirtualizer({
    count: visibleMessages.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: (index) =>
      estimateChatRowHeight(
        visibleMessages[index] ?? {
          id: "",
          role: "assistant",
          content: "",
          timestamp: 0,
        },
      ),
    overscan: 6,
    getItemKey: (index) => visibleMessages[index]?.id ?? index,
  })

  const { state: gwState } = useGateway()
  const isGatewayRunning = gwState === "running"

  const {
    defaultModelName,
    hasAvailableModels,
    apiKeyModels,
    localModels,
    settingDefault,
    handleSetDefault,
  } = useChatModels({ isConnected: isGatewayRunning })
  const hasDefaultModel = Boolean(defaultModelName)
  const inputDisabledReason = resolveChatInputDisabledReason({
    hasDefaultModel,
    connectionState,
    gatewayState: gwState,
  })
  const canInput = inputDisabledReason === null

  const {
    sessions,
    hasMore,
    loadError,
    loadErrorMessage,
    observerRef,
    searchQuery,
    setSearchQuery,
    loadSessions,
    handleDeleteSession,
    handleRenameSession,
  } = useSessionHistory({
    activeSessionId,
    onDeletedActiveSession: newChat,
  })

  const syncScrollState = (element: HTMLDivElement) => {
    const { clientHeight, scrollHeight, scrollTop } = element
    setHasScrolled(scrollTop > 0)
    setIsAtBottom(scrollHeight - scrollTop <= clientHeight + 10)
  }

  const handleScroll = (e: React.UIEvent<HTMLDivElement>) => {
    const element = e.currentTarget
    if (
      element.scrollTop <= 80 &&
      historyHasMore &&
      !isLoadingOlder &&
      pendingPrependRef.current === null
    ) {
      pendingPrependRef.current = {
        firstIndex: virtualizer.getVirtualItems()[0]?.index ?? 0,
        totalCount: visibleMessages.length,
      }
      void loadOlderMessages().then((added) => {
        if (!added) {
          pendingPrependRef.current = null
        }
      })
    }
    syncScrollState(element)
  }

  useEffect(() => {
    pendingPrependRef.current = null
  }, [activeSessionId])

  useEffect(() => {
    const element = scrollRef.current
    if (!element) {
      return
    }
    if (pendingPrependRef.current !== null) {
      const pending = pendingPrependRef.current
      pendingPrependRef.current = null
      const added = visibleMessages.length - pending.totalCount
      if (added > 0) {
        virtualizer.scrollToIndex(pending.firstIndex + added, {
          align: "start",
        })
      }
    } else if (isAtBottom) {
      element.scrollTop = element.scrollHeight
    }
    syncScrollState(element)
  }, [messages, visibleMessages, isTyping, isAtBottom, virtualizer])

  const handleSend = (content: string) => {
    if ((!content.trim() && attachments.length === 0) || !canInput) {
      return false
    }
    if (
      sendMessage({
        content,
        attachments,
      })
    ) {
      setAttachments([])
      return true
    }
    return false
  }

  const handleStop = () => {
    if (!stopGeneration()) {
      toast.error(t("chat.stopGenerationFailed"))
    }
  }

  const handleAddImages = () => {
    if (!canInput) return
    fileInputRef.current?.click()
  }

  const handleAddFiles = () => {
    if (!canInput) return
    docFileInputRef.current?.click()
  }

  const handleDocFileSelection = async (
    event: ChangeEvent<HTMLInputElement>,
  ) => {
    const files = Array.from(event.target.files ?? [])
    event.target.value = ""
    if (!canInput || files.length === 0) {
      return
    }
    for (const file of files) {
      try {
        const uploaded = await uploadPicoFile(file, activeSessionId)
        setAttachments((prev) => [
          ...prev,
          {
            type: uploaded.type,
            url: uploaded.url,
            ref: uploaded.ref,
            filename: uploaded.filename,
            contentType: uploaded.content_type,
          },
        ])
      } catch (err) {
        toast.error(
          err instanceof Error ? err.message : t("chat.fileUploadFailed"),
        )
      }
    }
  }

  const handleForkMessage = async (messageId: string) => {
    const idx = messages.findIndex((m) => m.id === messageId)
    if (idx < 0) return
    try {
      const forked = await forkSession(activeSessionId, idx)
      toast.success(t("chat.sessionForked"))
      await switchSession(forked.id)
    } catch (err) {
      toast.error(
        err instanceof Error ? err.message : t("chat.sessionForkFailed"),
      )
    }
  }

  const handleEditResend = async (messageId: string, content: string) => {
    const idx = messages.findIndex((m) => m.id === messageId)
    if (idx < 0) return
    const edited = window.prompt(t("chat.editAndResend"), content)
    if (edited === null || !edited.trim()) return
    try {
      await truncateSession(activeSessionId, idx)
      await switchSession(activeSessionId)
      sendMessage({ content: edited.trim(), attachments: [] })
    } catch (err) {
      toast.error(
        err instanceof Error ? err.message : t("chat.editResendFailed"),
      )
    }
  }

  const handleRemoveAttachment = (index: number) => {
    setAttachments((prev) => prev.filter((_, itemIndex) => itemIndex !== index))
  }

  const appendImageFiles = async (files: readonly File[]) => {
    if (!canInput || files.length === 0) {
      return
    }

    const nextAttachments = await buildChatImageAttachments(files, t)
    if (nextAttachments.length === 0) {
      return
    }

    setAttachments((prev) => [...prev, ...nextAttachments])
  }

  const handleImageSelection = async (event: ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(event.target.files ?? [])
    event.target.value = ""

    if (files.length === 0) {
      return
    }

    await appendImageFiles(files)
  }

  const resetDragState = () => {
    dragDepthRef.current = 0
    setIsDragActive(false)
  }

  const handleComposerPaste = async (
    event: ClipboardEvent<HTMLTextAreaElement>,
  ) => {
    const files = getTransferredFiles(event.clipboardData)
    if (files.length === 0) {
      return
    }

    await appendImageFiles(files)
  }

  const handleComposerDragEnter = (event: DragEvent<HTMLDivElement>) => {
    if (!hasFileTransfer(event.dataTransfer)) {
      return
    }

    event.preventDefault()
    if (!canInput) {
      return
    }
    dragDepthRef.current += 1
    setIsDragActive(true)
  }

  const handleComposerDragLeave = (event: DragEvent<HTMLDivElement>) => {
    if (!hasFileTransfer(event.dataTransfer)) {
      return
    }

    event.preventDefault()
    if (!canInput) {
      resetDragState()
      return
    }
    dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
    if (dragDepthRef.current === 0) {
      setIsDragActive(false)
    }
  }

  const handleComposerDragOver = (event: DragEvent<HTMLDivElement>) => {
    if (!hasFileTransfer(event.dataTransfer)) {
      return
    }

    event.preventDefault()
    event.dataTransfer.dropEffect = canInput ? "copy" : "none"
  }

  const handleComposerDrop = async (event: DragEvent<HTMLDivElement>) => {
    if (!hasFileTransfer(event.dataTransfer)) {
      return
    }

    event.preventDefault()
    const files = getTransferredFiles(event.dataTransfer)
    resetDragState()

    if (!canInput || files.length === 0) {
      return
    }

    await appendImageFiles(files)
  }

  return (
    <div className="bg-background/95 flex h-full flex-col">
      <PageHeader
        title={t("navigation.chat")}
        className={`transition-shadow ${
          hasScrolled ? "shadow-xs" : "shadow-none"
        }`}
        titleExtra={
          hasAvailableModels && (
            <ModelSelector
              defaultModelName={defaultModelName}
              apiKeyModels={apiKeyModels}
              localModels={localModels}
              disabled={settingDefault}
              onValueChange={handleSetDefault}
            />
          )
        }
      >
        <div className="border-border/60 hidden items-center gap-2 rounded-lg border px-3 py-1.5 sm:flex">
          <span className="text-muted-foreground text-sm">
            {t("chat.showAssistantDetails")}
          </span>
          <Select
            value={assistantDetailVisibility}
            onValueChange={(value) =>
              setAssistantDetailVisibility(value as AssistantDetailVisibility)
            }
          >
            <SelectTrigger
              size="sm"
              aria-label={t("chat.showAssistantDetails")}
              className="text-muted-foreground hover:text-foreground focus-visible:border-input h-8 min-w-[104px] bg-transparent shadow-none focus-visible:ring-0"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent align="end">
              {assistantDetailVisibilityOptions.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <Button
          variant="secondary"
          size="sm"
          onClick={newChat}
          className="h-9 gap-2"
        >
          <IconPlus className="size-4" />
          <span className="hidden sm:inline">{t("chat.newChat")}</span>
        </Button>

        <SessionHistoryMenu
          sessions={sessions}
          activeSessionId={activeSessionId}
          hasMore={hasMore}
          loadError={loadError}
          loadErrorMessage={loadErrorMessage}
          observerRef={observerRef}
          searchQuery={searchQuery}
          onSearchChange={(q) => {
            setSearchQuery(q)
            void loadSessions(true, q)
          }}
          onOpenChange={(open) => {
            if (open) {
              void loadSessions(true)
            }
          }}
          onSwitchSession={switchSession}
          onDeleteSession={handleDeleteSession}
          onRenameSession={(id, title) => {
            void handleRenameSession(id, title)
          }}
        />
      </PageHeader>

      <div
        ref={scrollRef}
        onScroll={handleScroll}
        className="min-h-0 flex-1 [scrollbar-gutter:stable] overflow-y-auto px-4 py-6 md:px-8 lg:px-24 xl:px-48"
      >
        <div className="mx-auto flex w-full max-w-250 flex-col gap-8 pb-8">
          {messages.length === 0 && !isTyping && (
            <ChatEmptyState
              hasAvailableModels={hasAvailableModels}
              defaultModelName={defaultModelName}
              isConnected={isGatewayRunning}
            />
          )}

          {visibleMessages.length > 0 && (
            <div
              style={{
                height: `${virtualizer.getTotalSize()}px`,
                width: "100%",
                position: "relative",
              }}
            >
              {virtualizer.getVirtualItems().map((virtualRow) => {
                const msg = visibleMessages[virtualRow.index]
                if (!msg) {
                  return null
                }
                return (
                  <div
                    key={msg.id}
                    ref={virtualizer.measureElement}
                    data-index={virtualRow.index}
                    className="absolute top-0 left-0 flex w-full pb-8"
                    style={{
                      transform: `translateY(${virtualRow.start}px)`,
                    }}
                  >
                    {msg.role === "assistant" ? (
                      <AssistantMessage
                        content={msg.content}
                        attachments={msg.attachments}
                        kind={msg.kind}
                        modelName={msg.modelName}
                        toolCalls={msg.toolCalls}
                        timestamp={msg.timestamp}
                        usage={msg.usage}
                        approval={msg.approval}
                        sessionId={activeSessionId}
                        onFork={
                          msg.kind === "approval"
                            ? undefined
                            : () => void handleForkMessage(msg.id)
                        }
                      />
                    ) : (
                      <UserMessage
                        content={msg.content}
                        attachments={msg.attachments}
                        timestamp={msg.timestamp}
                        onEditResend={
                          canInput
                            ? () => void handleEditResend(msg.id, msg.content)
                            : undefined
                        }
                        onFork={() => void handleForkMessage(msg.id)}
                      />
                    )}
                  </div>
                )
              })}
            </div>
          )}

          {isTyping && <TypingIndicator />}
        </div>
      </div>

      <input
        ref={fileInputRef}
        type="file"
        accept={CHAT_IMAGE_ACCEPT}
        multiple
        className="hidden"
        onChange={handleImageSelection}
      />
      <input
        ref={docFileInputRef}
        type="file"
        multiple
        className="hidden"
        onChange={handleDocFileSelection}
      />

      <ChatComposer
        attachments={attachments}
        onAddImages={handleAddImages}
        onAddFiles={handleAddFiles}
        onPaste={handleComposerPaste}
        onDragEnter={handleComposerDragEnter}
        onDragLeave={handleComposerDragLeave}
        onDragOver={handleComposerDragOver}
        onDrop={handleComposerDrop}
        onRemoveAttachment={handleRemoveAttachment}
        onSend={handleSend}
        onStop={handleStop}
        onContextDetail={() =>
          sendMessage({ content: "/context", attachments: [] })
        }
        inputDisabledReason={inputDisabledReason}
        isTyping={isTyping}
        isDragActive={isDragActive}
        contextUsage={contextUsage}
      />
    </div>
  )
}
