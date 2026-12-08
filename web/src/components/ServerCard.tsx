import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useQuery, type Item } from '../lib/api'
import { bytes } from '../lib/format'
import type { Resources, Server } from '../lib/types'
import { Badge } from './ui'
import { Slot } from '../extensions/Slot'

export function stateTone(state?: string) {
  switch (state) {
    case 'running':
      return 'green' as const
    case 'starting':
    case 'stopping':
      return 'amber' as const
    default:
      return 'zinc' as const
  }
}

export function ServerCard({ server }: { server: Server }) {
  const { t } = useTranslation(['dashboard', 'server'])
  const blocked = server.is_suspended || server.is_installing || server.is_transferring || server.is_node_under_maintenance
  const res = useQuery<Item<Resources>>(blocked ? null : `/api/client/servers/${server.identifier}/resources`, { interval: 15000 })
  const r = res.data?.attributes
  const alloc = server.relationships?.allocations?.data.find((a) => a.attributes.is_default)?.attributes
  const state = r?.current_state ?? (res.error ? 'unknown' : undefined)

  let badge = <Badge tone={stateTone(state)}>{state ? t(`server:state.${state as 'running'}`, { defaultValue: state }) : '…'}</Badge>
  if (server.is_suspended) badge = <Badge tone="red">{t('server:status.suspended')}</Badge>
  else if (server.is_installing) badge = <Badge tone="amber">{t('server:status.installing')}</Badge>
  else if (server.is_transferring) badge = <Badge tone="amber">{t('server:status.transferring')}</Badge>
  else if (server.is_node_under_maintenance) badge = <Badge tone="amber">{t('server:status.maintenance')}</Badge>

  return (
    <Link to={`/server/${server.identifier}`} className="glass group block rounded-2xl p-5 transition hover:border-ember-500/40 hover:bg-white/[0.05]">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h3 className="truncate font-medium text-white group-hover:text-ember-400">{server.name}</h3>
          <p className="mt-0.5 truncate font-mono text-xs text-zinc-500">
            {alloc ? `${alloc.ip_alias ?? alloc.ip}:${alloc.port}` : server.identifier}
          </p>
        </div>
        {badge}
      </div>
      {server.description && <p className="mt-3 line-clamp-2 text-sm text-zinc-400">{server.description}</p>}
      <dl className="mt-4 grid grid-cols-3 gap-2 text-xs">
        <div>
          <dt className="text-zinc-500">{t('server:stats.cpu')}</dt>
          <dd className="mt-0.5 text-zinc-200 tabular-nums">
            {r ? `${r.resources.cpu_absolute.toFixed(1)}%` : '–'}
            {server.limits.cpu ? <span className="text-zinc-500"> / {server.limits.cpu}%</span> : null}
          </dd>
        </div>
        <div>
          <dt className="text-zinc-500">{t('server:stats.memory')}</dt>
          <dd className="mt-0.5 text-zinc-200 tabular-nums">{r ? bytes(r.resources.memory_bytes) : '–'}</dd>
        </div>
        <div>
          <dt className="text-zinc-500">{t('server:stats.disk')}</dt>
          <dd className="mt-0.5 text-zinc-200 tabular-nums">{r ? bytes(r.resources.disk_bytes) : '–'}</dd>
        </div>
      </dl>
      <Slot name="dashboard.serverCard" server={server} />
    </Link>
  )
}
