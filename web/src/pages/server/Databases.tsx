import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, Card, ConfirmButton, Copyable, Empty, ErrorText, Field, Input, Loading, Modal, Table, Td } from '../../components/ui'
import { api, useAction, useQuery, type List } from '../../lib/api'
import { useServer } from './context'

interface Database {
  id: string
  host: { address: string; port: number }
  name: string
  username: string
  connections_from: string
  max_connections: number
  relationships?: { password?: { attributes: { password: string } } }
}

export function Databases() {
  const { t } = useTranslation('server')
  const { base, server, can } = useServer()
  const q = useQuery<List<Database>>(`${base}/databases?include=password`)
  const [creating, setCreating] = useState(false)
  const [form, setForm] = useState({ database: '', remote: '%' })
  const a = useAction()
  const list = q.data?.data.map((d) => d.attributes) ?? []
  const max = server.feature_limits.databases
  const limit = max ?? '∞'

  return (
    <Card
      title={t('databases.title', { count: list.length, limit })}
      actions={
        can('database.create') && (
          <Button size="sm" variant="primary" disabled={list.length >= (max ?? Infinity)} onClick={() => setCreating(true)}>
            {t('databases.create')}
          </Button>
        )
      }
    >
      <ErrorText>{q.error?.message}</ErrorText>
      {q.loading && !q.data ? (
        <Loading />
      ) : list.length === 0 ? (
        <Empty title={t('databases.empty')} />
      ) : (
        <Table head={[t('databases.name'), t('databases.endpoint'), t('databases.username'), t('databases.password'), t('databases.from'), '']}>
          {list.map((d) => (
            <tr key={d.id}>
              <Td className="font-medium text-zinc-100">{d.name}</Td>
              <Td>
                <Copyable value={`${d.host.address}:${d.host.port}`} />
              </Td>
              <Td>
                <Copyable value={d.username} />
              </Td>
              <Td>{d.relationships?.password ? <Copyable value={d.relationships.password.attributes.password} /> : '••••••'}</Td>
              <Td className="font-mono text-xs text-zinc-400">{d.connections_from}</Td>
              <Td className="text-end whitespace-nowrap">
                <div className="flex justify-end gap-1">
                  {can('database.update') && (
                    <ConfirmButton
                      variant="secondary"
                      label={t('databases.rotate')}
                      title={t('databases.rotate')}
                      body={t('databases.rotateBody')}
                      onConfirm={async () => (await api.post(`${base}/databases/${d.id}/rotate-password`), await q.reload())}
                    />
                  )}
                  {can('database.delete') && (
                    <ConfirmButton
                      label={t('ui.delete', { ns: 'common' })}
                      title={t('databases.deleteTitle')}
                      body={t('databases.deleteBody', { name: d.name })}
                      onConfirm={async () => (await api.del(`${base}/databases/${d.id}`), await q.reload())}
                    />
                  )}
                </div>
              </Td>
            </tr>
          ))}
        </Table>
      )}
      <Modal open={creating} title={t('databases.create')} onClose={() => setCreating(false)}>
        <form
          className="space-y-4"
          onSubmit={async (e) => {
            e.preventDefault()
            if (await a.run(() => api.post(`${base}/databases`, form))) {
              setCreating(false)
              setForm({ database: '', remote: '%' })
              await q.reload()
            }
          }}
        >
          <Field label={t('databases.name')} hint={t('databases.nameHint')}>
            <Input autoFocus value={form.database} onChange={(e) => setForm({ ...form, database: e.target.value })} />
          </Field>
          <Field label={t('databases.from')} hint={t('databases.fromHint')}>
            <Input value={form.remote} onChange={(e) => setForm({ ...form, remote: e.target.value })} />
          </Field>
          <ErrorText>{a.error}</ErrorText>
          <div className="flex justify-end">
            <Button type="submit" variant="primary" busy={a.busy}>
              {t('databases.create')}
            </Button>
          </div>
        </form>
      </Modal>
    </Card>
  )
}
