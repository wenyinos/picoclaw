import dayjs from "dayjs"
import "dayjs/locale/en"
import localizedFormat from "dayjs/plugin/localizedFormat"
import relativeTime from "dayjs/plugin/relativeTime"
import i18n, { type BackendModule, type ResourceKey } from "i18next"
import LanguageDetector from "i18next-browser-languagedetector"
import { initReactI18next } from "react-i18next"

import en from "./locales/en.json"

dayjs.extend(relativeTime)
dayjs.extend(localizedFormat)

function normalizeLocaleCode(lng: string): string {
  const lower = lng.toLowerCase()
  if (lower.startsWith("zh")) {
    return "zh"
  }
  if (lower.startsWith("pt")) {
    return "pt-BR"
  }
  if (lower.startsWith("bn")) {
    return "bn-IN"
  }
  if (lower.startsWith("cs")) {
    return "cs"
  }
  return "en"
}

const LOCALE_LOADERS: Record<string, () => Promise<{ default: ResourceKey }>> =
  {
    zh: () => import("./locales/zh.json"),
    "pt-BR": () => import("./locales/pt-br.json"),
    "bn-IN": () => import("./locales/bn-in.json"),
    cs: () => import("./locales/cs.json"),
  }

const DAYJS_LOCALE_LOADERS: Record<
  string,
  { name: string; load: () => Promise<unknown> }
> = {
  zh: { name: "zh-cn", load: () => import("dayjs/locale/zh-cn") },
  "pt-BR": { name: "pt-br", load: () => import("dayjs/locale/pt-br") },
  "bn-IN": { name: "bn", load: () => import("dayjs/locale/bn") },
  cs: { name: "cs", load: () => import("dayjs/locale/cs") },
}

let activeDayjsLocale = "en"

async function syncDayjsLocale(lng: string): Promise<void> {
  const normalized = normalizeLocaleCode(lng)
  const entry = DAYJS_LOCALE_LOADERS[normalized]
  if (!entry) {
    activeDayjsLocale = "en"
    dayjs.locale("en")
    return
  }

  activeDayjsLocale = entry.name
  try {
    await entry.load()
    if (activeDayjsLocale === entry.name) {
      dayjs.locale(entry.name)
    }
  } catch {
    if (activeDayjsLocale === entry.name) {
      activeDayjsLocale = "en"
      dayjs.locale("en")
    }
  }
}

const lazyLocaleBackend: BackendModule = {
  type: "backend",
  init() {},
  read(language, _namespace, callback) {
    const normalized = normalizeLocaleCode(language)
    if (normalized === "en") {
      callback(null, en)
      return
    }

    const loader = LOCALE_LOADERS[normalized]
    if (!loader) {
      callback(null, en)
      return
    }

    loader()
      .then((module) => callback(null, module.default))
      .catch((error: unknown) => {
        callback(
          error instanceof Error ? error : new Error(String(error)),
          null,
        )
      })
  },
}

i18n
  .use(lazyLocaleBackend)
  // detect user language
  // learn more: https://github.com/i18next/i18next-browser-languageDetector
  .use(LanguageDetector)
  // pass the i18n instance to react-i18next.
  .use(initReactI18next)
  // init i18next
  // for all options read: https://www.i18next.com/overview/configuration-options
  .init({
    resources: {
      en: {
        translation: en,
      },
    },
    partialBundledLanguages: true,
    fallbackLng: "en",
    debug: false,

    interpolation: {
      escapeValue: false, // not needed for react as it escapes by default
    },
  })

i18n.on("languageChanged", (lng) => {
  void syncDayjsLocale(lng)
})

void syncDayjsLocale(i18n.resolvedLanguage ?? i18n.language)

export default i18n
