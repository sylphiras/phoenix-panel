import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge, Button, Card, ConfirmButton, Copyable, Empty, ErrorText, Field, Input, Loading, Modal, Select, Table, Td } from '../../components/ui'
import { api, useAction, useQuery } from '../../lib/api'
import { relative } from '../../lib/format'
import { useServer } from './context'

// The domain manager (Phoenix): subdomains of the panel's DNS zones that
// point at this server.

export interface ServerDomain {
  id: number
  name: string
  subdomain: string
  zone_id: number
  zone: string
  allocation_id: number | null
  address: string
  record_type: string | null
  target: string | null
  srv_service: string | null
  srv_port: number | null
  status: 'active' | 'pending' | 'error'
  last_error: string | null
  synced_at: string | null
  server_name?: string | null
  server_identifier?: string | null
}

interface Response {
  data: {
    domains: ServerDomain[]
    zones: { id: number; domain: string }[]
    allocations: { id: number; ip: string; alias: string | null; port: number; primary: boolean }[]
    services: { id: string; name: string; label: string }[]
    max_domains: number
    can_write: boolean
  }
}

export const statusTone = { active: 'green', pending: 'amber', error: 'red' } as const

/** The address players type: the domain alone when an SRV record carries the port. */
export function joinAddress(d: ServerDomain): string {
  if (d.srv_service || !d.address) return d.name
  const port = d.address.slice(d.address.lastIndexOf(':') + 1)
  return `${d.name}:${port}`
}

export function Domains() {
  const { t } = useTranslation('domains')
  const { base } = useServer()
  const endpoint = `${base}/domains`
  const q = useQuery<Response>(endpoint)
  const [adding, setAdding] = useState(false)
  const a = useAction()
  if (!q.data) return q.error ? <ErrorText>{q.error.message}</ErrorText> : <Loading />
  const d = q.data.data
  const full = d.domains.length >= d.max_domains
  const serviceName = (id: string | null) => d.services.find((s) => s.id === id)?.name ?? t('server.noSrv')

  return (
    <Card
      title={t('server.title')}
      actions={
        d.can_write && (
          <Button variant="primary" size="sm" disabled={full || d.zones.length === 0} onClick={() => setAdding(true)}>
            {t('server.add')}
          </Button>
        )
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-zinc-400">{t('server.hint')}</p>
        {d.zones.length === 0 && <p className="text-sm text-amber-300">{t('server.noZones')}</p>}
        {!d.can_write && <p className="text-xs text-zinc-500">{t('server.readOnly')}</p>}
        {full && d.can_write && <p className="text-xs text-zinc-500">{t('server.limitReached', { max: d.max_domains })}</p>}
        <ErrorText>{a.error}</ErrorText>
        {d.domains.length === 0 ? (
          <Empty title={t('server.empty')} body={t('server.emptyBody')} />
        ) : (
          <Table head={[t('server.domain'), t('server.pointsTo'), t('server.srv'), '']}>
            {d.domains.map((x) => (
              <tr key={x.id}>
                <Td>
                  <div className="flex flex-wrap items-center gap-2">
                    <Copyable value={joinAddress(x)} />
                    <Badge tone={statusTone[x.status]}>{t(`status.${x.status}`)}</Badge>
                  </div>
                  {x.last_error && <p className="mt-1 text-xs text-rose-300">{x.last_error}</p>}
                  {x.synced_at && !x.last_error && <p className="mt-0.5 text-xs text-zinc-500">{t('server.lastSynced', { when: relative(x.synced_at) })}</p>}
                </Td>
                <Td className="text-xs text-zinc-400">
                  <div className="font-mono">{x.address || '—'}</div>
                  {x.record_type && (
                    <div className="text-zinc-500">
                      {x.record_type} → {x.target}
                    </div>
                  )}
                </Td>
                <Td className="text-xs text-zinc-400">{serviceName(x.srv_service)}</Td>
                <Td className="text-end whitespace-nowrap">
                  {d.can_write && (
                    <div className="flex justify-end gap-2">
                      <Button size="sm" busy={a.busy} onClick={() => void a.run(async () => (await api.post(`${endpoint}/${x.id}/sync`), await q.reload()))}>
                        {t('server.sync')}
                      </Button>
                      <ConfirmButton
                        label={t('server.remove')}
                        title={t('server.removeTitle')}
                        body={t('server.removeBody', { name: x.name })}
                        onConfirm={async () => {
                          await api.del(`${endpoint}/${x.id}`)
                          await q.reload()
                        }}
                      />
                    </div>
                  )}
                </Td>
              </tr>
            ))}
          </Table>
        )}
      </div>
      {adding && (
        <AddDomain
          endpoint={endpoint}
          data={d}
          onClose={() => setAdding(false)}
          onSaved={async () => {
            setAdding(false)
            await q.reload()
          }}
        />
      )}
    </Card>
  )
}

function AddDomain({ endpoint, data, onClose, onSaved }: { endpoint: string; data: Response['data']; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t } = useTranslation('domains')
  const [sub, setSub] = useState('')
  const [zone, setZone] = useState(String(data.zones[0]?.id ?? ''))
  const [alloc, setAlloc] = useState('')
  const [service, setService] = useState(data.services[0]?.id ?? '')
  const a = useAction()
  const primary = data.allocations.find((x) => x.primary)
  const addr = (x: { ip: string; alias: string | null; port: number }) => `${x.alias ?? x.ip}:${x.port}`
  const zoneName = data.zones.find((z) => String(z.id) === zone)?.domain ?? ''
  const save = async () => {
    const body = { zone_id: Number(zone), subdomain: sub.trim().toLowerCase(), allocation_id: alloc ? Number(alloc) : null, srv_service: service || null }
    if (await a.run(() => api.post(endpoint, body))) await onSaved()
  }
  return (
    <Modal open title={t('server.add')} onClose={onClose} wide>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('server.subdomain')} hint={t('server.subdomainHint')}>
            <Input value={sub} onChange={(e) => setSub(e.target.value)} placeholder="play" maxLength={63} pattern="[a-zA-Z0-9]([a-zA-Z0-9\-]*[a-zA-Z0-9])?" required autoFocus />
          </Field>
          <Field label={t('server.zone')}>
            <Select value={zone} onChange={(e) => setZone(e.target.value)}>
              {data.zones.map((z) => (
                <option key={z.id} value={z.id}>
                  .{z.domain}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        {sub && (
          <p className="text-sm text-zinc-300">
            {t('server.joinWith')} <span className="font-mono text-ember-400">{`${sub.toLowerCase()}.${zoneName}`}</span>
          </p>
        )}
        <Field label={t('server.allocation')} hint={t('server.allocationHint')}>
          <Select value={alloc} onChange={(e) => setAlloc(e.target.value)}>
            <option value="">{t('server.primaryAllocation', { address: primary ? addr(primary) : '—' })}</option>
            {data.allocations.map((x) => (
              <option key={x.id} value={x.id}>
                {addr(x)}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('server.service')} hint={t('server.serviceHint')}>
          <Select value={service} onChange={(e) => setService(e.target.value)}>
            {data.services.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name} ({s.label})
              </option>
            ))}
            <option value="">{t('server.serviceNone')}</option>
          </Select>
        </Field>
        <ErrorText>{a.error}</ErrorText>
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>{t('ui.cancel', { ns: 'common' })}</Button>
          <Button type="submit" variant="primary" busy={a.busy}>
            {t('server.add')}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
