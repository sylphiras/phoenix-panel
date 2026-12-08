import { Suspense, useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router'
import { useTranslation } from 'react-i18next'
import { HealthBadge } from './HealthBadge'
import { LanguageSwitcher } from './LanguageSwitcher'
import { Logo } from './Logo'
import { logout } from '../lib/auth'
import { UserProvider, useUser } from '../lib/user'
import { useSite } from '../lib/site'
import { Loading } from './ui'
import { Slot } from '../extensions/Slot'
import { extensionPath, useExtensionRoutes } from '../extensions/registry'

const linkClass = ({ isActive }: { isActive: boolean }) =>
  `flex items-center gap-3 rounded-xl px-3 py-2 text-sm transition-colors ${
    isActive
      ? 'bg-white/[0.06] text-white shadow-[inset_2px_0_0] shadow-ember-500'
      : 'text-zinc-400 hover:bg-white/[0.03] hover:text-zinc-200'
  }`

const icons = {
  dashboard: 'M3 12l9-9 9 9M5 10v10h14V10',
  account: 'M12 12a4 4 0 100-8 4 4 0 000 8zm-7 9a7 7 0 0114 0',
  admin: 'M12 3l8 4v5c0 5-3.5 8-8 9-4.5-1-8-4-8-9V7l8-4z',
  extension: 'M4 7h4V4h4v3h4v4h3v4h-3v5H4v-5h3v-4H4z',
}

function Icon({ d }: { d: string }) {
  return (
    <svg viewBox="0 0 24 24" className="size-4" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round">
      <path d={d} />
    </svg>
  )
}

function Sidebar({ onNavigate }: { onNavigate?: () => void }) {
  const { t } = useTranslation()
  const { user } = useUser()
  const extRoutes = useExtensionRoutes('dashboard').filter(({ route }) => route.name && (!route.adminOnly || user?.admin))
  return (
    <>
      <div className="px-2 py-3">
        <Logo />
      </div>
      <Slot name="navigation.before" />
      <nav className="mt-6 flex flex-1 flex-col gap-1" onClick={onNavigate}>
        <NavLink to="/" end className={linkClass}>
          <Icon d={icons.dashboard} />
          {t('nav.dashboard')}
        </NavLink>
        <NavLink to="/account" className={linkClass}>
          <Icon d={icons.account} />
          {t('nav.account')}
        </NavLink>
        {user?.admin && (
          <NavLink to="/admin" className={linkClass}>
            <Icon d={icons.admin} />
            {t('nav.admin')}
          </NavLink>
        )}
        {extRoutes.map(({ ext, route }) => (
          <NavLink key={`${ext.identifier}/${route.path}`} to={extensionPath('', ext.identifier, route.path)} end={route.path.replace(/\/+/g, '') === ''} className={linkClass}>
            <Icon d={icons.extension} />
            {route.name}
          </NavLink>
        ))}
        <Slot name="navigation.items" />
      </nav>
      <Slot name="navigation.after" />
      <div className="flex flex-col gap-3 px-2">
        {user && (
          <div className="min-w-0 text-xs">
            <p className="truncate text-zinc-200">{user.username}</p>
            <p className="truncate text-zinc-500">{user.email}</p>
          </div>
        )}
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
    </>
  )
}

function DemoBanner() {
  const { t } = useTranslation()
  const site = useSite()
  if (!site?.demo) return null
  return <div className="border-b border-ember-500/30 bg-ember-500/10 px-4 py-2 text-center text-xs text-zinc-200">{t('demoBanner')}</div>
}

export function Layout() {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const location = useLocation()
  return (
    <UserProvider>
      <div className="flex min-h-screen">
        <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-e border-white/[0.06] bg-ink-950/60 p-4 md:flex">
          <Sidebar />
        </aside>
        {open && (
          <div className="fixed inset-0 z-40 bg-black/60 md:hidden" onClick={() => setOpen(false)}>
            <aside className="flex h-full w-64 flex-col bg-ink-950 p-4" onClick={(e) => e.stopPropagation()}>
              <Sidebar onNavigate={() => setOpen(false)} />
            </aside>
          </div>
        )}
        <div className="flex min-w-0 flex-1 flex-col">
          <DemoBanner />
          <div className="flex items-center gap-3 border-b border-white/[0.06] px-4 py-3 md:hidden">
            <button type="button" aria-label={t('nav.menu')} className="text-zinc-300" onClick={() => setOpen(true)}>
              ☰
            </button>
            <Logo />
          </div>
          <main key={location.pathname.split('/').slice(0, 3).join('/')} className="flex-1 px-4 py-8 md:px-10">
            <Suspense fallback={<Loading />}>
              <Outlet />
            </Suspense>
          </main>
        </div>
      </div>
    </UserProvider>
  )
}
