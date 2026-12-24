import assert from "node:assert/strict"
import { beforeEach, describe, it } from "node:test"

import {
  asStringArray,
  mergeUniqueStringItems,
  normalizeAllowFromValues,
  parseAllowFromInput,
  parseConservativeStringListInput,
  serializeStringArrayForSubmit,
} from "@/components/channels/channel-array-utils"
import {
  extractCodeBlockFromPreNode,
  extractCodeBlockLanguage,
  extractTextFromMarkdownNode,
  splitCodeIntoLines,
  stripSingleTrailingLineBreak,
  toClassNameTokens,
  trimTrailingEmptyStringLine,
} from "@/components/chat/message-code-block.utils"
import { handlePicoMessage } from "@/features/chat/protocol"
import { parseAnsiSegments, wrapLogLine } from "@/lib/ansi-log"
import {
  isLauncherAuthPathname,
  isLauncherLoginPathname,
  isLauncherSetupPathname,
  normalizePathname,
} from "@/lib/launcher-login-path"
import type { ChatMessage } from "@/store/chat"
import { getChatState, updateChatStore } from "@/store/chat"

import {
  estimateChatRowHeight,
  visibleChatMessages,
} from "../src/features/chat/virtualize"

describe("launcher-login-path", () => {
  it("normalizes trailing slashes and empty strings", () => {
    assert.equal(normalizePathname(""), "/")
    assert.equal(normalizePathname("/"), "/")
    assert.equal(normalizePathname("/launcher-login///"), "/launcher-login")
  })

  it("identifies login, setup, and auth pathnames", () => {
    assert.equal(isLauncherLoginPathname("/launcher-login"), true)
    assert.equal(isLauncherLoginPathname("/launcher-login/"), true)
    assert.equal(isLauncherLoginPathname("/launcher-setup"), false)

    assert.equal(isLauncherSetupPathname("/launcher-setup"), true)
    assert.equal(isLauncherSetupPathname("/launcher-setup/"), true)
    assert.equal(isLauncherSetupPathname("/launcher-login"), false)

    assert.equal(isLauncherAuthPathname("/launcher-login"), true)
    assert.equal(isLauncherAuthPathname("/launcher-setup"), true)
    assert.equal(isLauncherAuthPathname("/chat"), false)
  })
})

describe("ansi-log", () => {
  it("parses ANSI foreground, bold, extended 256/RGB colors, and reset", () => {
    const segments = parseAnsiSegments(
      "plain\u001B[1;31mbold-red\u001B[38;5;196mc256\u001B[38;2;1;2;3mrgb\u001B[0mend",
    )
    assert.equal(segments.length, 5)
    assert.equal(segments[0].text, "plain")
    assert.equal(segments[1].text, "bold-red")
    assert.equal(segments[1].style.fontWeight, 700)
    assert.equal(segments[1].style.color, "#f87171")
    assert.equal(segments[2].text, "c256")
    assert.equal(segments[2].style.color, "rgb(255, 0, 0)")
    assert.equal(segments[3].text, "rgb")
    assert.equal(segments[3].style.color, "rgb(1, 2, 3)")
    assert.equal(segments[4].text, "end")
    assert.equal(segments[4].style.color, undefined)
  })

  it("returns input unchanged for empty string and handles short columns", () => {
    assert.deepEqual(parseAnsiSegments(""), [{ style: {}, text: "" }])
    assert.equal(wrapLogLine("a\r\nb\rc", 10), "a\nb\nc")
    const wrapped = wrapLogLine("0123456789abcdefghij0123456789", 20)
    assert.equal(wrapped.split("\n").length, 2)
  })
})

describe("channel-array-utils", () => {
  it("filters non-strings and splits allowFrom with hidden char stripping", () => {
    assert.deepEqual(asStringArray(["a", 1, null, "b"]), ["a", "b"])
    assert.deepEqual(asStringArray("not-array"), [])
    assert.deepEqual(
      parseAllowFromInput(" \u200b123 , 456、789；\uFEFF123\n000 "),
      ["123", "456", "789", "000"],
    )
    assert.deepEqual(parseConservativeStringListInput("a, b\nc、d"), [
      "a",
      "b",
      "c、d",
    ])
    assert.deepEqual(normalizeAllowFromValues(["\u200b1", 2, "1", " 3 "]), [
      "1",
      "3",
    ])
    assert.deepEqual(mergeUniqueStringItems(["a", "b"], ["b", " c "]), [
      "a",
      "b",
      "c",
    ])
    assert.equal(serializeStringArrayForSubmit(["a", " ", "a", "b"]), "a\nb")
    assert.equal(serializeStringArrayForSubmit("raw"), "raw")
  })
})

describe("message-code-block.utils", () => {
  it("extracts language, text, and pre code blocks", () => {
    assert.deepEqual(toClassNameTokens("hljs language-ts"), [
      "hljs",
      "language-ts",
    ])
    assert.deepEqual(toClassNameTokens(["a", "", 42, "language-go"]), [
      "a",
      "language-go",
    ])
    assert.equal(extractCodeBlockLanguage("foo language-python"), "python")
    assert.equal(extractCodeBlockLanguage("language-"), null)
    assert.equal(stripSingleTrailingLineBreak("abc\r\n"), "abc")
    assert.equal(stripSingleTrailingLineBreak("abc\n\n"), "abc\n")
    assert.deepEqual(splitCodeIntoLines("a\nb"), ["a", "b"])
    assert.deepEqual(trimTrailingEmptyStringLine(["a", ""]), ["a"])

    const preNode = {
      tagName: "pre",
      children: [
        {
          tagName: "code",
          properties: { className: ["language-json"] },
          children: [{ type: "text", value: '{"a":1}\n' }],
        },
      ],
    }
    assert.equal(extractTextFromMarkdownNode(preNode), '{"a":1}\n')
    assert.deepEqual(extractCodeBlockFromPreNode(preNode), {
      code: '{"a":1}',
      language: "json",
    })
  })
})

describe("handlePicoMessage", () => {
  beforeEach(() => {
    updateChatStore({
      messages: [],
      isTyping: false,
      connectionState: "connected",
      contextUsage: undefined,
    })
  })

  it("ignores messages for other sessions and updates state for matching session", () => {
    handlePicoMessage(
      {
        type: "typing.start",
        session_id: "other-session",
      },
      "s1",
    )
    assert.equal(getChatState().isTyping, false)

    handlePicoMessage(
      {
        type: "typing.start",
        session_id: "s1",
      },
      "s1",
    )
    assert.equal(getChatState().isTyping, true)

    handlePicoMessage(
      {
        type: "message.create",
        session_id: "s1",
        timestamp: 1700000000,
        payload: {
          message_id: "m1",
          content: "hello",
          model_name: "gpt-4o",
          attachments: [
            { type: "image", url: "/pico/media/a.png", filename: "a.png" },
            { type: "invalid" },
          ],
          context_usage: {
            used_tokens: 100,
            total_tokens: 1000,
            used_percent: 10,
          },
        },
      },
      "s1",
    )

    const afterCreate = getChatState()
    assert.equal(afterCreate.messages.length, 1)
    assert.equal(afterCreate.messages[0].id, "m1")
    assert.equal(afterCreate.messages[0].timestamp, 1700000000000)
    assert.equal(afterCreate.messages[0].modelName, "gpt-4o")
    assert.equal(afterCreate.messages[0].attachments?.length, 1)
    assert.equal(afterCreate.contextUsage?.used_tokens, 100)

    handlePicoMessage(
      {
        type: "message.update",
        session_id: "s1",
        payload: {
          message_id: "m1",
          content: "hello world",
        },
      },
      "s1",
    )
    assert.equal(getChatState().messages[0].content, "hello world")

    handlePicoMessage(
      {
        type: "message.delete",
        session_id: "s1",
        payload: { message_id: "m1" },
      },
      "s1",
    )
    assert.equal(getChatState().messages.length, 0)

    handlePicoMessage(
      {
        type: "typing.stop",
        session_id: "s1",
      },
      "s1",
    )
    assert.equal(getChatState().isTyping, false)
  })
})

it("visibleChatMessages filters before virtualization", () => {
  const messages: ChatMessage[] = [
    { id: "1", role: "user", content: "hi", timestamp: 1 },
    {
      id: "2",
      role: "assistant",
      content: "thought",
      timestamp: 2,
      kind: "thought",
    },
    { id: "3", role: "assistant", content: "answer", timestamp: 3 },
  ]
  const visible = visibleChatMessages(
    messages,
    "none",
    (_v, kind) => kind !== "thought",
  )
  assert.deepEqual(
    visible.map((m) => m.id),
    ["1", "3"],
  )
})

it("estimateChatRowHeight grows with content and attachments", () => {
  const short = estimateChatRowHeight({
    id: "a",
    role: "user",
    content: "hi",
    timestamp: 0,
  })
  const long = estimateChatRowHeight({
    id: "b",
    role: "assistant",
    content: "x".repeat(400),
    timestamp: 0,
  })
  const attached = estimateChatRowHeight({
    id: "c",
    role: "user",
    content: "hi",
    timestamp: 0,
    attachments: [{ type: "image", url: "https://example.test/a.png" }],
  })
  assert.ok(long > short)
  assert.ok(attached > short)
})
