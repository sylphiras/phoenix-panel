import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { AuthCard, buttonClass, FormMessage, inputClass } from '../components/AuthCard'
import { requestPasswordReset } from '../lib/auth'
import { recaptchaToken } from '../lib/recaptcha'

export function ForgotPassword() {
  const { t } = useTranslation(['auth', 'common'])
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ kind: 'error' | 'success'; text: string }>()

  const onSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const email = String(new FormData(e.currentTarget).get('email'))
    setBusy(true)
    setMessage(undefined)
    try {
      setMessage({ kind: 'success', text: await requestPasswordReset(email, await recaptchaToken()) })
    } catch (err) {
      setMessage({ kind: 'error', text: err instanceof Error ? err.message : t('common:errors.generic') })
    } finally {
      setBusy(false)
    }
  }

  return (
    <AuthCard title={t('forgotPage.title')} subtitle={t('forgotPage.help')}>
      <form className="mt-6 flex flex-col gap-4" onSubmit={onSubmit}>
        <label className="flex flex-col gap-1.5 text-sm text-zinc-300">
          {t('forgotPage.email')}
          <input className={inputClass} name="email" type="email" autoComplete="email" autoFocus required />
        </label>
        <button type="submit" className={buttonClass} disabled={busy}>
          {t('forgotPage.submit')}
        </button>
        {message && <FormMessage kind={message.kind}>{message.text}</FormMessage>}
        <Link to="/auth/login" className="text-center text-xs text-ember-400 hover:text-ember-500">
          {t('backToLogin')}
        </Link>
      </form>
    </AuthCard>
  )
}
