import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { Badge, Button, Card, ConfirmButton, Empty, ErrorText, Field, Input, Loading, Modal, Select, SuccessText, Table, Td, Toggle } from '../../components/ui'
import { api, useAction, useQuery } from '../../lib/api'
import { joinAddress, statusTone, type ServerDomain } from '../server/Domains'
import { P, type Data } from './common'

// The domain manager's admin pages: DNS zones, the panel's settings for
// server domains, every server domain, and a record editor per zone.

interface Zone {
  id: number
  domain: string
  provider: string
  provider_zone_id: string
  allow_servers: boolean
  domains_count: number
}

interface Overview {
  zones: Zone[]
  domains: ServerDomain[]
  providers: { id: string; name: string; credential_hint: string }[]
  record_types: string[]
  enabled: boolean
  max_per_server: number
}

interface DnsRecord {
  id: string
  type: string
  name: string
  content: string
  ttl: number
  proxied: boolean
  priority: number | null
  weight?: number
  port?: number
  managed_by: ServerDomain | null
}

const D = `${P}/domains`

export function AdminDomains() {
  const { t } = useTranslation('domains')
  const q = useQuery<Data<Overview>>(D)
  const [editing, setEditing] = useState<Zone | 'new' | null>(null)
  const a = useAction()
  if (!q.data) return q.error ? <ErrorText>{q.error.message}</ErrorText> : <Loading />
  const d = q.data.data
  const providerName = (id: string) => d.providers.find((p) => p.id === id)?.name ?? id

  return (
    <div className="space-y-6">
      <Card
        title={t('admin.zonesTitle')}
        actions={
          <Button size="sm" variant="primary" onClick={() => setEditing('new')}>
            {t('admin.addZone')}
          </Button>
        }
      >
        <p className="mb-4 text-sm text-zinc-400">{t('admin.zonesHint')}</p>
        {d.zones.length === 0 ? (
          <Empty title={t('admin.noZones')} body={t('admin.noZonesBody')} />
        ) : (
          <Table head={[t('admin.domain'), t('admin.provider'), t('admin.allowServersShort'), t('admin.serverDomains'), '']}>
            {d.zones.map((z) => (
              <tr key={z.id}>
                <Td>
                  <Link to={`/admin/domains/${z.id}`} className="font-medium text-zinc-100 hover:text-ember-400">
                    {z.domain}
                  </Link>
                </Td>
                <Td className="text-xs text-zinc-400">{providerName(z.provider)}</Td>
                <Td>
                  <Badge tone={z.allow_servers ? 'green' : 'zinc'}>{z.allow_servers ? t('ui.yes', { ns: 'common' }) : t('ui.no', { ns: 'common' })}</Badge>
                </Td>
                <Td>{z.domains_count}</Td>
                <Td className="text-end whitespace-nowrap">
                  <div className="flex justify-end gap-2">
                    <Link to={`/admin/domains/${z.id}`}>
                      <Button size="sm">{t('admin.records')}</Button>
                    </Link>
                    <Button size="sm" onClick={() => setEditing(z)}>
                      {t('ui.edit', { ns: 'common' })}
                    </Button>
                    <ConfirmButton
                      label={t('ui.delete', { ns: 'common' })}
                      title={t('admin.deleteZone')}
                      body={t('admin.deleteZoneBody', { domain: z.domain })}
                      onConfirm={async () => {
                        await api.del(`${D}/zones/${z.id}`)
                        await q.reload()
                      }}
                    />
                  </div>
                </Td>
              </tr>
            ))}
          </Table>
        )}
      </Card>

      <DomainSettings enabled={d.enabled} max={d.max_per_server} onSaved={q.reload} />

      <Card title={t('admin.serversTitle')}>
        <ErrorText>{a.error}</ErrorText>
        {d.domains.length === 0 ? (
          <p className="text-sm text-zinc-500">{t('admin.serversEmpty')}</p>
        ) : (
          <Table head={[t('server.domain'), t('admin.server'), t('server.pointsTo'), '']}>
            {d.domains.map((x) => (
              <tr key={x.id}>
                <Td>
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-sm text-zinc-100">{joinAddress(x)}</span>
                    <Badge tone={statusTone[x.status]}>{t(`status.${x.status}`)}</Badge>
                  </div>
                  {x.last_error && <p className="mt-1 text-xs text-rose-300">{x.last_error}</p>}
                </Td>
                <Td>
                  {x.server_identifier ? (
                    <Link to={`/server/${x.server_identifier}/domains`} className="text-zinc-200 hover:text-ember-400">
                      {x.server_name}
                    </Link>
                  ) : (
                    <span className="text-zinc-500">—</span>
                  )}
                </Td>
                <Td className="font-mono text-xs text-zinc-400">{x.address || '—'}</Td>
                <Td className="text-end whitespace-nowrap">
                  <div className="flex justify-end gap-2">
                    <Button size="sm" busy={a.busy} onClick={() => void a.run(async () => (await api.post(`${D}/server-domains/${x.id}/sync`), await q.reload()))}>
                      {t('server.sync')}
                    </Button>
                    <ConfirmButton
                      label={t('server.remove')}
                      title={t('server.removeTitle')}
                      body={t('server.removeBody', { name: x.name })}
                      onConfirm={async () => {
                        await api.del(`${D}/server-domains/${x.id}`)
                        await q.reload()
                      }}
                    />
                  </div>
                </Td>
              </tr>
            ))}
          </Table>
        )}
      </Card>

      {editing && (
        <ZoneEditor
          zone={editing === 'new' ? null : editing}
          providers={d.providers}
          onClose={() => setEditing(null)}
          onSaved={async () => {
            setEditing(null)
            await q.reload()
          }}
        />
      )}
    </div>
  )
}

function DomainSettings({ enabled, max, onSaved }: { enabled: boolean; max: number; onSaved: () => Promise<void> }) {
  const { t } = useTranslation('domains')
  const [on, setOn] = useState(enabled)
  const [limit, setLimit] = useState(String(max))
  const [saved, setSaved] = useState(false)
  const a = useAction()
  const save = async () => {
    setSaved(false)
    const ok = await a.run(() =>
      api.patch(`${P}/settings/phoenix`, { 'phoenix:domains:enabled': on ? 'true' : 'false', 'phoenix:domains:max_per_server': limit }),
    )
    if (ok) {
      setSaved(true)
      await onSaved()
    }
  }
  return (
    <Card title={t('admin.settingsTitle')}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        <Toggle checked={on} onChange={setOn} label={t('admin.enabled')} />
        <div className="max-w-xs">
          <Field label={t('admin.maxPerServer')}>
            <Input type="number" min={0} max={100} value={limit} onChange={(e) => setLimit(e.target.value)} required />
          </Field>
        </div>
        <ErrorText>{a.error}</ErrorText>
        {saved && <SuccessText>{t('admin.saved')}</SuccessText>}
        <Button type="submit" variant="primary" busy={a.busy}>
          {t('admin.save')}
        </Button>
      </form>
    </Card>
  )
}

function ZoneEditor({
  zone,
  providers,
  onClose,
  onSaved,
}: {
  zone: Zone | null
  providers: Overview['providers']
  onClose: () => void
  onSaved: () => Promise<void>
}) {
  const { t } = useTranslation('domains')
  const [domain, setDomain] = useState(zone?.domain ?? '')
  const [provider, setProvider] = useState(zone?.provider ?? providers[0]?.id ?? 'cloudflare')
  const [credential, setCredential] = useState('')
  const [allow, setAllow] = useState(zone?.allow_servers ?? true)
  const a = useAction()
  const hint = providers.find((p) => p.id === provider)?.credential_hint
  const save = async () => {
    const ok = await a.run(() =>
      zone
        ? api.patch(`${D}/zones/${zone.id}`, { credential, allow_servers: allow })
        : api.post(`${D}/zones`, { domain, provider, credential, allow_servers: allow }),
    )
    if (ok) await onSaved()
  }
  return (
    <Modal open title={zone ? t('admin.editZone') : t('admin.addZone')} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        <Field label={t('admin.domain')}>
          <Input value={domain} onChange={(e) => setDomain(e.target.value)} placeholder="example.com" disabled={!!zone} required />
        </Field>
        <Field label={t('admin.provider')}>
          <Select value={provider} onChange={(e) => setProvider(e.target.value)} disabled={!!zone}>
            {providers.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('admin.credential')} hint={zone ? t('admin.credentialKeep') : hint}>
          <Input type="password" value={credential} onChange={(e) => setCredential(e.target.value)} autoComplete="off" required={!zone} />
        </Field>
        <Toggle checked={allow} onChange={setAllow} label={t('admin.allowServers')} />
        <ErrorText>{a.error}</ErrorText>
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>{t('ui.cancel', { ns: 'common' })}</Button>
          <Button type="submit" variant="primary" busy={a.busy}>
            {t('ui.save', { ns: 'common' })}
          </Button>
        </div>
      </form>
    </Modal>
  )
}

export function AdminZoneRecords() {
  const { t } = useTranslation('domains')
  const { zoneId = '' } = useParams()
  const url = `${D}/zones/${zoneId}/records`
  const q = useQuery<Data<{ zone: Zone; records: DnsRecord[] }>>(url)
  const types = useQuery<Data<Overview>>(D)
  const [editing, setEditing] = useState<DnsRecord | 'new' | null>(null)
  const [filter, setFilter] = useState('')
  const records = useMemo(() => {
    const f = filter.trim().toLowerCase()
    const list = q.data?.data.records ?? []
    return f ? list.filter((r) => `${r.type} ${r.name} ${r.content}`.toLowerCase().includes(f)) : list
  }, [q.data, filter])
  if (!q.data) {
    return (
      <div className="space-y-4">
        <Link to="/admin/domains" className="text-sm text-ember-400 hover:underline">
          ← {t('admin.backToZones')}
        </Link>
        {q.error ? <ErrorText>{q.error.message}</ErrorText> : <Loading />}
      </div>
    )
  }
  const zone = q.data.data.zone
  const value = (r: DnsRecord) => {
    if (r.type === 'SRV') return `${r.priority ?? 0} ${r.weight ?? 0} ${r.port ?? 0} ${r.content}`
    if (r.type === 'MX') return `${r.priority ?? 0} ${r.content}`
    return r.content
  }
  return (
    <div className="space-y-4">
      <Link to="/admin/domains" className="text-sm text-ember-400 hover:underline">
        ← {t('admin.backToZones')}
      </Link>
      <Card
        title={t('admin.recordsTitle', { domain: zone.domain })}
        actions={
          <Button size="sm" variant="primary" onClick={() => setEditing('new')}>
            {t('admin.addRecord')}
          </Button>
        }
      >
        <div className="space-y-4">
          <Input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder={t('admin.filter')} />
          {records.length === 0 ? (
            <p className="text-sm text-zinc-500">{t('admin.noRecords')}</p>
          ) : (
            <Table head={[t('admin.type'), t('admin.name'), t('admin.content'), t('admin.ttl'), '']}>
              {records.map((r) => (
                <tr key={r.id}>
                  <Td>
                    <Badge tone="ember">{r.type}</Badge>
                  </Td>
                  <Td>
                    <div className="font-mono text-xs break-all text-zinc-100">{r.name}</div>
                    {r.managed_by && (
                      <div className="mt-1 text-xs text-zinc-500" title={t('admin.managedHint')}>
                        {t('admin.managed', { server: r.managed_by.server_name ?? r.managed_by.name })}
                      </div>
                    )}
                  </Td>
                  <Td>
                    <div className="max-w-md font-mono text-xs break-all text-zinc-300">{value(r)}</div>
                    {r.proxied && (
                      <span className="mt-1 inline-block">
                        <Badge tone="amber">{t('admin.proxiedShort')}</Badge>
                      </span>
                    )}
                  </Td>
                  <Td className="text-xs text-zinc-400">{r.ttl === 1 ? t('admin.ttlAuto') : r.ttl}</Td>
                  <Td className="text-end whitespace-nowrap">
                    {!r.managed_by && (
                      <div className="flex justify-end gap-2">
                        <Button size="sm" onClick={() => setEditing(r)}>
                          {t('ui.edit', { ns: 'common' })}
                        </Button>
                        <ConfirmButton
                          label={t('ui.delete', { ns: 'common' })}
                          title={t('admin.deleteRecord')}
                          body={t('admin.deleteRecordBody', { type: r.type, name: r.name })}
                          onConfirm={async () => {
                            await api.del(`${url}/${encodeURIComponent(r.id)}`)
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
      </Card>
      {editing && (
        <RecordEditor
          url={url}
          zone={zone}
          types={types.data?.data.record_types ?? ['A', 'AAAA', 'CNAME', 'TXT', 'SRV', 'MX']}
          record={editing === 'new' ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={async () => {
            setEditing(null)
            await q.reload()
          }}
        />
      )}
    </div>
  )
}

function RecordEditor({
  url,
  zone,
  types,
  record,
  onClose,
  onSaved,
}: {
  url: string
  zone: Zone
  types: string[]
  record: DnsRecord | null
  onClose: () => void
  onSaved: () => Promise<void>
}) {
  const { t } = useTranslation('domains')
  const relName = (n: string) => (n === zone.domain ? '@' : n.endsWith(`.${zone.domain}`) ? n.slice(0, -zone.domain.length - 1) : n)
  const [type, setType] = useState(record?.type ?? 'A')
  const [name, setName] = useState(record ? relName(record.name) : '')
  const [content, setContent] = useState(record?.content ?? '')
  const [ttl, setTtl] = useState(String(record?.ttl ?? 1))
  const [proxied, setProxied] = useState(record?.proxied ?? false)
  const [priority, setPriority] = useState(String(record?.priority ?? (type === 'MX' ? 10 : 0)))
  const [weight, setWeight] = useState(String(record?.weight ?? 5))
  const [port, setPort] = useState(String(record?.port ?? ''))
  const a = useAction()
  const proxiable = type === 'A' || type === 'AAAA' || type === 'CNAME'
  const n = (v: string) => (v.trim() === '' ? null : Number(v))
  const save = async () => {
    const body = { type, name, content, ttl: n(ttl), proxied: proxiable && proxied, priority: n(priority), weight: n(weight), port: n(port) }
    const ok = await a.run(() => (record ? api.put(`${url}/${encodeURIComponent(record.id)}`, body) : api.post(url, body)))
    if (ok) await onSaved()
  }
  return (
    <Modal open title={record ? t('admin.editRecord') : t('admin.addRecord')} onClose={onClose} wide>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        <div className="grid gap-4 sm:grid-cols-[8rem_1fr]">
          <Field label={t('admin.type')}>
            <Select value={type} onChange={(e) => setType(e.target.value)}>
              {types.map((x) => (
                <option key={x}>{x}</option>
              ))}
            </Select>
          </Field>
          <Field label={t('admin.name')} hint={t('admin.nameHint', { domain: zone.domain })}>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={type === 'SRV' ? '_minecraft._tcp.play' : 'www'} required />
          </Field>
        </div>
        <Field label={type === 'SRV' || type === 'CNAME' || type === 'MX' ? t('admin.target') : t('admin.content')}>
          <Input value={content} onChange={(e) => setContent(e.target.value)} required />
        </Field>
        {(type === 'SRV' || type === 'MX') && (
          <div className="grid grid-cols-3 gap-3">
            <Field label={t('admin.priority')}>
              <Input type="number" min={0} max={65535} value={priority} onChange={(e) => setPriority(e.target.value)} />
            </Field>
            {type === 'SRV' && (
              <>
                <Field label={t('admin.weight')}>
                  <Input type="number" min={0} max={65535} value={weight} onChange={(e) => setWeight(e.target.value)} />
                </Field>
                <Field label={t('admin.port')}>
                  <Input type="number" min={0} max={65535} value={port} onChange={(e) => setPort(e.target.value)} required />
                </Field>
              </>
            )}
          </div>
        )}
        <div className="max-w-xs">
          <Field label={t('admin.ttl')} hint={t('admin.ttlHint')}>
            <Input type="number" min={1} max={86400} value={ttl} onChange={(e) => setTtl(e.target.value)} />
          </Field>
        </div>
        {proxiable && zone.provider === 'cloudflare' && <Toggle checked={proxied} onChange={setProxied} label={t('admin.proxied')} />}
        <ErrorText>{a.error}</ErrorText>
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>{t('ui.cancel', { ns: 'common' })}</Button>
          <Button type="submit" variant="primary" busy={a.busy}>
            {t('ui.save', { ns: 'common' })}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
