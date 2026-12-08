import { NavLink, Outlet } from 'react-router'
import { useTranslation } from 'react-i18next'
import { HealthBadge } from './HealthBadge'
import { LanguageSwitcher } from './LanguageSwitcher'
import { Logo } from './Logo'
import { logout } from '../lib/auth'

const linkClass = ({ isActive }: { isActive: boolean }) =>
  `flex items-center gap-3 rounded-xl px-3 py-2 text-sm transition-colors ${
    isActive
      ? 'bg-white/[0.06] text-white shadow-[inset_2px_0_0] shadow-ember-500'
      : 'text-zinc-400 hover:bg-white/[0.03] hover:text-zinc-200'
  }`

export function Layout() {
  const { t } = useTranslation()
  return (
    <div className="flex min-h-screen">
      <aside className="sticky top-0 hidden h-screen w-64 shrink-0 flex-col border-e border-white/[0.06] bg-ink-950/60 p-4 md:flex">
        <div className="px-2 py-3">
          <Logo />
        </div>
        <nav className="mt-6 flex flex-1 flex-col gap-1">
          <NavLink to="/" end className={linkClass}>
            {t('nav.dashboard')}
          </NavLink>
          <NavLink to="/account" className={linkClass}>
            {t('nav.account')}
          </NavLink>
          <NavLink to="/admin" className={linkClass}>
            {t('nav.admin')}
          </NavLink>
        </nav>
        <div className="flex flex-col gap-3 px-2">
          <HealthBadge />
          <LanguageSwitcher />
          <button
            type="button"
            className="rounded-xl px-3 py-2 text-start text-sm text-zinc-400 transition-colors hover:bg-white/[0.03] hover:text-zinc-200"
            onClick={() => void logout().finally(() => window.location.assign('/auth/login'))}
          >
            {t('nav.signOut')}
          </button>
        </div>
      </aside>
      <main className="flex-1 px-6 py-8 md:px-10">
        <Outlet />
      </main>
    </div>
  )
}
