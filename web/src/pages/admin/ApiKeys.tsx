import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, Card, ConfirmButton, Copyable, Empty, ErrorText, Field, Input, Loading, Modal, Select, Table, Td } from '../../components/ui'
import { api, useAction, useQuery } from '../../lib/api'
import { dateTime, relative } from '../../lib/format'
import { P, type Data } from './common'

interface Key {
  identifier: string
  description: string | null
  owner: string
  last_used_at: string | null
  created_at: string
  [perm: `r_${string}`]: number
}

export function AdminApiKeys() {
  const { t } = useTranslation('admin')
  const q = useQuery<Data<{ keys: Key[]; resources: string[] }>>(`${P}/api-keys`)
  const [creating, setCreating] = useState(false)
  const [secret, setSecret] = useState<string>()
  return (
    <Card
      title={t('apiKeys.title')}
      actions={
        <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
          {t('apiKeys.create')}
        </Button>
      }
    >
      <p className="mb-4 text-sm text-zinc-400">{t('apiKeys.hint')}</p>
      <ErrorText>{q.error?.message}</ErrorText>
      {!q.data ? (
        <Loading />
      ) : q.data.data.keys.length === 0 ? (
        <Empty title={t('apiKeys.empty')} />
      ) : (
        <Table head={[t('apiKeys.key'), t('apiKeys.memo'), t('apiKeys.owner'), t('apiKeys.lastUsed'), t('apiKeys.created'), '']}>
          {q.data.data.keys.map((k) => (
            <tr key={k.identifier}>
              <Td className="font-mono text-xs text-zinc-100">{k.identifier}</Td>
              <Td>{k.description}</Td>
              <Td className="text-zinc-400">{k.owner}</Td>
              <Td className="text-zinc-400">{k.last_used_at ? relative(k.last_used_at) : t('apiKeys.never')}</Td>
              <Td className="text-zinc-400">{dateTime(k.created_at)}</Td>
              <Td className="text-end">
                <ConfirmButton
                  label={t('ui.delete', { ns: 'common' })}
                  title={t('apiKeys.deleteTitle')}
                  body={t('apiKeys.deleteBody', { identifier: k.identifier })}
                  onConfirm={async () => (await api.del(`${P}/api-keys/${k.identifier}`), await q.reload())}
                />
              </Td>
            </tr>
          ))}
        </Table>
      )}
      {creating && q.data && (
        <CreateKey
          resources={q.data.data.resources}
          onClose={() => setCreating(false)}
          onCreated={async (s) => {
            setSecret(s)
            await q.reload()
          }}
        />
      )}
      {secret && (
        <Modal open title={t('apiKeys.created')} onClose={() => setSecret(undefined)}>
          <div className="space-y-3">
            <p className="text-sm text-zinc-400">{t('apiKeys.secretHint')}</p>
            <Copyable value={secret} />
          </div>
        </Modal>
      )}
    </Card>
  )
}

function CreateKey({ resources, onClose, onCreated }: { resources: string[]; onClose: () => void; onCreated: (secret: string) => Promise<void> }) {
  const { t } = useTranslation('admin')
  const [memo, setMemo] = useState('')
  const [perms, setPerms] = useState<Record<string, string>>(Object.fromEntries(resources.map((r) => [r, '0'])))
  const a = useAction()
  return (
    <Modal open wide title={t('apiKeys.create')} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={async (e) => {
          e.preventDefault()
          const body = { memo, ...Object.fromEntries(resources.map((r) => [`r_${r}`, Number(perms[r])])) }
          let s = ''
          if (await a.run(async () => (s = (await api.post<Data<{ secret_token: string }>>(`${P}/api-keys`, body)).data.secret_token))) {
            onClose()
            await onCreated(s)
          }
        }}
      >
        <Field label={t('apiKeys.memo')}>
          <Input autoFocus value={memo} onChange={(e) => setMemo(e.target.value)} />
        </Field>
        <div className="grid gap-3 sm:grid-cols-3">
          {resources.map((r) => (
            <Field key={r} label={r.replace(/_/g, ' ')}>
              <Select value={perms[r]} onChange={(e) => setPerms({ ...perms, [r]: e.target.value })}>
                <option value="0">{t('apiKeys.none')}</option>
                <option value="1">{t('apiKeys.read')}</option>
                <option value="3">{t('apiKeys.readWrite')}</option>
              </Select>
            </Field>
          ))}
        </div>
        <ErrorText>{a.error}</ErrorText>
        <div className="flex justify-end">
          <Button type="submit" variant="primary" busy={a.busy}>
            {t('apiKeys.create')}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
