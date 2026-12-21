import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  isSafePicoMediaPath,
  toSafeAttachmentUrl,
  toSafeHttpUrl,
} from "@/lib/safe-url"

describe("isSafePicoMediaPath", () => {
  it("accepts valid /pico/media/ paths including whitespace trimming", () => {
    assert.equal(isSafePicoMediaPath("/pico/media/abc.png"), true)
    assert.equal(isSafePicoMediaPath("  /pico/media/sub/file.mp3?v=1  "), true)
  })

  it("rejects empty, non-prefix, traversal, and backslash paths", () => {
    assert.equal(isSafePicoMediaPath(undefined), false)
    assert.equal(isSafePicoMediaPath(null), false)
    assert.equal(isSafePicoMediaPath(""), false)
    assert.equal(isSafePicoMediaPath("   "), false)
    assert.equal(isSafePicoMediaPath("/api/media/abc.png"), false)
    assert.equal(isSafePicoMediaPath("//evil.example/pico/media/a"), false)
    assert.equal(isSafePicoMediaPath("/pico/media/../secret"), false)
    assert.equal(isSafePicoMediaPath("/pico/media/%2e%2e/secret"), false)
    assert.equal(isSafePicoMediaPath("/pico/media/a\\b.png"), false)
    assert.equal(isSafePicoMediaPath("javascript:alert(1)"), false)
  })
})

describe("toSafeHttpUrl", () => {
  it("accepts http and https URLs and normalizes href", () => {
    assert.equal(
      toSafeHttpUrl("https://example.com/a?b=1"),
      "https://example.com/a?b=1",
    )
    assert.equal(
      toSafeHttpUrl("  http://localhost:8080/path  "),
      "http://localhost:8080/path",
    )
  })

  it("rejects XSS schemes, protocol-relative, and relative URLs", () => {
    assert.equal(toSafeHttpUrl(undefined), null)
    assert.equal(toSafeHttpUrl(null), null)
    assert.equal(toSafeHttpUrl(""), null)
    assert.equal(toSafeHttpUrl("   "), null)
    assert.equal(toSafeHttpUrl("//evil.example/x"), null)
    assert.equal(toSafeHttpUrl("/relative/path"), null)
    assert.equal(toSafeHttpUrl("javascript:alert(1)"), null)
    assert.equal(toSafeHttpUrl("JAVASCRIPT:alert(1)"), null)
    assert.equal(
      toSafeHttpUrl("data:text/html,<script>alert(1)</script>"),
      null,
    )
    assert.equal(toSafeHttpUrl("vbscript:msgbox(1)"), null)
    assert.equal(toSafeHttpUrl("file:///etc/passwd"), null)
    assert.equal(toSafeHttpUrl("blob:https://example.com/123"), null)
  })
})

describe("toSafeAttachmentUrl", () => {
  it("accepts safe pico media paths, blob URLs, and http(s) URLs", () => {
    assert.equal(
      toSafeAttachmentUrl("  /pico/media/photo.jpg  "),
      "/pico/media/photo.jpg",
    )
    assert.equal(
      toSafeAttachmentUrl("blob:https://example.com/550e8400-e29b"),
      "blob:https://example.com/550e8400-e29b",
    )
    assert.equal(
      toSafeAttachmentUrl("BLOB:https://example.com/abc"),
      "blob:https://example.com/abc",
    )
    assert.equal(
      toSafeAttachmentUrl("https://cdn.example.com/file.pdf"),
      "https://cdn.example.com/file.pdf",
    )
  })

  it("rejects unsafe schemes, traversal paths, and malformed inputs", () => {
    assert.equal(toSafeAttachmentUrl(null), null)
    assert.equal(toSafeAttachmentUrl(""), null)
    assert.equal(toSafeAttachmentUrl("   "), null)
    assert.equal(toSafeAttachmentUrl("/pico/media/../etc/passwd"), null)
    assert.equal(toSafeAttachmentUrl("javascript:alert(1)"), null)
    assert.equal(toSafeAttachmentUrl("data:image/svg+xml,<svg/>"), null)
    assert.equal(toSafeAttachmentUrl("vbscript:run()"), null)
    assert.equal(toSafeAttachmentUrl("//evil.example/file.png"), null)
  })
})
