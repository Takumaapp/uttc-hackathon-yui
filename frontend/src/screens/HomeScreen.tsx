// ホーム（仮）：ログインできたことを確かめるための画面。商品一覧などはあとで作る。
import type { Me } from '../lib/types'
import { useAuth } from '../auth/AuthContext'

const genderLabels: Record<Me['gender'], string> = {
  male: 'メンズ',
  female: 'レディース',
  other: 'その他',
  unspecified: '回答しない',
}

export function HomeScreen({ me }: { me: Me }) {
  const { signOut } = useAuth()

  return (
    <main className="screen">
      <header className="page-head">
        <h1>需要が見えるフリマ</h1>
      </header>

      <section className="card stack">
        <p className="signed-in">
          ログイン中：<strong>{me.displayName}</strong>
        </p>
        <p className="muted">
          {me.heightCm ? `${me.heightCm}cm` : '身長 未設定'}・{genderLabels[me.gender]}
        </p>
        <button type="button" className="btn secondary block" onClick={() => void signOut()}>
          ログアウト
        </button>
      </section>
    </main>
  )
}
