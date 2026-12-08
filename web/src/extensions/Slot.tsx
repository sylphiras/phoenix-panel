import { Component, Fragment, useContext, type ComponentType, type ErrorInfo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useParams } from 'react-router'
import { ErrorText, Loading } from '../components/ui'
import { useUser } from '../lib/user'
import { ServerContext } from '../pages/server/context'
import { useExtensionRoutes, useExtensions, type RouteArea } from './registry'
import type { SlotName, SlotProps } from './slots'

/** Keeps one extension's crash from taking the page down. */
export class ExtensionBoundary extends Component<{ id: string; children: ReactNode }, { failed: boolean }> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error(`[phoenix] extension "${this.props.id}" crashed:`, error, info.componentStack)
  }

  render() {
    return this.state.failed ? null : this.props.children
  }
}

/** Renders every extension component registered for a slot. */
export function Slot<K extends SlotName>({ name, ...props }: { name: K } & SlotProps[K]) {
  const { extensions } = useExtensions()
  const parts = extensions.flatMap((ext) => {
    const C = ext.definition.slots?.[name] as ComponentType<SlotProps[K]> | undefined
    return C ? [{ id: ext.identifier, C }] : []
  })
  if (parts.length === 0) return null
  return (
    <>
      {parts.map(({ id, C }) => (
        <ExtensionBoundary key={id} id={id}>
          <C {...(props as unknown as SlotProps[K])} />
        </ExtensionBoundary>
      ))}
    </>
  )
}

/**
 * The element of the ext/:ext/* routes: finds the extension page whose
 * path is the longest match of the rest of the URL.
 */
export function ExtensionPage({ area }: { area: RouteArea }) {
  const { t } = useTranslation()
  const { ext: id = '', '*': rest = '' } = useParams()
  const { ready } = useExtensions()
  const { user } = useUser()
  const routes = useExtensionRoutes(area).filter((r) => r.ext.identifier === id)
  const server = useContext(ServerContext)
  if (!ready || (!user && routes.some((r) => r.route.adminOnly))) return <Loading />
  const want = rest.replace(/^\/+|\/+$/g, '')
  const match = routes
    .map((r) => ({ ...r, path: r.route.path.replace(/^\/+|\/+$/g, '') }))
    .filter((r) => r.path === want || r.path === '' || want.startsWith(`${r.path}/`))
    .sort((a, b) => b.path.length - a.path.length)[0]
  if (!match) return <ErrorText>{t('extensions.pageMissing')}</ErrorText>
  if (match.route.adminOnly && !user?.admin) return <Navigate to="/" replace />
  const perms = server?.permissions ?? []
  const perm = match.route.permission
  const allowed = !perm || perms.includes('*') || perms.includes(perm) || perms.includes(`${perm.split('.')[0]}.*`)
  if (area === 'server' && !allowed) return <ErrorText>{t('extensions.forbidden')}</ErrorText>
  const C = match.route.component
  return (
    <ExtensionBoundary key={`${id}/${match.path}`} id={id}>
      <Fragment>
        <C />
      </Fragment>
    </ExtensionBoundary>
  )
}
