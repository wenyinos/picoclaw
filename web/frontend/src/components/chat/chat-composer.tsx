import {
  IconArrowUp,
  IconFileText,
  IconPaperclip,
  IconPhotoPlus,
  IconPlayerStop,
  IconX,
} from "@tabler/icons-react"
import {
  type ClipboardEvent as ReactClipboardEvent,
  type DragEvent as ReactDragEvent,
  type KeyboardEvent as ReactKeyboardEvent,
  useRef,
  useState,
} from "react"
import { useTranslation } from "react-i18next"
import TextareaAutosize from "react-textarea-autosize"

import { ContextUsageRing } from "@/components/chat/context-usage-ring"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import type { ChatAttachment, ContextUsage } from "@/store/chat"

export type ChatInputDisabledReason =
  | "gatewayUnknown"
  | "gatewayStarting"
  | "gatewayRestarting"
  | "gatewayStopping"
  | "gatewayStopped"
  | "gatewayError"
  | "websocketConnecting"
  | "websocketDisconnected"
  | "websocketError"
  | "noDefaultModel"

interface ChatComposerProps {
  attachments: ChatAttachment[]
  onAddImages: () => void
  onAddFiles?: () => void
  onPaste: (event: ReactClipboardEvent<HTMLTextAreaElement>) => void
  onDragEnter: (event: ReactDragEvent<HTMLDivElement>) => void
  onDragLeave: (event: ReactDragEvent<HTMLDivElement>) => void
  onDragOver: (event: ReactDragEvent<HTMLDivElement>) => void
  onDrop: (event: ReactDragEvent<HTMLDivElement>) => void
  onRemoveAttachment: (index: number) => void
  onSend: (content: string) => boolean
  onStop: () => void
  onContextDetail?: () => boolean
  inputDisabledReason: ChatInputDisabledReason | null
  isTyping: boolean
  isDragActive: boolean
  contextUsage?: ContextUsage
}

export function ChatComposer({
  attachments,
  onAddImages,
  onAddFiles,
  onPaste,
  onDragEnter,
  onDragLeave,
  onDragOver,
  onDrop,
  onRemoveAttachment,
  onSend,
  onStop,
  onContextDetail,
  inputDisabledReason,
  isTyping,
  isDragActive,
  contextUsage,
}: ChatComposerProps) {
  const { t } = useTranslation()
  const [input, setInput] = useState("")
  const canInput = inputDisabledReason === null
  const composingRef = useRef(false)
  const hasInput = input.trim().length > 0
  const canSend = canInput && (hasInput || attachments.length > 0)
  const disabledMessage =
    inputDisabledReason === null
      ? null
      : t(`chat.disabledPlaceholder.${inputDisabledReason}`)
  const placeholder = disabledMessage ?? t("chat.placeholder")

  const handleSend = () => {
    if (!canSend) {
      return
    }
    if (onSend(input)) {
      setInput("")
    }
  }

  const handleContextDetail = onContextDetail
    ? () => {
        if (onContextDetail()) {
          setInput("")
        }
      }
    : undefined

  const handleKeyDown = (e: ReactKeyboardEvent<HTMLTextAreaElement>) => {
    const nativeEvent = e.nativeEvent as Event & {
      isComposing?: boolean
      keyCode?: number
    }
    if (
      composingRef.current ||
      nativeEvent.isComposing ||
      nativeEvent.keyCode === 229
    ) {
      return
    }
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault()
      handleSend()
    }
  }

  return (
    <div className="before:bg-background pointer-events-none relative z-10 -mt-[24px] shrink-0 [scrollbar-gutter:stable] overflow-y-auto px-4 pb-[calc(1rem+env(safe-area-inset-bottom))] before:pointer-events-none before:absolute before:inset-x-0 before:top-[24px] before:bottom-0 before:content-[''] md:px-8 md:pb-8 lg:px-24 xl:px-48">
      <div className="pointer-events-auto mx-auto flex max-w-[1000px] flex-col items-end">
        <div
          className={cn(
            "bg-card border-border/60 relative flex w-full flex-col rounded-2xl border p-3 shadow-sm transition-colors",
            isDragActive && "border-primary/70 bg-primary/5",
          )}
          onDragEnter={onDragEnter}
          onDragLeave={onDragLeave}
          onDragOver={onDragOver}
          onDrop={onDrop}
        >
          {isDragActive && (
            <div className="border-primary/70 bg-primary/10 pointer-events-none absolute inset-0 z-10 flex items-center justify-center rounded-2xl border-2 border-dashed">
              <div className="bg-background/95 text-foreground rounded-full px-4 py-2 text-sm font-medium shadow-sm">
                {t("chat.dropImagesActive")}
              </div>
            </div>
          )}

          {attachments.length > 0 && (
            <div className="mb-3 flex flex-wrap gap-2 px-2">
              {attachments.map((attachment, index) =>
                attachment.type === "image" ? (
                  <div
                    key={`${attachment.url}-${index}`}
                    className="bg-background relative h-20 w-20 overflow-hidden rounded-xl border"
                  >
                    <img
                      src={attachment.url}
                      alt={attachment.filename || t("chat.uploadedImage")}
                      className="h-full w-full object-cover"
                    />
                    <button
                      type="button"
                      onClick={() => onRemoveAttachment(index)}
                      className="bg-background/85 text-foreground hover:bg-muted absolute top-1 right-1 inline-flex h-6 w-6 items-center justify-center rounded-full border shadow-sm transition"
                      aria-label={t("chat.removeImage")}
                      title={t("chat.removeImage")}
                    >
                      <IconX className="h-3.5 w-3.5" />
                    </button>
                  </div>
                ) : (
                  <div
                    key={`${attachment.url || attachment.ref}-${index}`}
                    className="bg-background relative flex h-12 max-w-[240px] items-center gap-2 rounded-xl border px-3 pr-8 text-xs"
                  >
                    <IconFileText className="text-primary size-4 shrink-0" />
                    <span className="truncate">
                      {attachment.filename || t("chat.fileLabel")}
                    </span>
                    <button
                      type="button"
                      onClick={() => onRemoveAttachment(index)}
                      className="bg-background/85 text-foreground hover:bg-muted absolute top-1/2 right-1.5 inline-flex h-5 w-5 -translate-y-1/2 items-center justify-center rounded-full border shadow-sm transition"
                      aria-label={t("chat.removeFile")}
                      title={t("chat.removeFile")}
                    >
                      <IconX className="h-3 w-3" />
                    </button>
                  </div>
                ),
              )}
            </div>
          )}

          <TextareaAutosize
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onCompositionStart={() => {
              composingRef.current = true
            }}
            onCompositionEnd={() => {
              composingRef.current = false
            }}
            onPaste={onPaste}
            onKeyDown={handleKeyDown}
            placeholder={placeholder}
            disabled={!canInput}
            title={disabledMessage || undefined}
            className={cn(
              "placeholder:text-muted-foreground/50 max-h-[200px] min-h-[64px] resize-none border-0 bg-transparent px-2 py-1 text-[15px] shadow-none transition-colors focus-visible:ring-0 focus-visible:outline-none dark:bg-transparent",
              !canInput && "cursor-not-allowed",
            )}
            minRows={1}
            maxRows={8}
          />

          <div className="mt-2 flex items-center justify-between px-1">
            <div className="flex items-center gap-1">
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="text-muted-foreground hover:text-foreground h-8 w-8 rounded-full"
                onClick={onAddImages}
                disabled={!canInput}
                aria-label={t("chat.attachImage")}
                title={t("chat.attachImage")}
              >
                <IconPhotoPlus className="size-4" />
              </Button>
              {onAddFiles && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="text-muted-foreground hover:text-foreground h-8 w-8 rounded-full"
                  onClick={onAddFiles}
                  disabled={!canInput}
                  aria-label={t("chat.attachFile")}
                  title={t("chat.attachFile")}
                >
                  <IconPaperclip className="size-4" />
                </Button>
              )}
            </div>

            <div className="flex items-center gap-1.5">
              {isTyping && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="text-muted-foreground hover:text-destructive h-8 w-8 rounded-full"
                  onClick={onStop}
                  aria-label={t("chat.stopGeneration")}
                  title={t("chat.stopGeneration")}
                >
                  <IconPlayerStop className="size-4" />
                </Button>
              )}
              {contextUsage && (
                <ContextUsageRing
                  usage={contextUsage}
                  onDetailClick={handleContextDetail}
                />
              )}
              {canInput ? (
                <span tabIndex={!canSend ? 0 : undefined}>
                  <Button
                    type="button"
                    size="icon"
                    className="bg-primary text-primary-foreground hover:bg-primary/90 size-8 rounded-full transition-transform active:scale-95"
                    onClick={handleSend}
                    disabled={!canSend}
                    aria-label={t("chat.sendMessage")}
                  >
                    <IconArrowUp className="size-4" />
                  </Button>
                </span>
              ) : null}
            </div>
          </div>
        </div>

        <div
          aria-hidden={!hasInput}
          className={cn(
            "border-border/50 bg-muted/55 text-muted-foreground dark:bg-muted/45 mt-2 inline-flex items-center rounded-md border px-3 py-1 text-[11px] shadow-sm transition-all duration-200",
            hasInput
              ? "translate-y-0 opacity-100"
              : "pointer-events-none -translate-y-1 opacity-0",
          )}
        >
          {t("chat.composeHint")}
        </div>
      </div>
    </div>
  )
}
