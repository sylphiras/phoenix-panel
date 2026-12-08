import { useTranslation } from 'react-i18next'
import { useDocumentTitle, useSite } from '../lib/site'

export function Logo({ size = 32 }: { size?: number }) {
  const { t } = useTranslation()
  const site = useSite()
  const name = useDocumentTitle(t('appName'))
  return (
    <div className="flex min-w-0 items-center gap-2.5">
      <img src={site?.logo_url || '/favicon.svg'} width={size} height={size} alt="" aria-hidden className="shrink-0 rounded-md object-contain" />
      <span className="phoenix-gradient truncate bg-clip-text text-lg font-semibold tracking-tight text-transparent">{name}</span>
    </div>
  )
}
