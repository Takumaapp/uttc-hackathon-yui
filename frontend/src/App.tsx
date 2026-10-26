// ログインの段階を見て、出す画面を決める（画面の切り替えはまだ少ないので、ルーターは使わない）。
import { useAuth } from './auth/AuthContext'
import { HomeScreen } from './screens/HomeScreen'
import { LoginScreen } from './screens/LoginScreen'
import { OnboardingScreen } from './screens/OnboardingScreen'

export default function App() {
  const { state, reload, signOut } = useAuth()

  switch (state.status) {
    case 'loading':
      return (
        <main className="screen center" aria-busy="true">
          <p className="muted">読み込み中…</p>
        </main>
      )
    case 'signedOut':
      return <LoginScreen />
    case 'needsRegistration':
    case 'needsOnboarding':
      return <OnboardingScreen />
    case 'ready':
      return <HomeScreen me={state.me} />
    case 'error':
      return (
        <main className="screen center">
          <section className="card stack">
            <p className="error" role="alert">
              {state.message}
            </p>
            <button type="button" className="btn primary block" onClick={reload}>
              もう一度試す
            </button>
            <button type="button" className="btn ghost block" onClick={() => void signOut()}>
              ログアウト
            </button>
          </section>
        </main>
      )
  }
}
