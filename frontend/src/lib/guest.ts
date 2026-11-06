// ゲスト（Firebase の匿名ログイン）まわりの共通処理。
// ゲストは登録なしで 1 タップ。訪問者ごとに別の Firebase ユーザーができる（共有アカウントは使わない）。
import { useCallback, useState } from 'react'
import { signInAnonymously } from 'firebase/auth'
import { auth } from './firebase'
import { FirebaseError } from 'firebase/app'
import { authErrorMessage } from './authErrors'
import { api } from './api'
import type { UserResponse } from './types'

function randomSuffix(): string {
  const bytes = new Uint8Array(2)
  crypto.getRandomValues(bytes)
  return String((bytes[0] * 256 + bytes[1]) % 10000).padStart(4, '0')
}

/**
 * 匿名ユーザーをアプリのユーザーとして登録する（表示名は「ゲスト＋数字 4 桁」）。
 * 身長・よく着る服は登録しない。初期設定画面（OnboardingScreen）で本人に答えてもらう。
 * 何度呼んでも安全（register は 2 回目以降 200 で同じユーザーが返る）。
 */
export async function registerGuest(): Promise<UserResponse> {
  const displayName = `ゲスト${randomSuffix()}`
  return api<UserResponse>('POST', '/auth/register', { displayName })
}

/** 「ゲストで試す」ボタン用。成功すると AuthProvider が気づいて自動で登録し、初期設定画面（2 つの質問）へ進む。 */
export function useGuestSignIn() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const start = useCallback(async () => {
    setBusy(true)
    setError(null)
    try {
      await signInAnonymously(auth)
    } catch (err) {
      if (err instanceof FirebaseError && err.code === 'auth/operation-not-allowed') {
        // Firebase コンソールで「匿名」のログイン方法がまだ有効になっていない
        setError('ゲストで試す機能は、いま準備中です。Google かメールアドレスでお入りください。')
      } else {
        setError(authErrorMessage(err))
      }
      setBusy(false)
    }
  }, [])

  return { busy, error, start }
}
