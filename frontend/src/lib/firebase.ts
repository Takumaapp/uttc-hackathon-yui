// Firebase の初期化（ログインの仕組みだけを使う。Analytics などは使わない）。
// 設定値は frontend/.env.local の VITE_FIREBASE_* から読む（README の「ローカルでの動かし方」）。
import { initializeApp } from 'firebase/app'
import { GoogleAuthProvider, getAuth } from 'firebase/auth'

const config = {
  apiKey: import.meta.env.VITE_FIREBASE_API_KEY,
  authDomain: import.meta.env.VITE_FIREBASE_AUTH_DOMAIN,
  projectId: import.meta.env.VITE_FIREBASE_PROJECT_ID,
  appId: import.meta.env.VITE_FIREBASE_APP_ID,
}

// 設定が足りないと Firebase がわかりにくいエラーを出すので、先に気づけるようにする
const missing = Object.entries(config)
  .filter(([, value]) => !value)
  .map(([key]) => key)
if (missing.length > 0) {
  throw new Error(
    `Firebase の設定が足りません（${missing.join(', ')}）。frontend/.env.example を .env.local にコピーして値を入れてください。`,
  )
}

const app = initializeApp(config)

export const auth = getAuth(app)
auth.languageCode = 'ja' // Google のログイン画面やメールを日本語にする

export const googleProvider = new GoogleAuthProvider()
// 毎回アカウントを選べるようにする（共有のパソコンで別の人のアカウントのまま入らないように）
googleProvider.setCustomParameters({ prompt: 'select_account' })
