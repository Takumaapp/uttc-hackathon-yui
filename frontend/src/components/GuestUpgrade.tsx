// ゲストのマイページに出す「アカウントを作って続ける」。
// 匿名ユーザーに Google / メールの認証情報をひも付ける（link）ので、ゲストのときのデータ（出品・いいね・探している条件）はそのまま残る。
import { useState, type FormEvent } from 'react'
import { EmailAuthProvider, linkWithCredential, linkWithPopup } from 'firebase/auth'
import { useAuth } from '../auth/AuthContext'
import { auth, googleProvider } from '../lib/firebase'
import { authErrorMessage } from '../lib/authErrors'

export function GuestUpgrade() {
  const { reload } = useAuth()
  const [open, setOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function run(action: () => Promise<unknown>) {
    setBusy(true)
    setError(null)
    try {
      await action()
      reload() // 登録できたので、ゲストの表示を消す
    } catch (err) {
      setError(authErrorMessage(err))
    }
    setBusy(false)
  }

  function linkGoogle() {
    void run(() => {
      if (!auth.currentUser) throw new Error('no user')
      return linkWithPopup(auth.currentUser, googleProvider)
    })
  }

  function linkEmail(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    void run(() => {
      if (!auth.currentUser) throw new Error('no user')
      return linkWithCredential(auth.currentUser, EmailAuthProvider.credential(email.trim(), password))
    })
  }

  if (!open) {
    return (
      <section className="card stack-s guest-upgrade">
        <p className="muted">ゲストのままだと、ブラウザのデータを消すと戻れません。</p>
        <button type="button" className="btn primary block" onClick={() => setOpen(true)}>
          アカウントを作って続ける
        </button>
      </section>
    )
  }

  return (
    <section className="card stack guest-upgrade">
      <h2 className="sec-h">アカウントを作って続ける</h2>
      <p className="muted">いまのデータ（出品・いいね・探している条件）はそのまま引き継がれます。</p>
      <button type="button" className="btn secondary block" onClick={linkGoogle} disabled={busy}>
        Google で登録する
      </button>
      <p className="divider">
        <span>または メールアドレスで</span>
      </p>
      <form className="stack" onSubmit={linkEmail} noValidate>
        <div className="field">
          <label htmlFor="guest-email">メールアドレス</label>
          <input
            id="guest-email"
            type="email"
            autoComplete="email"
            inputMode="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </div>
        <div className="field">
          <label htmlFor="guest-password">
            パスワード<span className="hint">6文字以上</span>
          </label>
          <input
            id="guest-password"
            type="password"
            autoComplete="new-password"
            minLength={6}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </div>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <button type="submit" className="btn primary block" disabled={busy}>
          {busy ? '登録中…' : '登録する'}
        </button>
      </form>
      <button type="button" className="btn ghost block" onClick={() => setOpen(false)} disabled={busy}>
        閉じる
      </button>
    </section>
  )
}
