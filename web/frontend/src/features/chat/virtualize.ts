import type { AssistantDetailVisibility, ChatMessage } from "@/store/chat"

/**
 * Filter messages that should be rendered for the current assistant detail
 * visibility. Filtering before virtualization keeps index mapping consistent
 * between the virtualizer and rendered rows.
 */
export function visibleChatMessages(
  messages: ChatMessage[],
  visibility: AssistantDetailVisibility,
  shouldShow: (
    visibility: AssistantDetailVisibility,
    kind: ChatMessage["kind"],
  ) => boolean,
): ChatMessage[] {
  if (messages.length === 0) {
    return []
  }
  const visible: ChatMessage[] = []
  for (const message of messages) {
    if (shouldShow(visibility, message.kind)) {
      visible.push(message)
    }
  }
  return visible
}

/**
 * Rough initial row height estimate used before ResizeObserver measurement.
 * Keeps the first paint stable; actual heights are measured by the virtualizer.
 */
export function estimateChatRowHeight(message: ChatMessage): number {
  const contentLength = message.content?.length ?? 0
  const hasAttachments = (message.attachments?.length ?? 0) > 0
  const hasToolCalls = (message.toolCalls?.length ?? 0) > 0
  const baseHeight = message.role === "assistant" ? 96 : 56
  let height = baseHeight + Math.ceil(contentLength / 80) * 22
  if (hasAttachments) {
    height += 120
  }
  if (hasToolCalls) {
    height += 72
  }
  return Math.max(48, height)
}
