import { useTranslation } from 'react-i18next'

export function Logo({ size = 32 }: { size?: number }) {
  const { t } = useTranslation()
  return (
    <div className="flex items-center gap-2.5">
      <img src="/favicon.svg" width={size} height={size} alt="" aria-hidden />
      <span className="phoenix-gradient bg-clip-text text-lg font-semibold tracking-tight text-transparent">
        {t('appName')}
      </span>
    </div>
  )
}
