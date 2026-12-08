import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { LanguageSwitcher } from '../components/LanguageSwitcher'
import { Logo } from '../components/Logo'

const inputClass =
  'w-full rounded-xl border border-white/10 bg-ink-800/80 px-3.5 py-2.5 text-sm text-white placeholder-zinc-500 outline-none transition focus:border-ember-500 focus:ring-4 focus:ring-ember-500/15'

export function Login() {
  const { t } = useTranslation('auth')
  const [notice, setNotice] = useState(false)

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    // Authentication against the Pterodactyl users table lands in milestone 2.
    setNotice(true)
  }

  return (
    <div className="relative flex min-h-screen items-center justify-center overflow-hidden px-4">
      <div className="phoenix-gradient pointer-events-none absolute -top-40 left-1/2 size-[36rem] -translate-x-1/2 rounded-full opacity-20 blur-3xl" />
      <div className="glass relative w-full max-w-sm rounded-3xl p-8 shadow-2xl shadow-black/40">
        <Logo size={36} />
        <h1 className="mt-6 text-xl font-semibold text-white">{t('title')}</h1>
        <p className="mt-1 text-sm text-zinc-400">{t('subtitle')}</p>

        <form className="mt-6 flex flex-col gap-4" onSubmit={onSubmit}>
          <label className="flex flex-col gap-1.5 text-sm text-zinc-300">
            {t('username')}
            <input className={inputClass} name="user" autoComplete="username" required />
          </label>
          <label className="flex flex-col gap-1.5 text-sm text-zinc-300">
            <span className="flex justify-between">
              {t('password')}
              <a href="#" className="text-ember-400 hover:text-ember-500">
                {t('forgot')}
              </a>
            </span>
            <input className={inputClass} name="password" type="password" autoComplete="current-password" required />
          </label>
          <label className="flex items-center gap-2 text-sm text-zinc-400">
            <input type="checkbox" className="accent-ember-500" /> {t('remember')}
          </label>
          <button
            type="submit"
            className="phoenix-gradient mt-2 rounded-xl px-4 py-2.5 text-sm font-semibold text-white shadow-lg shadow-ember-500/25 transition hover:brightness-110 active:scale-[0.99]"
          >
            {t('submit')}
          </button>
          {notice && <p className="rounded-xl bg-white/[0.04] p-3 text-xs text-zinc-400">{t('notReady')}</p>}
        </form>
      </div>
      <div className="absolute bottom-6">
        <LanguageSwitcher />
      </div>
    </div>
  )
}
