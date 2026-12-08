// The places in Phoenix's pages where extensions can add components. They
// follow Blueprint's Components.yml injection points, named for Phoenix's
// own layout. Props each slot passes are listed with it.
import type { Server } from '../lib/types'

/** Slots without props. */
export type NoProps = object

/** Props of the slots inside a server's pages. */
export interface ServerSlotProps {
  server: Server
  permissions: string[]
  can: (permission: string) => boolean
}

export interface SlotProps {
  // Navigation (the sidebar on every logged-in page).
  'navigation.before': NoProps
  'navigation.items': NoProps
  'navigation.after': NoProps

  // Login, password reset and other auth pages.
  'auth.before': NoProps
  'auth.after': NoProps

  // Server list.
  'dashboard.before': NoProps
  'dashboard.after': NoProps
  'dashboard.serverCard': { server: Server }

  // Server pages. "server.header" sits next to the server name, the
  // console slots around the power buttons and stats.
  'server.header': ServerSlotProps
  'server.tabs.before': ServerSlotProps
  'server.console.powerButtons': ServerSlotProps
  'server.console.before': ServerSlotProps
  'server.console.after': ServerSlotProps
  'server.files.before': ServerSlotProps
  'server.files.after': ServerSlotProps
  'server.databases.before': ServerSlotProps
  'server.databases.after': ServerSlotProps
  'server.schedules.before': ServerSlotProps
  'server.schedules.after': ServerSlotProps
  'server.users.before': ServerSlotProps
  'server.users.after': ServerSlotProps
  'server.backups.before': ServerSlotProps
  'server.backups.after': ServerSlotProps
  'server.network.before': ServerSlotProps
  'server.network.after': ServerSlotProps
  'server.startup.before': ServerSlotProps
  'server.startup.after': ServerSlotProps
  'server.settings.before': ServerSlotProps
  'server.settings.after': ServerSlotProps
  'server.activity.before': ServerSlotProps
  'server.activity.after': ServerSlotProps

  // Account pages.
  'account.overview.before': NoProps
  'account.overview.after': NoProps
  'account.api.before': NoProps
  'account.api.after': NoProps
  'account.ssh.before': NoProps
  'account.ssh.after': NoProps
  'account.activity.before': NoProps
  'account.activity.after': NoProps

  // Admin overview.
  'admin.overview.before': NoProps
  'admin.overview.after': NoProps
}

export type SlotName = keyof SlotProps

/** Server page names, as used in the "server.<page>.before/after" slots. */
export const serverPages = ['console', 'files', 'databases', 'schedules', 'users', 'backups', 'network', 'startup', 'settings', 'activity'] as const

/** Account page names, as used in the "account.<page>.before/after" slots. */
export const accountPages = ['overview', 'api', 'ssh', 'activity'] as const
