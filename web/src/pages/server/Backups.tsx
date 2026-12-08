import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge, Button, Card, ConfirmButton, Empty, ErrorText, Field, Input, Loading, Modal, Table, Td, Textarea, Toggle } from '../../components/ui'
import { api, useAction, useQuery, type Item, type List } from '../../lib/api'
import { bytes, dateTime } from '../../lib/format'
import { useServer } from './context'

interface Backup {
  uuid: string
  is_successful: boolean
  is_locked: boolean
  name: string
  ignored_files: string[]
  checksum: string | null
  bytes: number
  created_at: string
  completed_at: string | null
}

export function Backups() {
  const { t } = useTranslation('server')
  const { base, server, can } = useServer()
  const q = useQuery<List<Backup> & { meta: { backup_count: number } }>(`${base}/backups`, { interval: 10000 })
  const [creating, setCreating] = useState(false)
  const [form, setForm] = useState({ name: '', ignored: '', is_locked: false })
  const [truncate, setTruncate] = useState(false)
  const a = useAction()
  const list = q.data?.data.map((d) => d.attributes) ?? []
  const max = server.feature_limits.backups
  const limit = max ?? '∞'
  const count = q.data?.meta.backup_count ?? list.length

  return (
    <Card
      title={t('backups.title', { count, limit })}
      actions={
        can('backup.create') && (
          <Button size="sm" variant="primary" disabled={count >= (max ?? Infinity)} onClick={() => setCreating(true)}>
            {t('backups.create')}
          </Button>
        )
      }
    >
      <ErrorText>{a.error ?? q.error?.message}</ErrorText>
      {q.loading && !q.data ? (
        <Loading />
      ) : list.length === 0 ? (
        <Empty title={t('backups.empty')} />
      ) : (
        <Table head={[t('backups.name'), t('backups.size'), t('backups.created'), '']}>
          {list.map((b) => (
            <tr key={b.uuid}>
              <Td>
                <div className="flex items-center gap-2">
                  <span className="font-medium text-zinc-100">{b.name}</span>
                  {b.is_locked && <Badge>🔒</Badge>}
                  {!b.completed_at ? (
                    <Badge tone="amber">{t('backups.inProgress')}</Badge>
                  ) : !b.is_successful ? (
                    <Badge tone="red">{t('backups.failed')}</Badge>
                  ) : null}
                </div>
                {b.checksum && <p className="mt-0.5 truncate font-mono text-xs text-zinc-500">{b.checksum}</p>}
              </Td>
              <Td className="text-zinc-400 tabular-nums">{b.completed_at ? bytes(b.bytes) : '–'}</Td>
              <Td className="text-zinc-400">{dateTime(b.created_at)}</Td>
              <Td className="text-end whitespace-nowrap">
                {b.completed_at && (
                  <div className="flex justify-end gap-1">
                    {b.is_successful && can('backup.download') && (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() =>
                          a.run(async () => {
                            const r = await api.get<Item<{ url: string }>>(`${base}/backups/${b.uuid}/download`)
                            window.location.assign(r.attributes.url)
                          })
                        }
                      >
                        {t('backups.download')}
                      </Button>
                    )}
                    {b.is_successful && can('backup.restore') && (
                      <ConfirmButton
                        variant="secondary"
                        label={t('backups.restore')}
                        title={t('backups.restoreTitle')}
                        body={
                          <div className="space-y-3">
                            <p>{t('backups.restoreBody', { name: b.name })}</p>
                            <Toggle checked={truncate} onChange={setTruncate} label={t('backups.truncate')} />
                          </div>
                        }
                        onConfirm={() => api.post(`${base}/backups/${b.uuid}/restore`, { truncate })}
                      />
                    )}
                    {can('backup.delete') && (
                      <Button size="sm" variant="ghost" onClick={() => a.run(async () => (await api.post(`${base}/backups/${b.uuid}/lock`), await q.reload()))}>
                        {b.is_locked ? t('backups.unlock') : t('backups.lock')}
                      </Button>
                    )}
                    {can('backup.delete') && !b.is_locked && (
                      <ConfirmButton
                        label={t('ui.delete', { ns: 'common' })}
                        title={t('backups.deleteTitle')}
                        body={t('backups.deleteBody', { name: b.name })}
                        onConfirm={async () => (await api.del(`${base}/backups/${b.uuid}`), await q.reload())}
                      />
                    )}
                  </div>
                )}
              </Td>
            </tr>
          ))}
        </Table>
      )}
      <Modal open={creating} title={t('backups.create')} onClose={() => setCreating(false)}>
        <form
          className="space-y-4"
          onSubmit={async (e) => {
            e.preventDefault()
            if (await a.run(() => api.post(`${base}/backups`, { ...form, name: form.name || undefined }))) {
              setCreating(false)
              setForm({ name: '', ignored: '', is_locked: false })
              await q.reload()
            }
          }}
        >
          <Field label={t('backups.name')} hint={t('backups.nameHint')}>
            <Input autoFocus value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          </Field>
          <Field label={t('backups.ignored')} hint={t('backups.ignoredHint')}>
            <Textarea rows={4} className="font-mono text-xs" value={form.ignored} onChange={(e) => setForm({ ...form, ignored: e.target.value })} />
          </Field>
          {can('backup.delete') && <Toggle checked={form.is_locked} onChange={(v) => setForm({ ...form, is_locked: v })} label={t('backups.locked')} />}
          <ErrorText>{a.error}</ErrorText>
          <div className="flex justify-end">
            <Button type="submit" variant="primary" busy={a.busy}>
              {t('backups.create')}
            </Button>
          </div>
        </form>
      </Modal>
    </Card>
  )
}
