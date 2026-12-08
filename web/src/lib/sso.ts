/** Known SSO error codes from the ?sso_error= redirect. */
const ssoErrors = ['unavailable', 'state', 'cancelled', 'provider', 'unverified', 'not_linked', 'no_account', 'error', 'taken', 'already_linked'] as const
type SsoError = (typeof ssoErrors)[number]

/** The translation key of an SSO error code, in the auth namespace. */
export function ssoErrorKey(code: string | null): `auth:sso.errors.${SsoError}` | undefined {
  if (!code) return undefined
  const known = ssoErrors.find((e) => e === code) ?? 'error'
  return `auth:sso.errors.${known}`
}

export interface SsoProvider {
  id: string
  name: string
  enabled: boolean
  linked: { provider: string; email: string | null; display_name: string | null; created_at: string; last_used_at: string | null } | null
}
