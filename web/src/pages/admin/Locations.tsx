import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, Card, ConfirmButton, Empty, ErrorText, Field, Input, Loading, Modal, Table, Td } from '../../components/ui'
import { api, useAction, useQuery, type List } from '../../lib/api'
import { A, type Location } from './common'

export function AdminLocations() {
  const { t } = useTranslation('admin')
  const q = useQuery<List<Location>>(`${A}/locations?per_page=100`)
  const [editing, setEditing] = useState<Location | 'new'>()
  const list = q.data?.data.map((d) => d.attributes) ?? []
  return (
    <Card
      title={t('locations.title')}
      actions={
        <Button size="sm" variant="primary" onClick={() => setEditing('new')}>
          {t('locations.create')}
        </Button>
      }
    >
      <ErrorText>{q.error?.message}</ErrorText>
      {q.loading && !q.data ? (
        <Loading />
      ) : list.length === 0 ? (
        <Empty title={t('locations.empty')} />
      ) : (
        <Table head={[t('locations.short'), t('locations.long'), '']}>
          {list.map((l) => (
            <tr key={l.id}>
              <Td className="font-mono text-zinc-100">{l.short}</Td>
              <Td className="text-zinc-400">{l.long}</Td>
              <Td className="text-end whitespace-nowrap">
                <div className="flex justify-end gap-1">
                  <Button size="sm" variant="ghost" onClick={() => setEditing(l)}>
                    {t('ui.edit', { ns: 'common' })}
                  </Button>
                  <ConfirmButton
                    label={t('ui.delete', { ns: 'common' })}
                    title={t('locations.deleteTitle')}
                    body={t('locations.deleteBody', { short: l.short })}
                    onConfirm={async () => (await api.del(`${A}/locations/${l.id}`), await q.reload())}
                  />
                </div>
              </Td>
            </tr>
          ))}
        </Table>
      )}
      {editing && <LocationModal location={editing === 'new' ? undefined : editing} onClose={() => setEditing(undefined)} onSaved={q.reload} />}
    </Card>
  )
}

function LocationModal({ location, onClose, onSaved }: { location?: Location; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t } = useTranslation('admin')
  const [short, setShort] = useState(location?.short ?? '')
  const [long, setLong] = useState(location?.long ?? '')
  const a = useAction()
  return (
    <Modal open title={location ? t('locations.edit') : t('locations.create')} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={async (e) => {
          e.preventDefault()
          const body = { short, long }
          if (await a.run(() => (location ? api.patch(`${A}/locations/${location.id}`, body) : api.post(`${A}/locations`, body)))) {
            await onSaved()
            onClose()
          }
        }}
      >
        <Field label={t('locations.short')} hint={t('locations.shortHint')}>
          <Input autoFocus value={short} onChange={(e) => setShort(e.target.value)} />
        </Field>
        <Field label={t('locations.long')}>
          <Input value={long} onChange={(e) => setLong(e.target.value)} />
        </Field>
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
