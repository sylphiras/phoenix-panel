import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { AuthCard, buttonClass, FormMessage, inputClass } from '../components/AuthCard'
import { checkpoint, login, type LoginResult } from '../lib/auth'
import { recaptchaToken } from '../lib/recaptcha'

function finish(result: LoginResult) {
  if (result.complete) {
    // A full page load picks up the new session everywhere.
    window.location.assign(result.intended || '/')
  }
}

export function Login() {
  const { t } = useTranslation(['auth', 'common'])
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [token, setToken] = useState<string>()
  const [recovery, setRecovery] = useState(false)

  const run = async (fn: () => Promise<void>) => {
    setBusy(true)
    setError(undefined)
    try {
      await fn()
    } catch (e) {
      setError(e instanceof Error ? e.message : t('common:errors.generic'))
    } finally {
      setBusy(false)
    }
  }

  const onLogin = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    void run(async () => {
      const result = await login(String(form.get('user')), String(form.get('password')), await recaptchaToken())
      if (result.complete) finish(result)
      else setToken(result.confirmation_token)
    })
  }

  const onCheckpoint = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const code = String(new FormData(e.currentTarget).get('code')).trim()
    void run(async () => finish(await checkpoint(token!, code, recovery)))
  }

  if (token) {
    return (
      <AuthCard title={t('checkpoint.title')} subtitle={t(recovery ? 'checkpoint.recoveryHelp' : 'checkpoint.codeHelp')}>
        <form className="mt-6 flex flex-col gap-4" onSubmit={onCheckpoint}>
          <label className="flex flex-col gap-1.5 text-sm text-zinc-300">
            {t(recovery ? 'checkpoint.recovery' : 'checkpoint.code')}
            <input
              key={String(recovery)}
              className={`${inputClass} font-mono tracking-widest`}
              name="code"
              autoComplete="one-time-code"
              inputMode={recovery ? 'text' : 'numeric'}
              pattern={recovery ? undefined : '[0-9]{6}'}
              maxLength={recovery ? 64 : 6}
              autoFocus
              required
            />
          </label>
          <button type="submit" className={buttonClass} disabled={busy}>
            {t('checkpoint.submit')}
          </button>
          {error && <FormMessage kind="error">{error}</FormMessage>}
          <button type="button" className="text-xs text-ember-400 hover:text-ember-500" onClick={() => setRecovery(!recovery)}>
            {t(recovery ? 'checkpoint.useCode' : 'checkpoint.useRecovery')}
          </button>
        </form>
      </AuthCard>
    )
  }

  return (
    <AuthCard title={t('title')} subtitle={t('subtitle')}>
      <form className="mt-6 flex flex-col gap-4" onSubmit={onLogin}>
        <label className="flex flex-col gap-1.5 text-sm text-zinc-300">
          {t('username')}
          <input className={inputClass} name="user" autoComplete="username" autoFocus required />
        </label>
        <label className="flex flex-col gap-1.5 text-sm text-zinc-300">
          <span className="flex justify-between">
            {t('password')}
            <Link to="/auth/password" className="text-ember-400 hover:text-ember-500">
              {t('forgot')}
            </Link>
          </span>
          <input className={inputClass} name="password" type="password" autoComplete="current-password" required />
        </label>
        <button type="submit" className={buttonClass} disabled={busy}>
          {busy ? t('working') : t('submit')}
        </button>
        {error && <FormMessage kind="error">{error}</FormMessage>}
      </form>
    </AuthCard>
  )
}
