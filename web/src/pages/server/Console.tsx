import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { stateTone } from '../../components/ServerCard'
import { Badge, Button, Copyable } from '../../components/ui'
import { api } from '../../lib/api'
import { bytes, uptime } from '../../lib/format'
import { useSite } from '../../lib/site'
import { useServer } from './context'
import { Slot } from '../../extensions/Slot'

interface Stats {
  memory_bytes: number
  memory_limit_bytes: number
  cpu_absolute: number
  disk_bytes: number
  uptime: number
  network: { rx_bytes: number; tx_bytes: number }
  state: string
}

const ansi = /\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07/g // eslint-disable-line no-control-regex
const maxLines = 500

/** Connects to Wings' websocket for console output, stats and power state. */
function useConsole(base: string, enabled: boolean) {
  // Daemon messages are prefixed with the panel name.
  const site = useSite()
  const label = useRef('Phoenix')
  useEffect(() => {
    label.current = site?.name || 'Phoenix'
  }, [site?.name])
  const [lines, setLines] = useState<string[]>([])
  const [state, setState] = useState<string>()
  const [stats, setStats] = useState<Stats>()
  const [connected, setConnected] = useState(false)
  const [error, setError] = useState<string>()
  const socket = useRef<WebSocket | null>(null)

  useEffect(() => {
    if (!enabled) return
    let closed = false
    let retry: ReturnType<typeof setTimeout> | undefined
    const push = (text: string) =>
      setLines((prev) => {
        const next = prev.concat(text.replace(ansi, '').split(/\r?\n/))
        return next.length > maxLines ? next.slice(next.length - maxLines) : next
      })
    const token = () => api.get<{ data: { token: string; socket: string } }>(`${base}/websocket`).then((r) => r.data)

    const connect = async () => {
      try {
        const { token: jwt, socket: url } = await token()
        if (closed) return
        const ws = new WebSocket(url)
        socket.current = ws
        ws.onopen = () => ws.send(JSON.stringify({ event: 'auth', args: [jwt] }))
        ws.onmessage = async (msg) => {
          const { event, args = [] } = JSON.parse(msg.data as string) as { event: string; args?: string[] }
          switch (event) {
            case 'auth success':
              setConnected(true)
              setError(undefined)
              ws.send(JSON.stringify({ event: 'send logs', args: [null] }))
              ws.send(JSON.stringify({ event: 'send stats', args: [null] }))
              break
            case 'console output':
            case 'install output':
              push(args[0] ?? '')
              break
            case 'daemon message':
              push(`[${label.current}] ${args[0] ?? ''}`)
              break
            case 'daemon error':
            case 'jwt error':
              setError(args[0])
              break
            case 'status':
              setState(args[0])
              break
            case 'stats':
              try {
                const s = JSON.parse(args[0] ?? '{}') as Stats
                setStats(s)
                setState(s.state)
              } catch {
                // Ignore malformed stats.
              }
              break
            case 'token expiring':
            case 'token expired': {
              const next = await token()
              ws.send(JSON.stringify({ event: 'auth', args: [next.token] }))
              break
            }
          }
        }
        ws.onclose = () => {
          setConnected(false)
          if (!closed) retry = setTimeout(() => void connect(), 5000)
        }
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e))
        if (!closed) retry = setTimeout(() => void connect(), 10000)
      }
    }
    void connect()
    return () => {
      closed = true
      clearTimeout(retry)
      socket.current?.close()
    }
  }, [base, enabled])

  const send = (event: string, arg: string) => socket.current?.send(JSON.stringify({ event, args: [arg] }))
  return { lines, state, stats, connected, error, send }
}

export function Console() {
  const { t } = useTranslation('server')
  const { server, base, can, permissions } = useServer()
  const slotProps = { server, permissions, can }
  const blocked = server.is_suspended || server.is_transferring || server.is_node_under_maintenance
  const c = useConsole(base, !blocked && can('websocket.connect'))
  const [command, setCommand] = useState('')
  const [history, setHistory] = useState<string[]>([])
  const [hIndex, setHIndex] = useState(-1)
  const out = useRef<HTMLDivElement>(null)
  const form = useRef<HTMLFormElement>(null)
  const fit = useFitHeight(out, form)

  useEffect(() => {
    const el = out.current
    if (el && el.scrollHeight - el.scrollTop - el.clientHeight < 120) el.scrollTop = el.scrollHeight
  }, [c.lines])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!command.trim()) return
    c.send('send command', command)
    setHistory((h) => [command, ...h].slice(0, 50))
    setHIndex(-1)
    setCommand('')
  }
  const power = (signal: string) => c.send('set state', signal)
  const alloc = server.relationships?.allocations?.data.find((a) => a.attributes.is_default)?.attributes
  const s = c.stats
  const state = c.state ?? 'offline'

  const powerButtons =
    can('control.start') || can('control.stop') || can('control.restart') ? (
      <>
        <Button size="sm" variant="primary" disabled={!c.connected || state !== 'offline' || !can('control.start')} onClick={() => power('start')}>
          {t('power.start')}
        </Button>
        <Button size="sm" disabled={!c.connected || state === 'offline' || !can('control.restart')} onClick={() => power('restart')}>
          {t('power.restart')}
        </Button>
        <Button
          size="sm"
          variant="danger"
          disabled={!c.connected || state === 'offline' || !can('control.stop')}
          onClick={() => power(state === 'stopping' ? 'kill' : 'stop')}
        >
          {state === 'stopping' ? t('power.kill') : t('power.stop')}
        </Button>
      </>
    ) : null
  const pct = (v: number, max: number) => (max > 0 ? Math.min(100, (v / max) * 100) : 0)
  const mib = 1024 * 1024
  // Compact stat tiles, like Pterodactyl's console page.
  const tiles: { label: string; value: ReactNode; limit?: string; fill?: number; side?: boolean }[] = [
    { label: t('console.address'), value: alloc ? <Copyable value={`${alloc.ip_alias ?? alloc.ip}:${alloc.port}`} /> : '–', side: true },
    { label: t('console.uptime'), value: s && s.uptime > 0 ? uptime(s.uptime) : '–', side: true },
    {
      label: t('stats.cpu'),
      value: s ? `${s.cpu_absolute.toFixed(1)}%` : '–',
      limit: server.limits.cpu ? `${server.limits.cpu}%` : '∞',
      fill: s ? pct(s.cpu_absolute, server.limits.cpu) : undefined,
    },
    {
      label: t('stats.memory'),
      value: s ? bytes(s.memory_bytes) : '–',
      limit: server.limits.memory ? bytes(server.limits.memory * mib) : '∞',
      fill: s ? pct(s.memory_bytes, server.limits.memory * mib) : undefined,
    },
    {
      label: t('stats.disk'),
      value: s ? bytes(s.disk_bytes) : '–',
      limit: server.limits.disk ? bytes(server.limits.disk * mib) : '∞',
      fill: s ? pct(s.disk_bytes, server.limits.disk * mib) : undefined,
    },
    { label: t('console.network'), value: s ? `↓ ${bytes(s.network.rx_bytes)}  ↑ ${bytes(s.network.tx_bytes)}` : '–', side: true },
  ]

  return (
    <div className="space-y-3 md:space-y-4">
      {/* Status and power controls in one row, as in Pterodactyl. */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Badge tone={stateTone(state)}>{t(`state.${state as 'running'}`, { defaultValue: state })}</Badge>
          {!c.connected && !blocked && <span className="text-xs text-zinc-500">{t('console.connecting')}</span>}
        </div>
        <div className="flex gap-2 max-sm:grid max-sm:w-full max-sm:grid-cols-3">
          {powerButtons}
          <Slot name="server.console.powerButtons" {...slotProps} />
        </div>
      </div>
      {c.error && <p className="text-xs text-rose-400">{c.error}</p>}
      <div className="grid gap-3 md:gap-4 lg:grid-cols-[minmax(0,1fr)_15rem]">
        <div className="theme-scope dark flex min-w-0 flex-col overflow-hidden rounded-2xl border border-tint/[0.06] bg-ink-950 text-zinc-200">
          <div
            ref={out}
            style={{ height: fit }}
            className="min-h-60 overflow-y-auto overscroll-contain p-3 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap text-zinc-300 sm:p-4 sm:text-xs"
          >
            {blocked ? (
              <p className="text-zinc-500">{t('console.unavailable')}</p>
            ) : c.lines.length === 0 ? (
              <p className="text-zinc-600">{t('console.empty')}</p>
            ) : (
              c.lines.map((l, i) => <div key={i}>{l || ' '}</div>)
            )}
          </div>
          {can('control.console') && (
            <form ref={form} onSubmit={submit} className="flex items-center gap-2 border-t border-tint/[0.06] px-3 py-1.5 sm:px-4">
              <span className="font-mono text-ember-500">$</span>
              <input
                value={command}
                onChange={(e) => setCommand(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'ArrowUp' && history.length) {
                    e.preventDefault()
                    const i = Math.min(hIndex + 1, history.length - 1)
                    setHIndex(i)
                    setCommand(history[i])
                  } else if (e.key === 'ArrowDown') {
                    e.preventDefault()
                    const i = hIndex - 1
                    setHIndex(Math.max(i, -1))
                    setCommand(i >= 0 ? history[i] : '')
                  }
                }}
                disabled={!c.connected || state === 'offline'}
                placeholder={t('console.placeholder')}
                enterKeyHint="send"
                autoCapitalize="off"
                autoCorrect="off"
                spellCheck={false}
                className="min-w-0 flex-1 bg-transparent py-1.5 font-mono text-sm text-zinc-100 outline-none placeholder:text-zinc-600 disabled:opacity-50 max-md:py-2 max-md:text-base"
              />
              <Button type="submit" size="sm" variant="primary" disabled={!c.connected || state === 'offline' || !command.trim()} className="md:hidden">
                {t('console.send')}
              </Button>
            </form>
          )}
        </div>
        <dl className="grid grid-cols-3 content-start gap-2 max-lg:order-first lg:grid-cols-1">
          {tiles.map((tile) => (
            <div key={tile.label} className={`glass min-w-0 rounded-xl px-3 py-2 ${tile.side ? 'max-lg:hidden' : ''}`}>
              <dt className="flex justify-between gap-2 text-[11px] text-zinc-500">
                <span>{tile.label}</span>
                {tile.limit && <span className="truncate max-sm:hidden">/ {tile.limit}</span>}
              </dt>
              <dd className="mt-0.5 truncate text-sm text-zinc-100 tabular-nums">{tile.value}</dd>
              {tile.fill !== undefined && (
                <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-tint/[0.06]">
                  <div className={`h-full rounded-full ${tile.fill > 90 ? 'bg-rose-500' : 'phoenix-gradient'}`} style={{ width: `${tile.fill}%` }} />
                </div>
              )}
            </div>
          ))}
        </dl>
      </div>
    </div>
  )
}


/**
 * Sizes the console output so the console, including its command line, ends
 * at the bottom of the window (above the phone nav bar), however tall the
 * screen is. Undefined until measured.
 */
function useFitHeight(el: RefObject<HTMLElement | null>, below: RefObject<HTMLElement | null>) {
  const [height, setHeight] = useState<number>()
  useLayoutEffect(() => {
    const measure = () => {
      const node = el.current
      if (!node) return
      const main = node.closest('main')
      const pad = main ? parseFloat(getComputedStyle(main).paddingBottom) || 0 : 0
      const top = node.getBoundingClientRect().top + window.scrollY
      const extra = (below.current?.offsetHeight ?? 0) + Math.min(pad, 96) + 2
      setHeight(Math.max(240, Math.round(window.innerHeight - top - extra)))
    }
    measure()
    window.addEventListener('resize', measure)
    // Content above the console (banners, slots) can move it down.
    const ro = new ResizeObserver(measure)
    ro.observe(document.body)
    return () => {
      window.removeEventListener('resize', measure)
      ro.disconnect()
    }
  }, [el, below])
  return height
}
