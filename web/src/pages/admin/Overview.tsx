import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Card } from '../../components/ui'
import { useQuery, type List } from '../../lib/api'
import { A } from './common'

function Stat({ label, url, to }: { label: string; url: string; to: string }) {
  const q = useQuery<List<unknown>>(`${url}?per_page=1`)
  return (
    <Link to={to} className="glass block rounded-2xl p-5 transition hover:border-ember-500/40">
      <p className="text-xs tracking-wide text-zinc-500 uppercase">{label}</p>
      <p className="mt-2 text-2xl font-semibold text-white tabular-nums">{q.data?.meta?.pagination?.total ?? '–'}</p>
    </Link>
  )
}

export function AdminOverview() {
  const { t } = useTranslation('admin')
  const meta = useQuery<{ version: string }>('/api/phoenix/meta')
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <Stat label={t('tabs.servers')} url={`${A}/servers`} to="/admin/servers" />
        <Stat label={t('tabs.users')} url={`${A}/users`} to="/admin/users" />
        <Stat label={t('tabs.nodes')} url={`${A}/nodes`} to="/admin/nodes" />
        <Stat label={t('tabs.locations')} url={`${A}/locations`} to="/admin/locations" />
        <Stat label={t('tabs.nests')} url={`${A}/nests`} to="/admin/nests" />
      </div>
      <Card title={t('overview.system')}>
        <dl className="grid gap-4 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-xs text-zinc-500">{t('overview.version')}</dt>
            <dd className="font-mono text-zinc-200">{meta.data?.version ?? '–'}</dd>
          </div>
          <div>
            <dt className="text-xs text-zinc-500">{t('overview.compat')}</dt>
            <dd className="text-zinc-200">{t('overview.compatBody')}</dd>
          </div>
        </dl>
      </Card>
    </div>
  )
}
