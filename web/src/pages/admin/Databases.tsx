import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, Card, ConfirmButton, Empty, ErrorText, Field, Input, Loading, Modal, Select, Table, Td } from '../../components/ui'
import { api, useAction, useQuery, type List } from '../../lib/api'
import { A, P, type Data, type DatabaseHost, type Node } from './common'

interface HostDetail {
  host: DatabaseHost
  databases: { id: number; database: string; username: string; remote: string; server_id: number; server_name: string }[]
}

export function AdminDatabases() {
  const { t } = useTranslation('admin')
  const q = useQuery<Data<DatabaseHost[]>>(`${P}/databases`)
  const [editing, setEditing] = useState<DatabaseHost | 'new'>()
  const [viewing, setViewing] = useState<number>()
  const list = q.data?.data ?? []
  return (
    <Card
      title={t('databases.title')}
      actions={
        <Button size="sm" variant="primary" onClick={() => setEditing('new')}>
          {t('databases.create')}
        </Button>
      }
    >
      <p className="mb-4 text-sm text-zinc-400">{t('databases.hint')}</p>
      <ErrorText>{q.error?.message}</ErrorText>
      {q.loading && !q.data ? (
        <Loading />
      ) : list.length === 0 ? (
        <Empty title={t('databases.empty')} />
      ) : (
        <Table head={[t('databases.name'), t('databases.address'), t('databases.username'), t('databases.node'), t('databases.count'), '']}>
          {list.map((h) => (
            <tr key={h.id}>
              <Td className="text-zinc-100">{h.name}</Td>
              <Td className="font-mono text-xs">
                {h.host}:{h.port}
              </Td>
              <Td className="font-mono text-xs">{h.username}</Td>
              <Td className="text-zinc-400">{h.node_name ?? t('databases.anyNode')}</Td>
              <Td>
                <button type="button" className="text-ember-400 hover:underline" onClick={() => setViewing(h.id)}>
                  {h.databases_count}
                </button>
              </Td>
              <Td className="text-end whitespace-nowrap">
                <div className="flex justify-end gap-1">
                  <Button size="sm" variant="ghost" onClick={() => setEditing(h)}>
                    {t('ui.edit', { ns: 'common' })}
                  </Button>
                  <ConfirmButton
                    label={t('ui.delete', { ns: 'common' })}
                    title={t('databases.deleteTitle')}
                    body={t('databases.deleteBody', { name: h.name })}
                    onConfirm={async () => (await api.del(`${P}/databases/${h.id}`), await q.reload())}
                  />
                </div>
              </Td>
            </tr>
          ))}
        </Table>
      )}
      {editing && <HostModal host={editing === 'new' ? undefined : editing} onClose={() => setEditing(undefined)} onSaved={q.reload} />}
      {viewing && <HostDatabases id={viewing} onClose={() => setViewing(undefined)} />}
    </Card>
  )
}

function HostModal({ host, onClose, onSaved }: { host?: DatabaseHost; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t } = useTranslation('admin')
  const nodes = useQuery<List<Node>>(`${A}/nodes?per_page=100`)
  const [f, setF] = useState({
    name: host?.name ?? '',
    host: host?.host ?? '',
    port: String(host?.port ?? 3306),
    username: host?.username ?? '',
    password: '',
    node_id: host?.node ? String(host.node) : '',
  })
  const a = useAction()
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  return (
    <Modal open title={host ? t('databases.edit') : t('databases.create')} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={async (e) => {
          e.preventDefault()
          const body = { ...f, port: Number(f.port), node_id: f.node_id ? Number(f.node_id) : null }
          if (await a.run(() => (host ? api.patch(`${P}/databases/${host.id}`, body) : api.post(`${P}/databases`, body)))) {
            await onSaved()
            onClose()
          }
        }}
      >
        <Field label={t('databases.name')}>
          <Input autoFocus value={f.name} onChange={set('name')} />
        </Field>
        <div className="grid grid-cols-3 gap-4">
          <div className="col-span-2">
            <Field label={t('databases.host')}>
              <Input value={f.host} onChange={set('host')} />
            </Field>
          </div>
          <Field label={t('databases.port')}>
            <Input type="number" value={f.port} onChange={set('port')} />
          </Field>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('databases.username')}>
            <Input value={f.username} onChange={set('username')} autoComplete="off" />
          </Field>
          <Field label={t('databases.password')} hint={host ? t('databases.passwordKeep') : undefined}>
            <Input type="password" value={f.password} onChange={set('password')} autoComplete="new-password" />
          </Field>
        </div>
        <Field label={t('databases.linkedNode')} hint={t('databases.linkedNodeHint')}>
          <Select value={f.node_id} onChange={set('node_id')}>
            <option value="">{t('databases.anyNode')}</option>
            {nodes.data?.data.map(({ attributes: n }) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </Select>
        </Field>
        <p className="text-xs text-zinc-500">{t('databases.userHint')}</p>
        <ErrorText>{a.error}</ErrorText>
        <div className="flex justify-end">
          <Button type="submit" variant="primary" busy={a.busy}>
            {t('ui.save', { ns: 'common' })}
          </Button>
        </div>
      </form>
    </Modal>
  )
}

function HostDatabases({ id, onClose }: { id: number; onClose: () => void }) {
  const { t } = useTranslation('admin')
  const q = useQuery<Data<HostDetail>>(`${P}/databases/${id}`)
  return (
    <Modal open wide title={q.data?.data.host.name ?? t('databases.title')} onClose={onClose}>
      {!q.data ? (
        <Loading />
      ) : q.data.data.databases.length === 0 ? (
        <Empty title={t('databases.noDatabases')} />
      ) : (
        <Table head={[t('databases.database'), t('databases.username'), t('databases.remote'), t('databases.server')]}>
          {q.data.data.databases.map((d) => (
            <tr key={d.id}>
              <Td className="font-mono text-xs text-zinc-100">{d.database}</Td>
              <Td className="font-mono text-xs">{d.username}</Td>
              <Td className="font-mono text-xs">{d.remote}</Td>
              <Td>
                <a href={`/admin/servers/${d.server_id}`} className="text-ember-400 hover:underline">
                  {d.server_name}
                </a>
              </Td>
            </tr>
          ))}
        </Table>
      )}
    </Modal>
  )
}
