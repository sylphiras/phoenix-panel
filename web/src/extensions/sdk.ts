// What an extension's script receives. The script is an ES module whose
// default export is called once with this object and returns the
// extension's definition:
//
//   export default function (phoenix) {
//     const { React, ui } = phoenix
//     const h = React.createElement
//     return {
//       slots: { 'dashboard.before': () => h(ui.Card, { title: 'Hi' }, phoenix.extension.settings.greeting) },
//     }
//   }
//
// Extensions get Phoenix's own React, router, UI kit and API helpers, so
// they look like the rest of the panel and must not bundle React.
import * as React from 'react'
import * as jsxRuntime from 'react/jsx-runtime'
import { Link, NavLink, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { useContext, type ComponentType } from 'react'
import i18n from 'i18next'
import { useTranslation } from 'react-i18next'
import * as ui from '../components/ui'
import { api, qs, useAction, useQuery } from '../lib/api'
import { HttpError, request, requestRaw } from '../lib/http'
import * as format from '../lib/format'
import { useUser } from '../lib/user'
import { ServerContext } from '../pages/server/context'
import type { SlotName, SlotProps } from './slots'

/** A page an extension adds. */
export interface ExtensionRoute {
  /** Path below the extension's base URL; "" is its index page. */
  path: string
  /** Label of the navigation link. Routes without a name get no link. */
  name?: string
  component: ComponentType
  /** Only root admins see the link and may open the page. */
  adminOnly?: boolean
  /** Server pages only: the subuser permission needed, e.g. "file.read". */
  permission?: string
}

/** What an extension's default export returns. */
export interface ExtensionDefinition {
  /** Components shown in the panel's slots. */
  slots?: { [K in SlotName]?: ComponentType<SlotProps[K]> }
  routes?: {
    /** Pages at /ext/<identifier>/<path>, linked from the sidebar. */
    dashboard?: ExtensionRoute[]
    /** Pages at /account/ext/<identifier>/<path>, shown as account tabs. */
    account?: ExtensionRoute[]
    /** Pages at /server/<id>/ext/<identifier>/<path>, shown as server tabs. */
    server?: ExtensionRoute[]
  }
  /** Shown on the extension's admin page, below its settings. */
  admin?: ComponentType
}

export interface ExtensionInfo {
  identifier: string
  name: string
  version: string
  /** Public settings from extension.yml, as the admin saved them. */
  settings: Record<string, unknown>
  /** URL of a file in the extension's web/ folder. */
  asset: (path: string) => string
}

/** useServer without the throw: null outside a server page. */
function useServerOptional() {
  const ctx = useContext(ServerContext)
  if (!ctx) return null
  const can = (p: string) => ctx.permissions.includes('*') || ctx.permissions.includes(p) || ctx.permissions.includes(`${p.split('.')[0]}.*`)
  return { ...ctx, can }
}

export const SDK_VERSION = 1

export function createSdk(extension: ExtensionInfo) {
  return {
    /** Bumped when something an extension relies on changes incompatibly. */
    sdkVersion: SDK_VERSION,
    React,
    /** react/jsx-runtime, for scripts compiled with the automatic JSX transform. */
    jsx: jsxRuntime,
    router: { Link, NavLink, useLocation, useNavigate, useParams, useSearchParams },
    /** Phoenix's UI components (Button, Card, Input, Modal, Table, ...). */
    ui,
    /** JSON requests to the panel with the session and CSRF token. */
    api: { ...api, request, requestRaw, qs, useQuery, useAction, HttpError },
    hooks: { useUser, useServer: useServerOptional, useTranslation },
    /** bytes(), dateTime(), relative(), uptime() and friends. */
    format,
    /** The i18next instance; add translations with i18n.addResourceBundle. */
    i18n,
    extension,
  }
}

export type PhoenixSdk = ReturnType<typeof createSdk>
