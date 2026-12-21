import { existsSync, statSync } from "node:fs"
import { dirname, resolve as pathResolve } from "node:path"
import { fileURLToPath, pathToFileURL } from "node:url"

const SRC_ROOT = pathResolve(
  dirname(fileURLToPath(import.meta.url)),
  "..",
  "src",
)
const CANDIDATE_EXTENSIONS = [".ts", ".tsx", ".mts", ".js", ".mjs", ".cjs"]

function resolveFilePath(basePath) {
  if (existsSync(basePath) && statSync(basePath).isFile()) {
    return basePath
  }
  for (const ext of CANDIDATE_EXTENSIONS) {
    const withExt = `${basePath}${ext}`
    if (existsSync(withExt) && statSync(withExt).isFile()) {
      return withExt
    }
  }
  if (existsSync(basePath) && statSync(basePath).isDirectory()) {
    for (const ext of CANDIDATE_EXTENSIONS) {
      const indexFile = pathResolve(basePath, `index${ext}`)
      if (existsSync(indexFile) && statSync(indexFile).isFile()) {
        return indexFile
      }
    }
  }
  return null
}

function splitSuffix(specifier) {
  const match = /^([^?#]*)([?#].*)?$/.exec(specifier)
  return {
    pathPart: match?.[1] ?? specifier,
    suffix: match?.[2] ?? "",
  }
}

export async function resolve(specifier, context, nextResolve) {
  if (
    specifier.startsWith("node:") ||
    specifier.startsWith("data:") ||
    specifier.startsWith("file:")
  ) {
    return nextResolve(specifier, context)
  }

  if (specifier.startsWith("@/")) {
    const { pathPart, suffix } = splitSuffix(specifier.slice(2))
    const resolved = resolveFilePath(pathResolve(SRC_ROOT, pathPart))
    if (resolved) {
      return {
        shortCircuit: true,
        url: `${pathToFileURL(resolved).href}${suffix}`,
      }
    }
  }

  if (
    (specifier.startsWith("./") || specifier.startsWith("../")) &&
    context.parentURL?.startsWith("file:") &&
    !context.parentURL.includes("/node_modules/")
  ) {
    const { pathPart, suffix } = splitSuffix(specifier)
    const parentDir = dirname(fileURLToPath(context.parentURL))
    const resolved = resolveFilePath(pathResolve(parentDir, pathPart))
    if (resolved) {
      return {
        shortCircuit: true,
        url: `${pathToFileURL(resolved).href}${suffix}`,
      }
    }
  }

  return nextResolve(specifier, context)
}
