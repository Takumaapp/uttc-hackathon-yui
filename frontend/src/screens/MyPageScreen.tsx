// マイページ「あなたの需要レポート」（2026-11-07）：上から、プロフィール（小さく）→ 需要レポート → 取引中（次にやること）
// → クイックタイル（出品・購入と売れた物・いいね/保存・探してます・オファー・データ分析）→ メッセージ → 設定とアカウント。
// 読み込みはブロックごとに別々（1 つ失敗しても、ほかは出る）。ゲストは売上のブロックを隠し、「アカウントを作って続ける」を上に出す。
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { Disclosure } from '../components/Disclosure'
import { DmThreadList } from '../components/DmThreadList'
import { GuestUpgrade } from '../components/GuestUpgrade'
import { MyBalance } from '../components/MyBalance'
import { MyInProgress } from '../components/MyInProgress'
import { MyReport } from '../components/MyReport'
import { MySettings, ProfileEditor } from '../components/MySettings'
import { MyTiles } from '../components/MyTiles'
import { MyWatches } from '../components/MyWatches'
import { PageHeader } from '../components/PageHeader'
import { ReceivedOffers } from '../components/ReceivedOffers'
import { api } from '../lib/api'
import { fetchAllTransactions } from '../lib/mypage'
import { useLoad } from '../lib/useLoad'
import type { BalanceResponse, InsightsOverview, LikelyItemsResponse, Me } from '../lib/types'

export function MyPageScreen({ me }: { me: Me }) {
  const { state } = useAuth()
  const isGuest = 'firebaseUser' in state && state.firebaseUser.isAnonymous
  const [editing, setEditing] = useState(false)

  const insights = useLoad(() => api<InsightsOverview>('GET', '/users/me/insights'))
  const balance = useLoad(() => api<BalanceResponse>('GET', '/users/me/balance'))
  // 売上金はふだんゲストには出さない（試すだけの人には関係が薄い）。ただし実際に売れた・売上金が動いたゲストには出す
  const showSales = !isGuest || (balance.status === 'ok' && (balance.data.balance > 0 || balance.data.history.length > 0))
  const likely = useLoad(() => api<LikelyItemsResponse>('GET', '/users/me/likely-items'))
  const buyerTx = useLoad(() => fetchAllTransactions('buyer'))
  const sellerTx = useLoad(() => fetchAllTransactions('seller'))

  const dealsCount =
    buyerTx.status === 'ok' && sellerTx.status === 'ok' ? String(buyerTx.data.length + sellerTx.data.length) : null

  return (
    <main className="screen tabbed">
      <PageHeader title="マイページ" />

      <section className="profile-row" aria-label="プロフィール">
        <span className="avatar" aria-hidden="true">
          {[...me.displayName][0] ?? '?'}
        </span>
        <span className="profile-name">
          <strong>{me.displayName}</strong>
          {isGuest && <span className="guest-chip">ゲスト</span>}
        </span>
        <button type="button" className="profile-edit" aria-expanded={editing} onClick={() => setEditing(!editing)}>
          プロフィール編集
        </button>
      </section>
      {editing && <ProfileEditor me={me} onClose={() => setEditing(false)} />}

      {/* ショートカットのタイルは、プロフィールのすぐ下（最初の画面に収める） */}
      <MyTiles dealsCount={dealsCount} />

      {isGuest && <GuestUpgrade />}

      <MyReport insights={insights} balance={balance} sellerTx={sellerTx} likely={likely} hideSales={!showSales} />

      <MyInProgress buyer={buyerTx} seller={sellerTx} />

      {/* 値下げ交渉：届いたら出す（なければ何も出さない） */}
      <ReceivedOffers limit={3} hideWhenEmpty heading="届いた交渉" moreTo="/offers" />

      {/* 見張っている服（需要チェックの「この服を見張る」。なければ出さない） */}
      <MyWatches />

      {showSales && (
        <Disclosure title="売上金の履歴・売上金で買い物" hint="売上金の動き">
          <MyBalance />
        </Disclosure>
      )}

      <section className="stack">
        <div className="sec-row">
          <h2 className="sec-h">メッセージ</h2>
          <Link to="/messages" className="sec-link">
            すべて見る
          </Link>
        </div>
        <DmThreadList limit={3} showMore={false} />
      </section>

      <MySettings me={me} isGuest={isGuest} onEditProfile={() => setEditing(true)} />
    </main>
  )
}
