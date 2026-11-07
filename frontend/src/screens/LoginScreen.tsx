// ログイン画面：Google でログイン、またはメールアドレス＋パスワード（ログイン / 新規登録の切り替え）。
import { useState, type FormEvent } from 'react'
import { createUserWithEmailAndPassword, signInWithEmailAndPassword, signInWithPopup } from 'firebase/auth'
import { auth, googleProvider } from '../lib/firebase'
import { Wordmark } from '../components/Logo'
import { authErrorMessage } from '../lib/authErrors'
import { useGuestSignIn } from '../lib/guest'

type Mode = 'signIn' | 'signUp'

export function LoginScreen() {
  const [mode, setMode] = useState<Mode>('signIn')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const guest = useGuestSignIn()

  // ログインに成功すると AuthProvider が気づいて次の画面に進むので、ここでは失敗だけを扱う
  async function run(action: () => Promise<unknown>) {
    setBusy(true)
    setError(null)
    try {
      await action()
    } catch (err) {
      setError(authErrorMessage(err))
      setBusy(false)
    }
  }

  function handleGoogle() {
    void run(() => signInWithPopup(auth, googleProvider))
  }

  function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const trimmed = email.trim()
    void run(() =>
      mode === 'signIn'
        ? signInWithEmailAndPassword(auth, trimmed, password)
        : createUserWithEmailAndPassword(auth, trimmed, password),
    )
  }

  function switchMode(next: Mode) {
    setMode(next)
    setError(null)
  }

  return (
    <main className="screen">
      <header className="brand">
        <h1>
          <Wordmark size={56} stacked />
        </h1>
        <p className="muted">探している人が見えるから、売れる物がわかる。</p>
      </header>

      <section className="card stack guest-cta">
        <button type="button" className="btn primary block guest-btn" onClick={() => void guest.start()} disabled={busy || guest.busy}>
          {guest.busy ? '準備しています…' : 'ゲストで試す（登録なし）'}
        </button>
        <p className="muted guest-note">メールアドレスもパスワードも要りません。あとからアカウントにできます。</p>
        {guest.error && (
          <p className="error" role="alert">
            {guest.error}
          </p>
        )}
      </section>

      <section className="card stack">
        <button type="button" className="btn secondary block" onClick={handleGoogle} disabled={busy || guest.busy}>
          <GoogleIcon />
          Google でログイン
        </button>

        <p className="divider">
          <span>または メールアドレスで</span>
        </p>

        <div className="seg" role="group" aria-label="ログインか新規登録か">
          <button
            type="button"
            aria-pressed={mode === 'signIn'}
            className="seg-btn"
            onClick={() => switchMode('signIn')}
          >
            ログイン
          </button>
          <button
            type="button"
            aria-pressed={mode === 'signUp'}
            className="seg-btn"
            onClick={() => switchMode('signUp')}
          >
            新規登録
          </button>
        </div>

        <form className="stack" onSubmit={handleSubmit} noValidate>
          <div className="field">
            <label htmlFor="email">メールアドレス</label>
            <input
              id="email"
              type="email"
              autoComplete="email"
              inputMode="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
          </div>
          <div className="field">
            <label htmlFor="password">パスワード{mode === 'signUp' && <span className="hint">6文字以上</span>}</label>
            <input
              id="password"
              type="password"
              autoComplete={mode === 'signIn' ? 'current-password' : 'new-password'}
              required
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
            {busy ? '確認中…' : mode === 'signIn' ? 'ログインする' : '登録する'}
          </button>
        </form>
      </section>
    </main>
  )
}

function GoogleIcon() {
  return (
    <svg className="ic" viewBox="0 0 48 48" aria-hidden="true">
      <path fill="#FFC107" d="M43.6 20.5H42V20H24v8h11.3C33.7 32.7 29.2 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 12.9 4 4 12.9 4 24s8.9 20 20 20 20-8.9 20-20c0-1.3-.1-2.4-.4-3.5z" />
      <path fill="#FF3D00" d="M6.3 14.7l6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 16.3 4 9.7 8.3 6.3 14.7z" />
      <path fill="#4CAF50" d="M24 44c5.2 0 9.9-2 13.4-5.2l-6.2-5.2C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.3-11.3-8l-6.5 5C9.5 39.6 16.2 44 24 44z" />
      <path fill="#1976D2" d="M43.6 20.5H42V20H24v8h11.3c-.8 2.2-2.2 4.2-4.1 5.6l6.2 5.2C37 39.2 44 34 44 24c0-1.3-.1-2.4-.4-3.5z" />
    </svg>
  )
}
