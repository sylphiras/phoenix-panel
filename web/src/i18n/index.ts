/**
 * Internationalisation setup.
 *
 * To add a language, create `src/locales/<code>/` (for example `de` or
 * `pt-BR`) with the same JSON files as `src/locales/en/`. It is picked up
 * automatically: no code changes needed. English is the fallback, so a
 * partly translated language still works. Run `npm run i18n:check` to list
 * missing keys.
 */
import i18n from 'i18next'
import LanguageDetector from 'i18next-browser-languagedetector'
import { initReactI18next } from 'react-i18next'

export const defaultNS = 'common'
export const fallbackLng = 'en'

type Resources = Record<string, Record<string, Record<string, unknown>>>

// Bundle every locale file at build time: src/locales/<lang>/<namespace>.json
const files = import.meta.glob<Record<string, unknown>>('../locales/*/*.json', {
  eager: true,
  import: 'default',
})

const resources: Resources = {}
for (const [path, messages] of Object.entries(files)) {
  const match = path.match(/locales\/([^/]+)\/([^/]+)\.json$/)
  if (!match) continue
  const [, lng, ns] = match
  resources[lng] ??= {}
  resources[lng][ns] = messages
}

/** Language codes that have translations, English first. */
export const supportedLanguages = Object.keys(resources).sort((a, b) =>
  a === fallbackLng ? -1 : b === fallbackLng ? 1 : a.localeCompare(b),
)

/** The name of a language in that language, e.g. "Deutsch" for "de". */
export function nativeName(code: string): string {
  try {
    const name = new Intl.DisplayNames([code], { type: 'language' }).of(code)
    return name ? name.charAt(0).toLocaleUpperCase(code) + name.slice(1) : code
  } catch {
    return code
  }
}

void i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources,
    fallbackLng,
    supportedLngs: supportedLanguages,
    defaultNS,
    ns: Object.keys(resources[fallbackLng] ?? {}),
    interpolation: { escapeValue: false }, // React already escapes.
    detection: {
      order: ['localStorage', 'navigator'],
      lookupLocalStorage: 'phoenix.language',
      caches: ['localStorage'],
    },
  })

// Keep <html lang> and text direction (for right-to-left languages) in sync.
function syncDocument(lng: string) {
  document.documentElement.lang = lng
  document.documentElement.dir = i18n.dir(lng)
}
syncDocument(i18n.resolvedLanguage ?? fallbackLng)
i18n.on('languageChanged', syncDocument)

export default i18n
