// Lists keys that a language is missing compared to English, and keys it
// has that English does not. Exits non-zero only for unknown extra keys, so a
// partial translation does not break the build.
import { readdirSync, readFileSync, existsSync } from 'node:fs'
import { join } from 'node:path'

const root = new URL('../src/locales/', import.meta.url).pathname
const base = 'en'

function flatten(obj, prefix = '') {
  return Object.entries(obj).flatMap(([k, v]) =>
    v && typeof v === 'object' ? flatten(v, `${prefix}${k}.`) : [`${prefix}${k}`],
  )
}

function load(lng, file) {
  const path = join(root, lng, file)
  return existsSync(path) ? new Set(flatten(JSON.parse(readFileSync(path, 'utf8')))) : new Set()
}

const files = readdirSync(join(root, base)).filter((f) => f.endsWith('.json'))
let failed = false
for (const lng of readdirSync(root).filter((d) => d !== base)) {
  for (const file of files) {
    const want = load(base, file)
    const have = load(lng, file)
    const missing = [...want].filter((k) => !have.has(k))
    const extra = [...have].filter((k) => !want.has(k))
    if (missing.length) console.log(`${lng}/${file}: ${missing.length} missing\n  ${missing.join('\n  ')}`)
    if (extra.length) {
      failed = true
      console.log(`${lng}/${file}: ${extra.length} unknown\n  ${extra.join('\n  ')}`)
    }
  }
}
console.log(failed ? 'Locale check failed.' : 'Locale check passed.')
process.exit(failed ? 1 : 0)
