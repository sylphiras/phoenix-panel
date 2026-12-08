import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { NodeHealth } from '../components/NodeHealth'
import { ServerCard } from '../components/ServerCard'
import { Empty, ErrorText, Input, Loading, PageHeader, Pager, Toggle } from '../components/ui'
import { qs, useQuery, type List } from '../lib/api'
import type { Server } from '../lib/types'
import { useUser } from '../lib/user'
import { Slot } from '../extensions/Slot'

export function Dashboard() {
  const { t } = useTranslation('dashboard')
  const { user } = useUser()
  const [page, setPage] = useState(1)
  const [search, setSearch] = useState('')
  const [all, setAll] = useState(false)
  const q = useQuery<List<Server>>(
    `/api/client${qs({ page, per_page: 24, 'filter[*]': search.trim() || undefined, type: all ? 'admin-all' : undefined, include: 'allocations' })}`,
  )
  const servers = q.data?.data.map((d) => d.attributes) ?? []
  const pagination = q.data?.meta?.pagination

  return (
    <div className="mx-auto max-w-6xl">
      <PageHeader
        title={user ? t('greetingName', { name: user.first_name || user.username }) : t('greeting')}
        subtitle={t('subtitle')}
        actions={
          <>
            {user?.admin && <Toggle checked={all} onChange={(v) => (setAll(v), setPage(1))} label={t('showAll')} />}
            <Input
              type="search"
              placeholder={t('search')}
              value={search}
              onChange={(e) => (setSearch(e.target.value), setPage(1))}
              className="sm:max-w-xs"
            />
          </>
        }
      />
      <Slot name="dashboard.before" />
      <NodeHealth />
      <ErrorText>{q.error?.message}</ErrorText>
      {q.loading && !q.data ? (
        <Loading />
      ) : servers.length === 0 ? (
        <div className="glass rounded-2xl">
          <Empty title={t('empty.title')} body={t('empty.body')} />
        </div>
      ) : (
        <>
          <p className="mb-3 text-xs text-zinc-500">{t('serverCount', { count: pagination?.total ?? servers.length })}</p>
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {servers.map((s) => (
              <ServerCard key={s.uuid} server={s} />
            ))}
          </div>
          <Pager page={page} pages={pagination?.total_pages ?? 1} onPage={setPage} />
        </>
      )}
      <Slot name="dashboard.after" />
    </div>
  )
}
