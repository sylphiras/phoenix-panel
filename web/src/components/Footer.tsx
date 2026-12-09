/** First year of the copyright range. */
const START_YEAR = 2026

/** The range in the notice, such as "2026" or "2026 - 2028". */
function copyrightYears(now = new Date()): string {
  const year = now.getFullYear()
  return year > START_YEAR ? `${START_YEAR} - ${year}` : `${START_YEAR}`
}

/**
 * The copyright notice shown at the bottom of every page. It is fixed text,
 * not translated or replaced by panel branding.
 */
export function Footer({ className = '' }: { className?: string }) {
  return (
    <footer className={`px-4 py-4 text-center text-xs text-zinc-500 ${className}`}>
      Phoenix panel ® © {copyrightYears()}
    </footer>
  )
}
