import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Card, Empty, ErrorText, Loading } from '../../components/ui'
import { useQuery, type List } from '../../lib/api'
import { A, type Egg, type Nest } from './common'

export function AdminNests() {
  const { t } = useTranslation('admin')
  const q = useQuery<List<Nest>>(`${A}/nests?per_page=100`)
  const [open, setOpen] = useState<number>()
  const list = q.data?.data.map((d) => d.attributes) ?? []
  return (
    <div className="space-y-4">
      <p className="text-sm text-zinc-400">{t('nests.hint')}</p>
      <ErrorText>{q.error?.message}</ErrorText>
      {q.loading && !q.data ? (
        <Loading />
      ) : list.length === 0 ? (
        <Card>
          <Empty title={t('nests.empty')} />
        </Card>
      ) : (
        list.map((n) => (
          <Card
            key={n.id}
            title={
              <button type="button" className="text-start hover:text-ember-400" onClick={() => setOpen(open === n.id ? undefined : n.id)}>
                {n.name} <span className="ms-2 text-xs font-normal text-zinc-500">{n.author}</span>
              </button>
            }
          >
            <p className="text-sm text-zinc-400">{n.description}</p>
            {open === n.id && <Eggs nest={n.id} />}
          </Card>
        ))
      )}
    </div>
  )
}

function Eggs({ nest }: { nest: number }) {
  const { t } = useTranslation('admin')
  const q = useQuery<List<Egg>>(`${A}/nests/${nest}/eggs?include=variables`)
  if (!q.data) return <Loading />
  return (
    <div className="mt-4 grid gap-3 md:grid-cols-2">
      {q.data.data.map(({ attributes: e }) => (
        <div key={e.id} className="rounded-xl border border-white/[0.06] p-4">
          <p className="font-medium text-zinc-100">{e.name}</p>
          <p className="mt-1 line-clamp-2 text-xs text-zinc-500">{e.description}</p>
          <p className="mt-3 text-xs text-zinc-500">{t('nests.startup')}</p>
          <p className="truncate font-mono text-xs text-zinc-300" title={e.startup}>
            {e.startup}
          </p>
          <p className="mt-2 text-xs text-zinc-500">{t('nests.variables', { count: e.relationships?.variables?.data.length ?? 0 })}</p>
        </div>
      ))}
    </div>
  )
}
