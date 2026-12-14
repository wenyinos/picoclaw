// Zero-dependency locale consistency check for the five Dashboard locales.
import fs from "node:fs"
import path from "node:path"

const localesDir = path.resolve(process.cwd(), "src/i18n/locales")
const locales = ["en", "zh", "pt-br", "bn-in", "cs"]

function flatten(value, prefix = "", out = new Map()) {
  if (value && typeof value === "object" && !Array.isArray(value)) {
    for (const [key, child] of Object.entries(value)) {
      flatten(child, prefix ? `${prefix}.${key}` : key, out)
    }
  } else {
    out.set(prefix, value)
  }
  return out
}

function placeholders(text) {
  if (typeof text !== "string") return []
  return [...text.matchAll(/\{\{\s*([^}]+?)\s*\}\}/g)]
    .map((match) => match[1])
    .sort()
}

function pluralBase(key) {
  return key.replace(/_(zero|one|two|few|many|other)$/, "")
}

const messages = []
const leafSets = {}
for (const locale of locales) {
  const file = path.join(localesDir, `${locale}.json`)
  const data = JSON.parse(fs.readFileSync(file, "utf8"))
  leafSets[locale] = flatten(data)
}
const base = leafSets.en
for (const locale of locales) {
  if (locale === "en") continue
  const current = leafSets[locale]
  for (const key of base.keys()) {
    if (!current.has(key)) {
      messages.push(`${locale}: missing key ${key}`)
      continue
    }
    const expected = placeholders(base.get(key))
    const actual = placeholders(current.get(key))
    if (expected.join(",") !== actual.join(",")) {
      messages.push(
        `${locale}: placeholder mismatch for ${key} (${actual.join(",")} != ${expected.join(",")})`,
      )
    }
  }
  for (const key of current.keys()) {
    if (!base.has(key)) {
      messages.push(`${locale}: extra key ${key}`)
    }
  }
  const pluralGroups = new Map()
  for (const key of current.keys()) {
    const suffix = key.match(/_(zero|one|two|few|many|other)$/)?.[1]
    if (!suffix) continue
    const group = pluralBase(key)
    if (!pluralGroups.has(group)) pluralGroups.set(group, new Set())
    pluralGroups.get(group).add(suffix)
  }
  for (const [group, suffixes] of pluralGroups) {
    if (!suffixes.has("one") || !suffixes.has("other")) {
      messages.push(`${locale}: incomplete plural group ${group}`)
    }
  }
}
if (messages.length > 0) {
  console.error(messages.join("\n"))
  process.exit(1)
}
console.log(`i18n check passed for ${locales.join(", ")} (${base.size} keys)`)
