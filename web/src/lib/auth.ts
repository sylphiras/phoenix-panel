import { ensureSession, request } from './http'

export interface LoginUser {
  uuid: string
  username: string
  email: string
  name_first: string | null
  name_last: string | null
  language: string
  root_admin: boolean
  use_totp: boolean
  identifier: string
}

export type LoginResult =
  | { complete: true; intended: string; user: LoginUser }
  | { complete: false; confirmation_token: string }

export async function login(user: string, password: string, recaptcha?: string): Promise<LoginResult> {
  await ensureSession()
  const res = await request<{ data: LoginResult }>('POST', '/auth/login', {
    user,
    password,
    'g-recaptcha-response': recaptcha,
  })
  return res.data
}

export async function checkpoint(token: string, code: string, recovery: boolean): Promise<LoginResult> {
  const res = await request<{ data: LoginResult }>('POST', '/auth/login/checkpoint', {
    confirmation_token: token,
    authentication_code: recovery ? undefined : code,
    recovery_token: recovery ? code : undefined,
  })
  return res.data
}

export async function requestPasswordReset(email: string, recaptcha?: string): Promise<string> {
  await ensureSession()
  const res = await request<{ status: string }>('POST', '/auth/password', { email, 'g-recaptcha-response': recaptcha })
  return res.status
}

export async function resetPassword(token: string, email: string, password: string, confirmation: string) {
  await ensureSession()
  return request<{ success: boolean; redirect_to: string; send_to_login: boolean }>('POST', '/auth/password/reset', {
    token,
    email,
    password,
    password_confirmation: confirmation,
  })
}

export async function logout(): Promise<void> {
  await request('POST', '/auth/logout')
}
