import {
  Children,
  Fragment,
  type ReactNode,
  cloneElement,
  createElement,
  isValidElement,
} from "react"

export interface MarkdownNode {
  type?: string
  value?: string
  tagName?: string
  properties?: Record<string, unknown>
  children?: MarkdownNode[]
}

export function toClassNameTokens(className: unknown): string[] {
  if (typeof className === "string") {
    return className.split(/\s+/).filter(Boolean)
  }

  if (Array.isArray(className)) {
    return className.filter(
      (token): token is string => typeof token === "string" && token.length > 0,
    )
  }

  return []
}

function findFirstDescendantByTagName(
  node: MarkdownNode | undefined,
  tagName: string,
): MarkdownNode | undefined {
  if (!node) {
    return undefined
  }

  if (node.tagName === tagName) {
    return node
  }

  if (!Array.isArray(node.children)) {
    return undefined
  }

  for (const child of node.children) {
    const match = findFirstDescendantByTagName(child, tagName)
    if (match) {
      return match
    }
  }

  return undefined
}

export function extractTextFromMarkdownNode(
  node: MarkdownNode | undefined,
): string {
  if (!node) {
    return ""
  }

  if (node.type === "text") {
    return typeof node.value === "string" ? node.value : ""
  }

  if (!Array.isArray(node.children)) {
    return ""
  }

  return node.children.map(extractTextFromMarkdownNode).join("")
}

export function extractCodeBlockLanguage(className: unknown): string | null {
  const languageToken = toClassNameTokens(className).find(
    (token) =>
      token.startsWith("language-") && token.length > "language-".length,
  )

  return languageToken ? languageToken.slice("language-".length) : null
}

export function stripSingleTrailingLineBreak(value: string): string {
  return value.replace(/\r?\n$/, "")
}

export function extractCodeBlockFromPreNode(node: MarkdownNode | undefined): {
  code: string
  language: string | null
} {
  const codeNode = findFirstDescendantByTagName(node, "code")

  return {
    code: stripSingleTrailingLineBreak(
      extractTextFromMarkdownNode(codeNode ?? node),
    ),
    language: extractCodeBlockLanguage(codeNode?.properties?.className),
  }
}

export function extractCodeBlockRenderState(children: ReactNode): {
  renderedContent: ReactNode
  className: string | undefined
} {
  const childNodes = Children.toArray(children)
  const codeChild = childNodes.find(
    (child) =>
      isValidElement<{ children?: ReactNode; className?: unknown }>(child) &&
      typeof child.type === "string" &&
      child.type === "code",
  )

  if (
    isValidElement<{ children?: ReactNode; className?: unknown }>(codeChild)
  ) {
    const classNameTokens = toClassNameTokens(codeChild.props.className)
    return {
      renderedContent: codeChild.props.children,
      className:
        classNameTokens.length > 0 ? classNameTokens.join(" ") : undefined,
    }
  }

  return {
    renderedContent: children,
    className: undefined,
  }
}

export function splitCodeIntoLines(code: string): string[] {
  return code.split("\n")
}

function appendTokenToLines(
  lines: ReactNode[][],
  text: string,
  className: string | null,
  keyCounter: { value: number },
): void {
  const parts = text.split("\n")
  for (let idx = 0; idx < parts.length; idx++) {
    if (idx > 0) {
      lines.push([])
    }
    const part = parts[idx]
    if (part.length === 0) {
      continue
    }
    const currentLine = lines[lines.length - 1]
    if (className) {
      keyCounter.value += 1
      currentLine.push(
        createElement(
          "span",
          { key: `tok-${keyCounter.value}`, className },
          part,
        ),
      )
    } else {
      currentLine.push(part)
    }
  }
}

export function tokenizeJsonToLines(code: string): ReactNode[][] {
  const lines: ReactNode[][] = [[]]
  const keyCounter = { value: 0 }
  const len = code.length
  let i = 0

  while (i < len) {
    const ch = code[i]

    if (ch === '"') {
      const start = i
      i += 1
      while (i < len) {
        const cur = code[i]
        if (cur === "\\") {
          i += i + 1 < len ? 2 : 1
          continue
        }
        if (cur === '"') {
          i += 1
          break
        }
        i += 1
      }
      const token = code.slice(start, i)
      let lookahead = i
      while (
        lookahead < len &&
        (code[lookahead] === " " ||
          code[lookahead] === "\t" ||
          code[lookahead] === "\r" ||
          code[lookahead] === "\n")
      ) {
        lookahead += 1
      }
      const className = code[lookahead] === ":" ? "hljs-attr" : "hljs-string"
      appendTokenToLines(lines, token, className, keyCounter)
      continue
    }

    if (ch === "-" || (ch >= "0" && ch <= "9")) {
      const numMatch = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/.exec(
        code.slice(i),
      )
      if (numMatch) {
        appendTokenToLines(lines, numMatch[0], "hljs-number", keyCounter)
        i += numMatch[0].length
        continue
      }
    }

    if (ch === "t" || ch === "f" || ch === "n") {
      const litMatch = /^(?:true|false|null)(?![A-Za-z0-9_])/.exec(
        code.slice(i),
      )
      if (litMatch) {
        appendTokenToLines(lines, litMatch[0], "hljs-literal", keyCounter)
        i += litMatch[0].length
        continue
      }
    }

    if (ch === "\n") {
      lines.push([])
      i += 1
      continue
    }

    const start = i
    i += 1
    while (
      i < len &&
      code[i] !== '"' &&
      code[i] !== "\n" &&
      code[i] !== "-" &&
      !(code[i] >= "0" && code[i] <= "9") &&
      code[i] !== "t" &&
      code[i] !== "f" &&
      code[i] !== "n"
    ) {
      i += 1
    }
    appendTokenToLines(lines, code.slice(start, i), null, keyCounter)
  }

  return lines
}

export function trimTrailingEmptyStringLine(lines: string[]): string[] {
  if (lines.length > 1 && lines[lines.length - 1] === "") {
    return lines.slice(0, -1)
  }

  return lines
}

function isEmptyRenderedCodeNode(node: ReactNode): boolean {
  if (node === null || node === undefined || typeof node === "boolean") {
    return true
  }

  if (typeof node === "string" || typeof node === "number") {
    return String(node).length === 0
  }

  if (Array.isArray(node)) {
    return node.every(isEmptyRenderedCodeNode)
  }

  if (!isValidElement<{ children?: ReactNode }>(node)) {
    return false
  }

  return Children.toArray(node.props.children).every(isEmptyRenderedCodeNode)
}

export function trimTrailingEmptyRenderedCodeLine(
  lines: ReactNode[][],
): ReactNode[][] {
  if (
    lines.length > 1 &&
    lines[lines.length - 1].every(isEmptyRenderedCodeNode)
  ) {
    return lines.slice(0, -1)
  }

  return lines
}

function mergeReactLineGroups(
  currentLines: ReactNode[][],
  nextLines: ReactNode[][],
): ReactNode[][] {
  if (nextLines.length === 0) {
    return currentLines
  }

  const mergedLines = currentLines.map((line) => [...line])
  mergedLines[mergedLines.length - 1].push(...nextLines[0])

  for (const line of nextLines.slice(1)) {
    mergedLines.push([...line])
  }

  return mergedLines
}

function splitTextNodeIntoLines(value: string | number): ReactNode[][] {
  return String(value)
    .split("\n")
    .map((line) => (line.length > 0 ? [line] : []))
}

function splitReactNodeIntoLines(node: ReactNode): ReactNode[][] {
  if (node === null || node === undefined || typeof node === "boolean") {
    return [[]]
  }

  if (typeof node === "string" || typeof node === "number") {
    return splitTextNodeIntoLines(node)
  }

  if (Array.isArray(node)) {
    return splitRenderedCodeContentIntoLines(node)
  }

  if (!isValidElement<{ children?: ReactNode }>(node)) {
    return [[node]]
  }

  if (node.type === Fragment) {
    return splitRenderedCodeContentIntoLines(
      Children.toArray(node.props.children),
    )
  }

  if (typeof node.type === "string" && node.type === "br") {
    return [[], []]
  }

  const childLines = splitRenderedCodeContentIntoLines(
    Children.toArray(node.props.children),
  )

  return childLines.map((lineChildren, lineIndex) => [
    cloneElement(
      node,
      {
        key: `${node.key ?? "code-line"}-${lineIndex}`,
      },
      ...lineChildren,
    ),
  ])
}

export function splitRenderedCodeContentIntoLines(
  content: ReactNode,
): ReactNode[][] {
  const contentNodes = Array.isArray(content) ? content : [content]
  let lines: ReactNode[][] = [[]]

  for (const node of contentNodes) {
    lines = mergeReactLineGroups(lines, splitReactNodeIntoLines(node))
  }

  return lines
}
