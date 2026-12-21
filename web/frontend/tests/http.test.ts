import assert from "node:assert/strict"
import { afterEach, beforeEach, describe, it } from "node:test"

import { launcherFetch, requestJson } from "@/api/http"

type FetchCall = {
  input: RequestInfo | URL
  init?: RequestInit
}

const originalFetch = globalThis.fetch
const originalLocationDescriptor = Object.getOwnPropertyDescriptor(
  globalThis,
  "location",
)

function setMockLocation(pathname: string, assignCalls: string[]) {
  const mockLocation = {
    pathname,
    href: `http://localhost:18800${pathname}`,
    assign: (url: string) => {
      assignCalls.push(url)
    },
  }
  Object.defineProperty(globalThis, "location", {
    configurable: true,
    writable: true,
    value: mockLocation,
  })
}

function restoreLocation() {
  if (originalLocationDescriptor) {
    Object.defineProperty(globalThis, "location", originalLocationDescriptor)
  } else {
    Reflect.deleteProperty(globalThis, "location")
  }
}

describe("launcherFetch", () => {
  let calls: FetchCall[]
  let assignCalls: string[]
  let responder: (input: RequestInfo | URL, init?: RequestInit) => Response

  beforeEach(() => {
    calls = []
    assignCalls = []
    responder = () => new Response("{}", { status: 200 })
    globalThis.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ input, init })
      return responder(input, init)
    }
    setMockLocation("/dashboard", assignCalls)
  })

  afterEach(() => {
    globalThis.fetch = originalFetch
    restoreLocation()
  })

  it("adds Content-Type: application/json for mutating JSON requests", async () => {
    await launcherFetch("/api/test", {
      method: "POST",
      body: JSON.stringify({ ok: true }),
    })
    assert.equal(calls.length, 1)
    const headers = new Headers(calls[0].init?.headers)
    assert.equal(headers.get("Content-Type"), "application/json")
    assert.equal(calls[0].init?.credentials, "same-origin")
  })

  it("does not overwrite existing Content-Type or GET requests", async () => {
    await launcherFetch("/api/get", { method: "GET" })
    assert.equal(new Headers(calls[0].init?.headers).get("Content-Type"), null)

    await launcherFetch("/api/custom", {
      method: "PUT",
      headers: { "Content-Type": "text/plain" },
      body: "hello",
    })
    assert.equal(
      new Headers(calls[1].init?.headers).get("Content-Type"),
      "text/plain",
    )
  })

  it("does not set Content-Type when body is FormData", async () => {
    const form = new FormData()
    form.append("file", "content")
    await launcherFetch("/api/upload", { method: "POST", body: form })
    assert.equal(new Headers(calls[0].init?.headers).get("Content-Type"), null)
  })

  it("redirects to /launcher-login on 401 JSON outside auth pages", async () => {
    responder = () =>
      new Response(JSON.stringify({ error: "unauthorized" }), {
        status: 401,
        headers: { "Content-Type": "application/json; charset=utf-8" },
      })
    await launcherFetch("/api/protected")
    assert.deepEqual(assignCalls, ["/launcher-login"])
  })

  it("skips redirect on 401 non-JSON responses", async () => {
    responder = () =>
      new Response("unauthorized", {
        status: 401,
        headers: { "Content-Type": "text/plain" },
      })
    await launcherFetch("/api/protected")
    assert.deepEqual(assignCalls, [])
  })

  it("skips redirect while already on /launcher-login or /launcher-setup", async () => {
    responder = () =>
      new Response(JSON.stringify({ error: "unauthorized" }), {
        status: 401,
        headers: { "Content-Type": "application/json" },
      })

    setMockLocation("/launcher-login", assignCalls)
    await launcherFetch("/api/auth/me")
    assert.deepEqual(assignCalls, [])

    setMockLocation("/launcher-setup/", assignCalls)
    await launcherFetch("/api/auth/setup")
    assert.deepEqual(assignCalls, [])
  })
})

describe("requestJson", () => {
  let responder: () => Response

  beforeEach(() => {
    responder = () => new Response("{}", { status: 200 })
    globalThis.fetch = async () => responder()
  })

  afterEach(() => {
    globalThis.fetch = originalFetch
  })

  it("parses JSON response on 200", async () => {
    responder = () =>
      new Response(JSON.stringify({ ok: true, count: 3 }), { status: 200 })
    const data = await requestJson<{ ok: boolean; count: number }>("/api/ok")
    assert.deepEqual(data, { ok: true, count: 3 })
  })

  it("returns undefined for 204, 205, empty body, or expectEmpty", async () => {
    responder = () => new Response(null, { status: 204 })
    assert.equal(await requestJson<undefined>("/api/204"), undefined)

    responder = () => new Response(null, { status: 205 })
    assert.equal(await requestJson<undefined>("/api/205"), undefined)

    responder = () => new Response("   ", { status: 200 })
    assert.equal(await requestJson<undefined>("/api/empty"), undefined)

    responder = () => new Response("not-json", { status: 200 })
    assert.equal(
      await requestJson<undefined>("/api/ignore", { expectEmpty: true }),
      undefined,
    )
  })

  it("extracts errors, error, message, code, and plain text errors", async () => {
    responder = () =>
      new Response(JSON.stringify({ errors: ["e1", "", "e2"] }), {
        status: 400,
      })
    await assert.rejects(() => requestJson("/api/e1"), { message: "e1; e2" })

    responder = () =>
      new Response(JSON.stringify({ error: "bad input" }), { status: 400 })
    await assert.rejects(() => requestJson("/api/e2"), { message: "bad input" })

    responder = () =>
      new Response(JSON.stringify({ message: "forbidden" }), { status: 403 })
    await assert.rejects(() => requestJson("/api/e3"), { message: "forbidden" })

    responder = () =>
      new Response(JSON.stringify({ code: "ERR_CONFLICT" }), { status: 409 })
    await assert.rejects(() => requestJson("/api/e4"), {
      message: "ERR_CONFLICT",
    })

    responder = () => new Response("plain failure", { status: 500 })
    await assert.rejects(() => requestJson("/api/e5"), {
      message: "plain failure",
    })
  })

  it("supports formatError and fallbackError on failure", async () => {
    responder = () =>
      new Response("", { status: 502, statusText: "Bad Gateway" })
    await assert.rejects(() => requestJson("/api/502"), {
      message: "API error: 502 Bad Gateway",
    })

    await assert.rejects(
      () =>
        requestJson("/api/502", {
          fallbackError: (res) => `fallback:${res.status}`,
        }),
      { message: "fallback:502" },
    )

    responder = () => new Response("raw detail", { status: 418 })
    await assert.rejects(
      () =>
        requestJson("/api/418", {
          formatError: (res, raw) => `${res.status}:${raw}`,
        }),
      { message: "418:raw detail" },
    )
  })
})
