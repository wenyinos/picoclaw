import assert from "node:assert/strict"
import { describe, it } from "node:test"

import type { ModelInfo, ModelProviderOption } from "@/api/models"
import {
  applyReferenceRename,
  applyReferenceRenames,
  buildProviderGroups,
  computeDefaultChainAllowedModelNames,
  computeFallbackDefaultConflictModelNames,
  deriveModelUpdateRenames,
  insertByPersistedOrder,
  modelEntryAllowedInDefaultChain,
  modelInfoCanConfigureRawTemplate,
  modelNameAllowedInDefaultChain,
  modelReferenceAllowedAfterModelChange,
  modelReferenceIdentity,
  rawModelTemplateScore,
  rebaseDefaultChainDraft,
  selectBestRawModelMatch,
  sortModelList,
} from "@/components/models/default-chain-logic"
import type { ProviderCatalogEntry } from "@/components/models/provider-registry"

function makeModel(overrides: Partial<ModelInfo> = {}): ModelInfo {
  return {
    index: 0,
    model_name: "gpt-4o",
    provider: "openai",
    model: "gpt-4o",
    api_base: "https://api.openai.com/v1",
    api_key: "sk-test",
    enabled: true,
    available: true,
    status: "available",
    is_default: false,
    is_virtual: false,
    default_model_allowed: true,
    ...overrides,
  }
}

const providerOptions: ModelProviderOption[] = [
  {
    id: "openai",
    display_name: "OpenAI",
    default_api_base: "https://api.openai.com/v1",
    empty_api_key_allowed: false,
    create_allowed: true,
    default_model_allowed: true,
    aliases: ["oai"],
    priority: 10,
  },
  {
    id: "anthropic",
    display_name: "Anthropic",
    default_api_base: "https://api.anthropic.com",
    empty_api_key_allowed: false,
    create_allowed: true,
    default_model_allowed: true,
    priority: 5,
  },
  {
    id: "blocked",
    display_name: "Blocked",
    default_api_base: "https://blocked.example/v1",
    empty_api_key_allowed: false,
    create_allowed: true,
    default_model_allowed: false,
    priority: 1,
  },
]

describe("default-chain-logic", () => {
  it("checks model entry and name eligibility for default chain", () => {
    const ok = makeModel({ model_name: "m-ok" })
    const virtualModel = makeModel({ model_name: "m-virt", is_virtual: true })
    const unconfigured = makeModel({
      model_name: "m-unconf",
      status: "unconfigured",
    })
    const disallowed = makeModel({
      model_name: "m-dis",
      default_model_allowed: false,
    })

    assert.equal(modelEntryAllowedInDefaultChain(ok), true)
    assert.equal(modelEntryAllowedInDefaultChain(virtualModel), false)
    assert.equal(modelEntryAllowedInDefaultChain(unconfigured), false)
    assert.equal(modelEntryAllowedInDefaultChain(disallowed), false)

    const all = [
      ok,
      makeModel({ model_name: "m-mixed", index: 1 }),
      makeModel({
        model_name: "m-mixed",
        index: 2,
        status: "unconfigured",
      }),
    ]
    assert.equal(modelNameAllowedInDefaultChain("m-ok", all), true)
    assert.equal(modelNameAllowedInDefaultChain("m-mixed", all), false)
    assert.equal(modelNameAllowedInDefaultChain("missing", all), false)

    assert.deepEqual([...computeDefaultChainAllowedModelNames(all)], ["m-ok"])
  })

  it("sorts default model first, then available, then alphabetical", () => {
    const sorted = sortModelList(
      [
        makeModel({ model_name: "zeta", available: true }),
        makeModel({ model_name: "alpha", available: false }),
        makeModel({ model_name: "beta", available: true }),
        makeModel({ model_name: "chosen", available: false }),
      ],
      "chosen",
    )
    assert.deepEqual(
      sorted.map((m) => m.model_name),
      ["chosen", "beta", "zeta", "alpha"],
    )
  })

  it("evaluates raw template eligibility and picks highest-scoring match", () => {
    const defaultBaseUnconf = makeModel({
      status: "unconfigured",
      api_key: "",
      api_base: "https://api.openai.com/v1/",
    })
    const customBaseUnconf = makeModel({
      status: "unconfigured",
      api_key: "",
      api_base: "https://custom.example/v1",
    })
    const anthropicUnconf = makeModel({
      provider: "anthropic",
      status: "unconfigured",
      api_base: "https://proxy.example/anthropic",
    })
    assert.equal(
      modelInfoCanConfigureRawTemplate(defaultBaseUnconf, providerOptions),
      false,
    )
    assert.equal(
      modelInfoCanConfigureRawTemplate(customBaseUnconf, providerOptions),
      true,
    )
    assert.equal(
      modelInfoCanConfigureRawTemplate(anthropicUnconf, providerOptions),
      false,
    )

    const low = makeModel({
      index: 2,
      api_key: "",
      api_base: "",
      enabled: false,
    })
    const high = makeModel({
      index: 5,
      api_key: "sk-123",
      api_base: "https://custom.example/v1",
      connect_mode: "api",
      enabled: true,
    })
    assert.ok(
      rawModelTemplateScore(high, providerOptions) >
        rawModelTemplateScore(low, providerOptions),
    )
    assert.equal(selectBestRawModelMatch([low, high], providerOptions), high)
  })

  it("resolves reference identities and applies renames", () => {
    const models = [
      makeModel({ model_name: "primary", provider: "openai", model: "gpt-4o" }),
      makeModel({
        index: 1,
        model_name: "secondary",
        provider: "anthropic",
        model: "claude-3-5-sonnet",
      }),
    ]
    assert.equal(
      modelReferenceIdentity("primary", models, providerOptions, "openai"),
      "model_name:primary",
    )
    assert.equal(
      modelReferenceIdentity("oai/gpt-4o", models, providerOptions, "openai"),
      "model_name:primary",
    )
    assert.equal(
      modelReferenceIdentity("oai/gpt-5", models, providerOptions, "openai"),
      "openai/gpt-5",
    )
    assert.equal(
      modelReferenceIdentity("   ", models, providerOptions, "openai"),
      "",
    )

    const renames = [
      { from: "old-a", to: "new-a", default: true, fallback: true },
      { from: "old-b", to: "new-b", default: false, fallback: true },
    ]
    assert.equal(applyReferenceRename("old-a", renames, "default"), "new-a")
    assert.equal(applyReferenceRename("old-b", renames, "default"), "old-b")
    assert.deepEqual(
      applyReferenceRenames(["old-a", "new-a", "old-b"], renames),
      ["new-a", "new-b"],
    )

    const derived = deriveModelUpdateRenames(
      [
        {
          index: 0,
          from: "legacy-primary",
          stableAliases: [{ index: 1, modelName: "secondary" }],
        },
      ],
      [makeModel({ index: 0, model_name: "primary" }), models[1]],
    )
    assert.deepEqual(derived, [
      { from: "legacy-primary", to: "primary", default: true, fallback: true },
    ])
  })

  it("validates references after model change and rebases drafts", () => {
    const prev = [
      makeModel({ model_name: "old-default" }),
      makeModel({ model_name: "fb-1", index: 1, model: "gpt-4.1" }),
      makeModel({ model_name: "fb-2", index: 2, model: "gpt-4o-mini" }),
    ]
    const next = [
      makeModel({ model_name: "new-default" }),
      makeModel({ model_name: "fb-1", index: 1, model: "gpt-4.1" }),
      makeModel({ model_name: "fb-2", index: 2, model: "gpt-4o-mini" }),
    ]

    assert.equal(
      modelReferenceAllowedAfterModelChange(
        "old-default",
        prev,
        next,
        providerOptions,
        "openai",
      ),
      false,
    )
    assert.equal(
      modelReferenceAllowedAfterModelChange(
        "new-default",
        prev,
        next,
        providerOptions,
        "openai",
      ),
      true,
    )

    const order = ["a", "c"]
    insertByPersistedOrder(order, "b", ["a", "b", "c"])
    assert.deepEqual(order, ["a", "b", "c"])

    const rebased = rebaseDefaultChainDraft(
      { defaultModelName: "old-default", fallbackChain: ["fb-1", "fb-2"] },
      { defaultModelName: "new-default", fallbackChain: ["fb-2"] },
      { defaultModelName: "old-default", fallbackChain: ["fb-1", "fb-2"] },
      prev,
      next,
      [],
      providerOptions,
      "openai",
    )
    assert.deepEqual(rebased, {
      defaultModelName: "new-default",
      fallbackChain: ["fb-2"],
    })
  })

  it("groups providers and detects default/fallback conflicts", () => {
    const models = [
      makeModel({
        model_name: "gpt-alias-1",
        provider: "oai",
        model: "gpt-4o",
        available: true,
      }),
      makeModel({
        model_name: "gpt-alias-2",
        provider: "openai",
        model: "gpt-4o",
        available: false,
        index: 1,
      }),
      makeModel({
        model_name: "claude-main",
        provider: "anthropic",
        model: "claude-3-5-sonnet",
        available: true,
        index: 2,
      }),
    ]
    const providerMap = new Map<string, ProviderCatalogEntry>([
      [
        "openai",
        {
          key: "openai",
          label: "OpenAI",
          priority: 10,
          isLocal: false,
          requiresApiKey: true,
          createAllowed: true,
          defaultModelAllowed: true,
          supportsFetch: true,
          commonModels: [],
          aliases: ["oai"],
        },
      ],
      [
        "anthropic",
        {
          key: "anthropic",
          label: "Anthropic",
          priority: 5,
          isLocal: false,
          requiresApiKey: true,
          createAllowed: true,
          defaultModelAllowed: true,
          supportsFetch: true,
          commonModels: [],
          aliases: [],
        },
      ],
    ])

    const groups = buildProviderGroups(
      models,
      providerOptions,
      providerMap,
      "claude-main",
    )
    assert.deepEqual(
      groups.map((g) => g.key),
      ["anthropic", "openai"],
    )
    assert.equal(groups[0].hasDefault, true)
    assert.equal(groups[1].availableCount, 1)

    const conflicts = computeFallbackDefaultConflictModelNames(
      models,
      "claude-main",
      ["oai/gpt-4o"],
      providerOptions,
      "openai",
    )
    assert.equal(conflicts.has("claude-main"), true)
    assert.equal(conflicts.has("gpt-alias-1"), true)
    assert.equal(conflicts.has("gpt-alias-2"), false)
  })
})
