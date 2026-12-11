import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSite } from '../lib/site'

/** Phoenix is open source; the panel name in the footer always links here. */
const SOURCE_URL = 'https://github.com/sylphiras/phoenix-panel'

/** The Phoenix project's own donation page, always linked from the footer. */
const PROJECT_DONATE_URL = 'https://cash.app/$IrisAkela'

/** First year of the copyright range. */
const START_YEAR = 2026

/** The year when the page loaded, read once outside render. */
const thisYear = () => new Date().getFullYear()

const linkClass = 'text-zinc-400 underline-offset-2 transition-colors hover:text-zinc-200 hover:underline'

/**
 * The notice at the bottom of every page: "© 2026 - <this year> <panel name>",
 * with the name linking to the open source code, a permanent link to donate
 * to the Phoenix project, and an optional Donate link for this panel set in
 * the admin area. It is always shown and has no setting to hide it.
 */
export function Footer({ className = '' }: { className?: string }) {
  const { t } = useTranslation()
  const site = useSite()
  const name = site?.name || t('appName')
  const donate = site?.donate_url
  const [year] = useState(thisYear)
  return (
    <footer className={`px-4 py-4 text-center text-xs text-zinc-500 ${className}`}>
      © {START_YEAR} - {year}{' '}
      <a href={SOURCE_URL} target="_blank" rel="noopener noreferrer" title={t('footer.source')} className={linkClass}>
        {name}
      </a>
      {' · '}
      <a href={PROJECT_DONATE_URL} target="_blank" rel="noopener noreferrer" className={linkClass}>
        {t('footer.supportPhoenix')}
      </a>
      {donate && (
        <>
          {' · '}
          <a href={donate} target="_blank" rel="noopener noreferrer" className={linkClass}>
            {t('footer.donate')}
          </a>
        </>
      )}
    </footer>
  )
}
