import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { AuthCard, buttonClass, FormMessage, inputClass } from '../components/AuthCard'
import { resetPassword } from '../lib/auth'

export function ResetPassword() {
  const { t } = useTranslation(['auth', 'common'])
  const { token = '' } = useParams()
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const email = params.get('email') ?? ''

  const onSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    setBusy(true)
    setError(undefined)
    try {
      const res = await resetPassword(token, email, String(form.get('password')), String(form.get('password_confirmation')))
      if (res.send_to_login) navigate('/auth/login')
      else window.location.assign(res.redirect_to || '/')
    } catch (err) {
      setError(err instanceof Error ? err.message : t('common:errors.generic'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <AuthCard title={t('resetPage.title')} subtitle={t('resetPage.help')}>
      <form className="mt-6 flex flex-col gap-4" onSubmit={onSubmit}>
        <input className={`${inputClass} opacity-70`} value={email} readOnly aria-label={t('forgotPage.email')} />
        <label className="flex flex-col gap-1.5 text-sm text-zinc-300">
          {t('resetPage.newPassword')}
          <input className={inputClass} name="password" type="password" minLength={8} autoComplete="new-password" autoFocus required />
        </label>
        <label className="flex flex-col gap-1.5 text-sm text-zinc-300">
          {t('resetPage.confirm')}
          <input className={inputClass} name="password_confirmation" type="password" minLength={8} autoComplete="new-password" required />
        </label>
        <button type="submit" className={buttonClass} disabled={busy}>
          {t('resetPage.submit')}
        </button>
        {error && <FormMessage kind="error">{error}</FormMessage>}
        <Link to="/auth/login" className="text-center text-xs text-ember-400 hover:text-ember-500">
          {t('backToLogin')}
        </Link>
      </form>
    </AuthCard>
  )
}
