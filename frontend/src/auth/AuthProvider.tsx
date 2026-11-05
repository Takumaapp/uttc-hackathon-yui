import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { onAuthStateChanged, signOut as firebaseSignOut, type User } from 'firebase/auth'
import { auth } from '../lib/firebase'
import { api, ApiError } from '../lib/api'
import { registerGuest } from '../lib/guest'
import type { Me, UserResponse } from '../lib/types'
import { AuthContext, type AuthState } from './AuthContext'

// 流れ（docs/api-design.md 1 章）：
// Firebase でログイン → GET /api/users/me → 403 USER_NOT_REGISTERED なら初期設定画面へ
export function AuthProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<AuthState>({ status: 'loading' })
  // ログアウト・別のアカウントへの切り替えのあとに、古い問い合わせの結果で上書きしないための番号
  const requestId = useRef(0)

  const loadMe = useCallback(async (firebaseUser: User) => {
    const id = ++requestId.current
    setState({ status: 'loading' })
    try {
      let { user } = await api<UserResponse>('GET', '/users/me')
      // ゲストは質問を飛ばす（途中で止まっていても、ここで初期設定まで済ませる）
      if (!user.onboarded && firebaseUser.isAnonymous) user = (await registerGuest()).user
      if (id !== requestId.current) return
      setState(stateFromMe(firebaseUser, user))
    } catch (err) {
      if (id !== requestId.current) return
      if (err instanceof ApiError && err.code === 'USER_NOT_REGISTERED') {
        if (firebaseUser.isAnonymous) {
          // ゲストは自動で登録して、そのままホームへ
          try {
            const { user } = await registerGuest()
            if (id !== requestId.current) return
            setState(stateFromMe(firebaseUser, user))
          } catch (e) {
            if (id !== requestId.current) return
            const message = e instanceof Error ? e.message : 'ゲストの準備ができませんでした。'
            setState({ status: 'error', firebaseUser, message })
          }
          return
        }
        setState({ status: 'needsRegistration', firebaseUser })
        return
      }
      const message = err instanceof Error ? err.message : 'プロフィールを読み込めませんでした。'
      setState({ status: 'error', firebaseUser, message })
    }
  }, [])

  useEffect(() => {
    // ログイン・ログアウト・ページを開き直したときに呼ばれる（Firebase がログイン状態を覚えている）
    return onAuthStateChanged(auth, (firebaseUser) => {
      if (firebaseUser) {
        void loadMe(firebaseUser)
      } else {
        requestId.current++
        setState({ status: 'signedOut' })
      }
    })
  }, [loadMe])

  const setMe = useCallback((me: Me) => {
    setState((prev) => ('firebaseUser' in prev ? stateFromMe(prev.firebaseUser, me) : prev))
  }, [])

  const reload = useCallback(() => {
    if (auth.currentUser) void loadMe(auth.currentUser)
  }, [loadMe])

  const signOut = useCallback(() => firebaseSignOut(auth), [])

  const value = useMemo(() => ({ state, setMe, reload, signOut }), [state, setMe, reload, signOut])

  return <AuthContext value={value}>{children}</AuthContext>
}

function stateFromMe(firebaseUser: User, me: Me): AuthState {
  return me.onboarded
    ? { status: 'ready', firebaseUser, me }
    : { status: 'needsOnboarding', firebaseUser, me }
}
