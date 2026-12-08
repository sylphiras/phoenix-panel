// Loads the enabled extensions once per page load and keeps what they
// registered. Each extension is isolated: one that fails to load is
// logged and skipped.
import { useSyncExternalStore } from 'react'
import { request } from '../lib/http'
import { createSdk, type ExtensionDefinition, type ExtensionRoute } from './sdk'

export interface ExtensionEntry {
  identifier: string
  name: string
  version: string
  script?: string
  css?: string
  settings: Record<string, unknown>
}

export interface LoadedExtension extends ExtensionEntry {
  definition: ExtensionDefinition
}

interface State {
  ready: boolean
  extensions: LoadedExtension[]
}

let state: State = { ready: false, extensions: [] }
const listeners = new Set<() => void>()
let started = false

function set(next: State) {
  state = next
  listeners.forEach((l) => l())
}

function addStylesheet(href: string) {
  if (document.querySelector(`link[data-extension-css="${CSS.escape(href)}"]`)) return
  const link = document.createElement('link')
  link.rel = 'stylesheet'
  link.href = href
  link.dataset.extensionCss = href
  document.head.appendChild(link)
}

async function loadOne(entry: ExtensionEntry): Promise<LoadedExtension | null> {
  if (entry.css) addStylesheet(entry.css)
  if (!entry.script) return { ...entry, definition: {} }
  try {
    const mod = await import(/* @vite-ignore */ entry.script)
    if (typeof mod.default !== 'function') throw new Error('the script has no default export function')
    const sdk = createSdk({
      identifier: entry.identifier,
      name: entry.name,
      version: entry.version,
      settings: entry.settings,
      asset: (p: string) => `/extensions/${entry.identifier}/${p.replace(/^\/+/, '')}`,
    })
    const definition = ((await mod.default(sdk)) ?? {}) as ExtensionDefinition
    return { ...entry, definition }
  } catch (e) {
    console.error(`[phoenix] extension "${entry.identifier}" failed to load:`, e)
    return null
  }
}

/** Starts loading extensions; safe to call more than once. */
export function loadExtensions() {
  if (started) return
  started = true
  void (async () => {
    try {
      const res = await request<{ data: ExtensionEntry[] }>('GET', '/api/phoenix/extensions')
      const loaded = await Promise.all(res.data.map(loadOne))
      set({ ready: true, extensions: loaded.filter((x): x is LoadedExtension => x !== null) })
    } catch (e) {
      console.error('[phoenix] could not list extensions:', e)
      set({ ready: true, extensions: [] })
    }
  })()
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => listeners.delete(l)
}

export function useExtensions(): State {
  return useSyncExternalStore(subscribe, () => state)
}

export type RouteArea = 'dashboard' | 'account' | 'server'

/** The pages extensions add to an area, with their extension. */
export function useExtensionRoutes(area: RouteArea): { ext: LoadedExtension; route: ExtensionRoute }[] {
  const { extensions } = useExtensions()
  return extensions.flatMap((ext) => (ext.definition.routes?.[area] ?? []).map((route) => ({ ext, route })))
}

/** Joins an extension page's URL: base/ext/<identifier>/<path>. */
export function extensionPath(base: string, identifier: string, path: string): string {
  const p = path.replace(/^\/+|\/+$/g, '')
  return `${base.replace(/\/+$/, '')}/ext/${identifier}${p ? `/${p}` : ''}`
}
