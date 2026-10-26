// ログインの状態を、どの画面からでも読めるようにする（React の Context）。
import { createContext, useContext } from 'react'
import type { User } from 'firebase/auth'
import type { Me } from '../lib/types'

/**
 * いまどの段階にいるか。App.tsx はこれを見て、出す画面を決める。
 * - loading：Firebase やサーバーに確認中
 * - signedOut：ログインしていない → ログイン画面
 * - needsRegistration：Firebase にはログインしたが、アプリのユーザーがまだない（403 USER_NOT_REGISTERED）→ 初期設定画面
 * - needsOnboarding：ユーザーはあるが、身長・性別がまだ → 初期設定画面
 * - ready：準備完了 → ホーム
 * - error：サーバーにつながらないなど → もう一度試すボタン
 */
export type AuthState =
  | { status: 'loading' }
  | { status: 'signedOut' }
  | { status: 'needsRegistration'; firebaseUser: User }
  | { status: 'needsOnboarding'; firebaseUser: User; me: Me }
  | { status: 'ready'; firebaseUser: User; me: Me }
  | { status: 'error'; firebaseUser: User; message: string }

export type AuthContextValue = {
  state: AuthState
  /** サーバーから受け取った最新の自分のプロフィールを反映する（初期設定のあとなど） */
  setMe: (me: Me) => void
  /** GET /api/users/me をもう一度呼ぶ */
  reload: () => void
  signOut: () => Promise<void>
}

export const AuthContext = createContext<AuthContextValue | null>(null)

export function useAuth(): AuthContextValue {
  const value = useContext(AuthContext)
  if (!value) {
    throw new Error('useAuth は <AuthProvider> の中で使ってください')
  }
  return value
}
