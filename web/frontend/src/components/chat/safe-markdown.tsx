import type { Components } from "react-markdown"
import ReactMarkdown from "react-markdown"
import rehypeHighlight from "rehype-highlight"
import rehypeRaw from "rehype-raw"
import rehypeSanitize from "rehype-sanitize"
import remarkGfm from "remark-gfm"

import { MarkdownCodeBlock } from "@/components/chat/message-code-block"
import { isSafePicoMediaPath, toSafeHttpUrl } from "@/lib/safe-url"

const REMARK_PLUGINS = [remarkGfm]
const REHYPE_PLUGINS = [rehypeRaw, rehypeSanitize, rehypeHighlight]

const SAFE_MARKDOWN_COMPONENTS: Components = {
  pre: MarkdownCodeBlock,
  a: ({ href, children, className, title }) => {
    const safeHref = toSafeHttpUrl(href)
    if (!safeHref) {
      return (
        <span className={className} title={title}>
          {children}
        </span>
      )
    }

    return (
      <a
        href={safeHref}
        target="_blank"
        rel="noopener noreferrer"
        className={className}
        title={title}
      >
        {children}
      </a>
    )
  },
  img: ({ src, alt, className, title }) => {
    if (typeof src === "string" && isSafePicoMediaPath(src)) {
      return (
        <img src={src} alt={alt ?? ""} className={className} title={title} />
      )
    }

    if (typeof src === "string") {
      const safeHref = toSafeHttpUrl(src)
      if (safeHref) {
        return (
          <a
            href={safeHref}
            target="_blank"
            rel="noopener noreferrer"
            className={className}
            title={title}
          >
            [{alt || src}]
          </a>
        )
      }
    }

    return (
      <span className={className} title={title}>
        [{alt || "image"}]
      </span>
    )
  },
}

interface SafeMarkdownProps {
  children: string
}

export function SafeMarkdown({ children }: SafeMarkdownProps) {
  return (
    <ReactMarkdown
      remarkPlugins={REMARK_PLUGINS}
      rehypePlugins={REHYPE_PLUGINS}
      components={SAFE_MARKDOWN_COMPONENTS}
    >
      {children}
    </ReactMarkdown>
  )
}
