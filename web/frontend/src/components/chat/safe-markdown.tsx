import type { LanguageFn } from "highlight.js"
import bash from "highlight.js/lib/languages/bash"
import c from "highlight.js/lib/languages/c"
import cpp from "highlight.js/lib/languages/cpp"
import css from "highlight.js/lib/languages/css"
import diff from "highlight.js/lib/languages/diff"
import dockerfile from "highlight.js/lib/languages/dockerfile"
import go from "highlight.js/lib/languages/go"
import ini from "highlight.js/lib/languages/ini"
import java from "highlight.js/lib/languages/java"
import javascript from "highlight.js/lib/languages/javascript"
import json from "highlight.js/lib/languages/json"
import markdown from "highlight.js/lib/languages/markdown"
import python from "highlight.js/lib/languages/python"
import rust from "highlight.js/lib/languages/rust"
import shell from "highlight.js/lib/languages/shell"
import sql from "highlight.js/lib/languages/sql"
import typescript from "highlight.js/lib/languages/typescript"
import xml from "highlight.js/lib/languages/xml"
import yaml from "highlight.js/lib/languages/yaml"
import type {
  Components,
  Options as ReactMarkdownOptions,
} from "react-markdown"
import ReactMarkdown from "react-markdown"
import rehypeHighlight from "rehype-highlight"
import rehypeRaw from "rehype-raw"
import rehypeSanitize from "rehype-sanitize"
import remarkGfm from "remark-gfm"

import { MarkdownCodeBlock } from "@/components/chat/message-code-block"
import { isSafePicoMediaPath, toSafeHttpUrl } from "@/lib/safe-url"

const HIGHLIGHT_LANGUAGES: Readonly<Record<string, LanguageFn>> = {
  bash,
  c,
  cpp,
  css,
  diff,
  dockerfile,
  go,
  ini,
  java,
  javascript,
  json,
  markdown,
  python,
  rust,
  shell,
  sql,
  typescript,
  xml,
  yaml,
}

const REMARK_PLUGINS = [remarkGfm]
const REHYPE_PLUGINS: NonNullable<ReactMarkdownOptions["rehypePlugins"]> = [
  rehypeRaw,
  rehypeSanitize,
  [rehypeHighlight, { languages: HIGHLIGHT_LANGUAGES }],
]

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
