import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

type Health = 'checking' | 'ok' | 'degraded' | 'unreachable'

const styles: Record<Health, string> = {
  checking: 'bg-zinc-500',
  ok: 'bg-emerald-400 shadow-[0_0_12px] shadow-emerald-400/60',
  degraded: 'bg-amber-400',
  unreachable: 'bg-rose-500',
}

/** Shows whether the panel backend and its database respond. */
export function HealthBadge() {
  const { t } = useTranslation()
  const [health, setHealth] = useState<Health>('checking')

  useEffect(() => {
    const controller = new AbortController()
    const check = async () => {
      try {
        const res = await fetch('/api/phoenix/health', { signal: controller.signal })
        const body = (await res.json()) as { status?: string }
        setHealth(body.status === 'ok' ? 'ok' : 'degraded')
      } catch (err) {
        if (!controller.signal.aborted) setHealth('unreachable')
        void err
      }
    }
    void check()
    const id = setInterval(check, 30_000)
    return () => {
      controller.abort()
      clearInterval(id)
    }
  }, [])

  const label = {
    checking: t('status.checking'),
    ok: t('status.panelHealthy'),
    degraded: t('status.panelDegraded'),
    unreachable: t('status.panelUnreachable'),
  }[health]

  return (
    <span className="inline-flex items-center gap-2 text-xs text-zinc-400" role="status">
      <span className={`size-2 rounded-full ${styles[health]}`} />
      {label}
    </span>
  )
}
