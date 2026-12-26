import {
  IconCheck,
  IconCopy,
  IconEdit,
  IconFileText,
  IconGitFork,
} from "@tabler/icons-react"
import { memo } from "react"
import { useTranslation } from "react-i18next"

import { Button } from "@/components/ui/button"
import { useCopyToClipboard } from "@/hooks/use-copy-to-clipboard"
import { formatMessageTime } from "@/hooks/use-pico-chat"
import { cn } from "@/lib/utils"
import type { ChatAttachment } from "@/store/chat"

interface UserMessageProps {
  content: string
  attachments?: ChatAttachment[]
  timestamp?: string | number
  onEditResend?: () => void
  onFork?: () => void
}

export const UserMessage = memo(function UserMessage({
  content,
  attachments = [],
  timestamp = "",
  onEditResend,
  onFork,
}: UserMessageProps) {
  const { t } = useTranslation()
  const { copy, isCopied } = useCopyToClipboard()
  const hasText = content.trim().length > 0
  const isCommand = content.trim().startsWith("/")
  const imageAttachments = attachments.filter(
    (attachment) => attachment.type === "image",
  )
  const fileAttachments = attachments.filter(
    (attachment) => attachment.type !== "image",
  )
  const copyMessageLabel = isCopied
    ? t("chat.copiedLabel")
    : t("chat.copyMessage")
  const formattedTimestamp =
    timestamp !== "" ? formatMessageTime(timestamp) : ""

  return (
    <div className="group flex w-full flex-col items-end gap-1.5">
      {imageAttachments.length > 0 && (
        <div className="flex max-w-[70%] flex-wrap justify-end gap-2">
          {imageAttachments.map((attachment, index) => (
            <img
              key={`${attachment.url}-${index}`}
              src={attachment.url}
              alt={attachment.filename || t("chat.uploadedImage")}
              className="max-h-72 max-w-full object-cover"
            />
          ))}
        </div>
      )}

      {fileAttachments.length > 0 && (
        <div className="flex max-w-[70%] flex-wrap justify-end gap-2">
          {fileAttachments.map((attachment, index) => (
            <div
              key={`${attachment.url || attachment.ref}-${index}`}
              className="border-border/60 bg-card flex items-center gap-2 rounded-lg border px-3 py-1.5 text-xs"
            >
              <IconFileText className="text-primary size-4 shrink-0" />
              <span className="max-w-[200px] truncate">
                {attachment.filename || t("chat.fileLabel")}
              </span>
            </div>
          ))}
        </div>
      )}

      {hasText && (
        <div className="relative max-w-[70%]">
          <div
            className={cn(
              "wrap-break-word whitespace-pre-wrap",
              isCommand
                ? "rounded-xl border border-zinc-200 bg-transparent px-4 py-3 font-mono text-[14px] text-zinc-800 dark:border-zinc-800/60 dark:bg-[#121212] dark:text-zinc-200 dark:shadow-sm"
                : "bg-accent text-accent-foreground rounded-2xl rounded-tr-sm px-5 py-3 text-[15px] leading-relaxed shadow-sm",
            )}
          >
            {isCommand ? (
              <div className="flex items-start gap-2.5">
                <span className="font-bold text-emerald-600 select-none dark:text-emerald-400">
                  ❯
                </span>
                <span className="mt-[1px]">{content}</span>
              </div>
            ) : (
              content
            )}
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className={cn(
              "bg-background/75 hover:bg-background absolute top-2 right-2 h-7 w-7 opacity-0 shadow-xs transition-opacity group-hover:opacity-100",
              isCommand
                ? "text-zinc-700 dark:text-zinc-200"
                : "text-accent-foreground",
            )}
            onClick={() => void copy(content)}
            aria-label={copyMessageLabel}
            title={copyMessageLabel}
          >
            {isCopied ? (
              <IconCheck className="h-4 w-4 text-green-500" />
            ) : (
              <IconCopy className="h-4 w-4" />
            )}
          </Button>
        </div>
      )}

      <div className="flex items-center gap-1.5 px-1">
        {(onEditResend || onFork) && (
          <div className="flex items-center gap-1 opacity-0 transition-opacity group-hover:opacity-100">
            {onEditResend && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                onClick={onEditResend}
                aria-label={t("chat.editAndResend")}
                title={t("chat.editAndResend")}
              >
                <IconEdit className="size-3.5" />
              </Button>
            )}
            {onFork && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                onClick={onFork}
                aria-label={t("chat.forkFromHere")}
                title={t("chat.forkFromHere")}
              >
                <IconGitFork className="size-3.5" />
              </Button>
            )}
          </div>
        )}
        {formattedTimestamp && (
          <span className="text-[12px] text-zinc-400">
            {formattedTimestamp}
          </span>
        )}
      </div>
    </div>
  )
})
