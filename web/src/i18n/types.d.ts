// Gives t() type-checked keys and autocompletion based on the English files.
import 'i18next'
import type auth from '../locales/en/auth.json'
import type common from '../locales/en/common.json'
import type dashboard from '../locales/en/dashboard.json'

declare module 'i18next' {
  interface CustomTypeOptions {
    defaultNS: 'common'
    resources: {
      common: typeof common
      auth: typeof auth
      dashboard: typeof dashboard
    }
  }
}
