import { createContext, useContext } from 'react'
import type { Server } from '../../lib/types'

export interface ServerCtx {
  server: Server
  permissions: string[]
  isOwner: boolean
  reload: () => Promise<void>
  /** /api/client/servers/{identifier} */
  base: string
}

export const ServerContext = createContext<ServerCtx | null>(null)

export function useServer(): ServerCtx & { can: (permission: string) => boolean } {
  const ctx = useContext(ServerContext)
  if (!ctx) throw new Error('useServer outside a server page')
  const can = (p: string) =>
    ctx.permissions.includes('*') || ctx.permissions.includes(p) || ctx.permissions.includes(`${p.split('.')[0]}.*`)
  return { ...ctx, can }
}
