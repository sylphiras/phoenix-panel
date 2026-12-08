import { useTranslation } from 'react-i18next'

export function Dashboard() {
  const { t } = useTranslation('dashboard')
  // Real data arrives with the Client API in milestone 2.
  const stats = [
    { label: t('stats.servers'), value: '0' },
    { label: t('stats.online'), value: '0' },
    { label: t('stats.memory'), value: '0 MiB' },
    { label: t('stats.nodes'), value: '0' },
  ]

  return (
    <div className="mx-auto max-w-6xl">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold text-white">{t('greeting')}</h1>
          <p className="mt-1 text-sm text-zinc-400">{t('subtitle')}</p>
        </div>
        <input
          type="search"
          placeholder={t('search')}
          className="w-full max-w-xs rounded-xl border border-white/10 bg-ink-800 px-3.5 py-2 text-sm outline-none focus:border-ember-500"
        />
      </header>

      <section className="mt-8 grid grid-cols-2 gap-4 lg:grid-cols-4">
        {stats.map((s) => (
          <div key={s.label} className="glass rounded-2xl p-5">
            <p className="text-xs tracking-wide text-zinc-500 uppercase">{s.label}</p>
            <p className="mt-2 text-2xl font-semibold text-white tabular-nums">{s.value}</p>
          </div>
        ))}
      </section>

      <section className="glass mt-8 flex flex-col items-center rounded-2xl px-6 py-16 text-center">
        <div className="phoenix-gradient size-12 rounded-2xl opacity-80" />
        <h2 className="mt-4 font-medium text-white">{t('empty.title')}</h2>
        <p className="mt-1 max-w-sm text-sm text-zinc-400">{t('empty.body')}</p>
        <p className="mt-4 text-xs text-zinc-500">{t('serverCount', { count: 0 })}</p>
      </section>
    </div>
  )
}
