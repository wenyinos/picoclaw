// Zero-dependency locale consistency check for the five Dashboard locales.
import fs from "node:fs"
import path from "node:path"

const localesDir = path.resolve(process.cwd(), "src/i18n/locales")
const srcDir = path.resolve(process.cwd(), "src")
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

function collectSourceFiles(dir, out = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const fullPath = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      collectSourceFiles(fullPath, out)
    } else if (/\.(ts|tsx)$/.test(entry.name)) {
      out.push(fullPath)
    }
  }
  return out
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
  const current = leafSets[locale]
  if (locale !== "en") {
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

const sourceFiles = collectSourceFiles(srcDir)
const callRe = /(?<![.\w$])(mt|t)\(\s*(["'`])((?:\\.|(?!\2).)*)\2/g
let checkedRefs = 0
for (const file of sourceFiles) {
  const text = fs.readFileSync(file, "utf8")
  let match
  while ((match = callRe.exec(text)) !== null) {
    const fn = match[1]
    const quote = match[2]
    const rawKey = match[3]
    if (quote === "`" && rawKey.includes("${")) continue
    if (!rawKey || rawKey.includes("${")) continue
    const key = fn === "mt" ? `memory.${rawKey}` : rawKey
    checkedRefs += 1
    const exists =
      base.has(key) || (base.has(`${key}_one`) && base.has(`${key}_other`))
    if (!exists) {
      const line = text.slice(0, match.index).split("\n").length
      const rel = path.relative(process.cwd(), file)
      messages.push(`${rel}:${line}: missing key in en.json: ${key}`)
    }
  }
}

if (messages.length > 0) {
  console.error(messages.join("\n"))
  process.exit(1)
}
console.log(
  `i18n check passed for ${locales.join(", ")} (${base.size} keys, ${checkedRefs} static refs in ${sourceFiles.length} files)`,
)
