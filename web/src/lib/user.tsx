import { createContext, useContext, type ReactNode } from 'react'
import { useQuery, type Item } from './api'

export interface Account {
  id: number
  admin: boolean
  username: string
  email: string
  first_name: string
  last_name: string
  language: string
}

interface UserCtx {
  user: Account | undefined
  reload: () => Promise<void>
}

const Ctx = createContext<UserCtx>({ user: undefined, reload: async () => {} })

export function UserProvider({ children }: { children: ReactNode }) {
  const q = useQuery<Item<Account>>('/api/client/account')
  if (q.error && 'status' in q.error && (q.error as { status: number }).status === 401) {
    window.location.assign('/auth/login')
  }
  return <Ctx.Provider value={{ user: q.data?.attributes, reload: q.reload }}>{children}</Ctx.Provider>
}

export const useUser = () => useContext(Ctx)
