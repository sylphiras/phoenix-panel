// Small fetch wrapper for the panel's JSON endpoints. It sends the CSRF
// token from the XSRF-TOKEN cookie, like axios does for Pterodactyl.

export interface ApiErrorObject {
  code: string
  status: string
  detail: string
  meta?: { source_field?: string; rule?: string }
}

export class HttpError extends Error {
  status: number
  errors: ApiErrorObject[]

  constructor(status: number, errors: ApiErrorObject[], fallback: string) {
    super(errors[0]?.detail ?? fallback)
    this.status = status
    this.errors = errors
  }
}

function cookie(name: string): string | undefined {
  const match = document.cookie.split('; ').find((c) => c.startsWith(`${name}=`))
  return match ? decodeURIComponent(match.slice(name.length + 1)) : undefined
}

export async function request<T>(method: string, url: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {
    Accept: 'application/json',
    'X-Requested-With': 'XMLHttpRequest',
  }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const xsrf = cookie('XSRF-TOKEN')
  if (xsrf) headers['X-XSRF-TOKEN'] = xsrf

  const res = await fetch(url, {
    method,
    headers,
    credentials: 'same-origin',
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => undefined)
  if (!res.ok) {
    throw new HttpError(res.status, data?.errors ?? [], res.statusText)
  }
  return data as T
}

/** Makes sure the session and CSRF cookies exist before the first POST. */
export async function ensureSession(): Promise<void> {
  if (!cookie('XSRF-TOKEN')) {
    await fetch('/auth/login', { credentials: 'same-origin', headers: { Accept: 'text/html' } })
  }
}
