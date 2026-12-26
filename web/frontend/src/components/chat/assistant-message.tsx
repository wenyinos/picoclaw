import {
  IconBrain,
  IconCheck,
  IconChevronDown,
  IconCopy,
  IconDownload,
  IconFileText,
  IconGitFork,
  IconTool,
} from "@tabler/icons-react"
import { memo, useDeferredValue, useState } from "react"
import { useTranslation } from "react-i18next"

import { ApprovalCard } from "@/components/chat/approval-card"
import { MessageCodeBlock } from "@/components/chat/message-code-block"
import { SafeMarkdown } from "@/components/chat/safe-markdown"
import { Button } from "@/components/ui/button"
import { useCopyToClipboard } from "@/hooks/use-copy-to-clipboard"
import { formatMessageTime } from "@/hooks/use-pico-chat"
import { toSafeAttachmentUrl } from "@/lib/safe-url"
import { cn } from "@/lib/utils"
import {
  type AssistantMessageKind,
  type ChatApprovalState,
  type ChatAttachment,
  type ChatToolCall,
  type ChatTurnUsage,
} from "@/store/chat"

interface AssistantMessageProps {
  content: string
  attachments?: ChatAttachment[]
  kind?: AssistantMessageKind
  modelName?: string
  toolCalls?: ChatToolCall[]
  timestamp?: string | number
  usage?: ChatTurnUsage
  approval?: ChatApprovalState
  sessionId?: string
  onFork?: () => void
}

// Props are referentially stable for untouched messages, so an explicit
// comparator avoids re-parsing Markdown for the whole history on every frame.
function assistantMessagePropsEqual(
  prev: AssistantMessageProps,
  next: AssistantMessageProps,
): boolean {
  return (
    prev.content === next.content &&
    prev.attachments === next.attachments &&
    prev.kind === next.kind &&
    prev.modelName === next.modelName &&
    prev.toolCalls === next.toolCalls &&
    prev.timestamp === next.timestamp &&
    prev.usage === next.usage &&
    prev.approval === next.approval &&
    prev.sessionId === next.sessionId &&
    prev.onFork === next.onFork
  )
}

export const AssistantMessage = memo(function AssistantMessage({
  content,
  attachments = [],
  kind = "normal",
  modelName,
  toolCalls = [],
  timestamp = "",
  usage,
  approval,
  sessionId = "",
  onFork,
}: AssistantMessageProps) {
  const { t } = useTranslation()
  const { copy, isCopied } = useCopyToClipboard()
  const isApproval = kind === "approval" && approval !== undefined
  const isThought = kind === "thought"
  const isToolCalls = kind === "tool_calls"
  const isCollapsedBlock = isThought || isToolCalls
  const hasText = content.trim().length > 0
  // Keep streaming Markdown from blocking input; thought blocks stay plain
  // text so long reasoning does not re-parse Markdown on every frame.
  const deferredContent = useDeferredValue(content)
  const hasToolCalls = toolCalls.length > 0
  const imageAttachments = attachments.filter(
    (attachment) => attachment.type === "image",
  )
  const fileAttachments = attachments.filter(
    (attachment) => attachment.type !== "image",
  )
  const [isExpanded, setIsExpanded] = useState(true)
  const formattedTimestamp =
    timestamp !== "" ? formatMessageTime(timestamp) : ""
  const collapsedLabel = isThought
    ? t("chat.reasoningLabel")
    : t("chat.toolCallsLabel")
  const copyMessageLabel = isCopied
    ? t("chat.copiedLabel")
    : t("chat.copyMessage")
  const trimmedModelName = modelName?.trim() ?? ""

  if (isApproval && approval) {
    return (
      <div className="group flex w-full flex-col gap-1.5">
        <div className="text-muted-foreground/60 flex items-center gap-2 px-1 text-xs opacity-70">
          <span>PicoClaw</span>
          {formattedTimestamp && (
            <>
              <span className="opacity-50">•</span>
              <span>{formattedTimestamp}</span>
            </>
          )}
        </div>
        <ApprovalCard approval={approval} sessionId={sessionId} />
      </div>
    )
  }

  return (
    <div className="group flex w-full flex-col gap-1.5">
      {!isCollapsedBlock && (
        <div className="text-muted-foreground/60 flex items-center justify-between gap-2 px-1 text-xs opacity-70">
          <div className="flex flex-wrap items-center gap-2">
            <span>PicoClaw</span>
            {trimmedModelName && (
              <>
                <span className="opacity-50">•</span>
                <span>{trimmedModelName}</span>
              </>
            )}
            {formattedTimestamp && (
              <>
                <span className="opacity-50">•</span>
                <span>{formattedTimestamp}</span>
              </>
            )}
            {usage && (
              <>
                <span className="opacity-50">•</span>
                <span
                  className="font-mono text-[11px]"
                  title={t("chat.tokenUsageTooltip", {
                    input: usage.input_tokens,
                    output: usage.output_tokens,
                    total: usage.total_tokens,
                  })}
                >
                  {t("chat.tokenUsageShort", {
                    input: usage.input_tokens,
                    output: usage.output_tokens,
                  })}
                </span>
              </>
            )}
          </div>
          {onFork && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-6 w-6 opacity-0 transition-opacity group-hover:opacity-100"
              onClick={onFork}
              aria-label={t("chat.forkFromHere")}
              title={t("chat.forkFromHere")}
            >
              <IconGitFork className="size-3.5" />
            </Button>
          )}
        </div>
      )}

      {(hasText || isCollapsedBlock || hasToolCalls) && (
        <div
          className={cn(
            "relative overflow-hidden rounded-xl border",
            isCollapsedBlock
              ? "border-border/30 bg-muted/20 text-muted-foreground dark:border-border/20 dark:bg-muted/10"
              : "bg-card text-card-foreground border-border/60",
          )}
        >
          {isCollapsedBlock && (
            <div
              className="text-muted-foreground/60 hover:text-muted-foreground/80 flex cursor-pointer items-center justify-between px-3 py-2 text-[12px] font-medium transition-colors select-none"
              onClick={() => setIsExpanded(!isExpanded)}
            >
              <div className="flex items-center gap-1.5">
                {isThought ? (
                  <IconBrain className="size-3.5" />
                ) : (
                  <IconTool className="size-3.5" />
                )}
                <span>{collapsedLabel}</span>
                {trimmedModelName && (
                  <span className="text-muted-foreground/45">
                    {trimmedModelName}
                  </span>
                )}
              </div>
              <div className="flex items-center gap-2">
                {formattedTimestamp && (
                  <span className="opacity-50">{formattedTimestamp}</span>
                )}
                <IconChevronDown
                  className={cn(
                    "size-3.5 opacity-0 transition-all duration-200 group-hover:opacity-100",
                    isExpanded ? "rotate-180" : "",
                  )}
                />
              </div>
            </div>
          )}
          {(!isCollapsedBlock || isExpanded) && isToolCalls && hasToolCalls && (
            <div className="space-y-3 px-3 pt-0 pb-3">
              {toolCalls.map((toolCall, index) => {
                const explanation =
                  toolCall.extraContent?.toolFeedbackExplanation?.trim() ?? ""
                const toolName = toolCall.function?.name?.trim() ?? ""
                const toolArguments = toolCall.function?.arguments?.trim() ?? ""
                const hasFunctionSummary = toolName || toolArguments

                if (!explanation && !hasFunctionSummary) {
                  return null
                }

                return (
                  <div
                    key={toolCall.id ?? `${toolName}-${index}`}
                    className={cn(
                      "space-y-3",
                      index > 0 && "border-border/20 border-t pt-3",
                    )}
                  >
                    {explanation && (
                      <div className="space-y-1.5">
                        <div className="text-muted-foreground/55 text-[11px] font-medium tracking-wide uppercase">
                          {t("chat.toolCallExplanationLabel")}
                        </div>
                        <div className="prose dark:prose-invert prose-p:my-1.5 prose-p:whitespace-pre-wrap max-w-none text-[13px] leading-relaxed [overflow-wrap:anywhere] break-words opacity-75">
                          <SafeMarkdown>{explanation}</SafeMarkdown>
                        </div>
                      </div>
                    )}

                    {hasFunctionSummary && (
                      <div
                        className={cn(
                          "space-y-1.5",
                          explanation && "border-border/20 border-t pt-3",
                        )}
                      >
                        <div className="text-muted-foreground/55 text-[11px] font-medium tracking-wide uppercase">
                          {t("chat.toolCallFunctionLabel")}
                        </div>
                        <div className="bg-background/55 border-border/25 space-y-2 rounded-lg border px-3 py-2.5">
                          {toolName && !toolArguments && (
                            <div className="text-foreground/75 font-mono text-[12px] font-semibold">
                              {toolName}
                            </div>
                          )}
                          {toolArguments && (
                            <MessageCodeBlock
                              code={toolArguments}
                              language="json"
                              label={
                                toolName || t("chat.toolCallArgumentsLabel")
                              }
                              className="my-0 shadow-none"
                              bodyClassName="px-3 py-2 text-[12px] leading-relaxed"
                            />
                          )}
                        </div>
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          )}
          {(!isCollapsedBlock || isExpanded) && !isToolCalls && hasText && (
            <div
              className={cn(
                "prose dark:prose-invert prose-pre:my-2 prose-pre:overflow-x-auto prose-pre:rounded-lg prose-pre:border prose-pre:bg-zinc-100 prose-pre:p-0 prose-pre:text-zinc-900 dark:prose-pre:bg-zinc-950 dark:prose-pre:text-zinc-100 max-w-none [overflow-wrap:anywhere] break-words",
                isThought
                  ? "prose-p:my-1.5 prose-p:whitespace-pre-wrap px-3 pt-0 pb-3 text-[13px] leading-relaxed opacity-70"
                  : "prose-p:my-2 prose-p:whitespace-pre-wrap p-4 text-[15px] leading-relaxed",
              )}
            >
              {isThought ? (
                <div className="whitespace-pre-wrap">{content}</div>
              ) : (
                <SafeMarkdown>{deferredContent}</SafeMarkdown>
              )}
            </div>
          )}

          {!isCollapsedBlock && hasText && (
            <Button
              variant="ghost"
              size="icon"
              className={cn(
                "bg-background/50 hover:bg-background/80 absolute top-2 right-2 h-7 w-7 opacity-0 transition-opacity group-hover:opacity-100",
              )}
              onClick={() => void copy(content)}
              aria-label={copyMessageLabel}
              title={copyMessageLabel}
            >
              {isCopied ? (
                <IconCheck className="h-4 w-4 text-green-500" />
              ) : (
                <IconCopy className="text-muted-foreground h-4 w-4" />
              )}
            </Button>
          )}
        </div>
      )}

      {imageAttachments.length > 0 && (
        <div className="mt-1 flex flex-wrap gap-2">
          {imageAttachments.map((attachment, index) => {
            const safeUrl = toSafeAttachmentUrl(attachment.url)
            if (!safeUrl) {
              return (
                <div
                  key={`${attachment.url}-${index}`}
                  className="border-border/50 bg-muted/30 text-muted-foreground rounded-xl border px-3 py-2 text-xs"
                >
                  {attachment.filename || t("chat.blockedImageAttachment")}
                </div>
              )
            }
            return (
              <a
                key={`${attachment.url}-${index}`}
                href={safeUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="group/img border-border/50 bg-muted/30 hover:border-border/80 relative overflow-hidden rounded-xl border shadow-sm transition-colors"
              >
                <img
                  src={safeUrl}
                  alt={attachment.filename || t("chat.uploadedImage")}
                  className="max-h-80 max-w-[280px] object-contain transition-transform duration-300 group-hover/img:scale-[1.02]"
                />
                <div className="absolute inset-0 bg-black/0 transition-colors group-hover/img:bg-black/10 dark:group-hover/img:bg-black/20" />
              </a>
            )
          })}
        </div>
      )}

      {fileAttachments.length > 0 && (
        <div className="mt-1 flex flex-wrap gap-3">
          {fileAttachments.map((attachment, index) => {
            const safeUrl = toSafeAttachmentUrl(attachment.url)
            const fileCardContent = (
              <>
                <div className="text-primary ring-primary/10 dark:bg-primary/10 dark:text-primary dark:ring-primary/30 flex h-10 w-10 shrink-0 items-center justify-center rounded-lg ring-1">
                  <IconFileText className="h-5 w-5" />
                </div>
                <div className="flex min-w-0 flex-1 flex-col pr-1">
                  <span className="text-foreground/90 group-hover/file:text-primary truncate text-[14px] leading-tight font-medium transition-colors">
                    {attachment.filename || t("chat.downloadFile")}
                  </span>
                  <span className="text-muted-foreground/70 mt-1 text-[12px] font-medium">
                    {attachment.filename?.split(".").pop()?.toUpperCase() ||
                      t("chat.fileLabel")}
                  </span>
                </div>
                <div className="bg-muted/60 text-muted-foreground/50 dark:bg-muted/20 group-hover/file:bg-primary group-hover/file:text-primary-foreground dark:group-hover/file:bg-primary flex h-8 w-8 shrink-0 items-center justify-center rounded-full transition-all duration-300 group-hover/file:shadow-sm">
                  <IconDownload className="h-4 w-4 transition-transform duration-300 group-hover/file:-translate-y-[1px]" />
                </div>
              </>
            )
            if (!safeUrl) {
              return (
                <div
                  key={`${attachment.url}-${index}`}
                  className="border-border/60 bg-card flex w-fit max-w-sm min-w-[220px] items-center gap-3.5 rounded-xl border px-4 py-3 opacity-60"
                >
                  {fileCardContent}
                </div>
              )
            }
            return (
              <a
                key={`${attachment.url}-${index}`}
                href={safeUrl}
                target="_blank"
                rel="noopener noreferrer"
                download={attachment.filename}
                className="group/file border-border/60 bg-card hover:border-primary/30 dark:hover:border-primary/40 flex w-fit max-w-sm min-w-[220px] items-center gap-3.5 rounded-xl border px-4 py-3 transition-all duration-300 hover:-translate-y-0.5 hover:shadow-sm"
              >
                {fileCardContent}
              </a>
            )
          })}
        </div>
      )}
    </div>
  )
}, assistantMessagePropsEqual)
