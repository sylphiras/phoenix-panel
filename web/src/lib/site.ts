// The panel's public settings (/api/phoenix/meta): its name and logo,
// enabled sign-in providers and optional features.
import { useEffect, useState } from 'react'
import { siteConfig, type SiteConfig } from './recaptcha'

let cached: SiteConfig | undefined

/** Returns the site config once loaded (undefined until then). */
export function useSite(): SiteConfig | undefined {
  const [site, setSite] = useState<SiteConfig | undefined>(cached)
  useEffect(() => {
    if (cached) return
    let live = true
    siteConfig()
      .then((c) => {
        cached = c
        if (live) setSite(c)
      })
      .catch(() => undefined)
    return () => {
      live = false
    }
  }, [])
  return site
}

/** Keeps the browser tab title in line with the panel name. */
export function useDocumentTitle(fallback: string) {
  const site = useSite()
  const name = site?.name || fallback
  useEffect(() => {
    document.title = name
  }, [name])
  return name
}
