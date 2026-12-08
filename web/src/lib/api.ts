// Typed helpers for Pterodactyl's Fractal responses and a small data hook.
import { useCallback, useEffect, useRef, useState } from 'react'
import { request } from './http'

export interface Item<T> {
  object: string
  attributes: T
}

export interface Pagination {
  total: number
  count: number
  per_page: number
  current_page: number
  total_pages: number
}

export interface List<T> {
  object: 'list'
  data: Item<T>[]
  meta?: { pagination?: Pagination } & Record<string, unknown>
}

export const api = {
  get: <T>(url: string) => request<T>('GET', url),
  post: <T = void>(url: string, body: unknown = {}) => request<T>('POST', url, body),
  put: <T = void>(url: string, body: unknown = {}) => request<T>('PUT', url, body),
  patch: <T = void>(url: string, body: unknown = {}) => request<T>('PATCH', url, body),
  del: <T = void>(url: string, body?: unknown) => request<T>('DELETE', url, body),
}

export interface Query<T> {
  data: T | undefined
  error: Error | undefined
  loading: boolean
  reload: () => Promise<void>
  setData: (v: T) => void
}

/** Fetches url (GET) and keeps the result. A null url skips the request. */
export function useQuery<T>(url: string | null, opts?: { interval?: number }): Query<T> {
  const [data, setData] = useState<T>()
  const [error, setError] = useState<Error>()
  const [loading, setLoading] = useState(url !== null)
  const current = useRef(url)
  current.current = url

  const reload = useCallback(async () => {
    if (url === null) return
    try {
      const res = await api.get<T>(url)
      if (current.current === url) {
        setData(res)
        setError(undefined)
      }
    } catch (e) {
      if (current.current === url) setError(e as Error)
    } finally {
      if (current.current === url) setLoading(false)
    }
  }, [url])

  useEffect(() => {
    setLoading(url !== null)
    void reload()
    if (!opts?.interval) return
    const id = setInterval(() => void reload(), opts.interval)
    return () => clearInterval(id)
  }, [reload, url, opts?.interval])

  return { data, error, loading, reload, setData }
}

/** Wraps an async action with busy and error state. */
export function useAction() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const run = useCallback(async (fn: () => Promise<unknown>): Promise<boolean> => {
    setBusy(true)
    setError(undefined)
    try {
      await fn()
      return true
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      return false
    } finally {
      setBusy(false)
    }
  }, [])
  return { busy, error, setError, run }
}

export function qs(params: Record<string, string | number | undefined | null>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== null && v !== '') p.set(k, String(v))
  const s = p.toString()
  return s ? `?${s}` : ''
}
