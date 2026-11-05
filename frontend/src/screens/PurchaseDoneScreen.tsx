// 購入完了。ここから取引画面へ進む。
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { ItemMini } from '../components/ItemMini'
import { api } from '../lib/api'
import { celebrateOnce } from '../lib/celebrate'
import type { Transaction, TransactionDetailResponse } from '../lib/types'

export function PurchaseDoneScreen() {
  const { txId } = useParams()
  const [tx, setTx] = useState<Transaction | null>(null)

  useEffect(() => {
    celebrateOnce(`purchase:${txId}`, '購入しました！')
  }, [txId])

  useEffect(() => {
    let alive = true
    api<TransactionDetailResponse>('GET', `/transactions/${txId}`).then(
      (r) => {
        if (alive) setTx(r.transaction)
      },
      () => {}, // 読めなくても「取引画面へ」から進める
    )
    return () => {
      alive = false
    }
  }, [txId])

  return (
    <main className="screen tabbed center">
      <section className="done stack">
        <span className="done-ic" aria-hidden="true">
          ✓
        </span>
        <h1>購入しました</h1>
        <p className="muted">
          {tx ? `${tx.seller.displayName}さんに通知しました。` : '出品者に通知しました。'}発送されたらお知らせします。
        </p>
        {tx && <ItemMini title={tx.item.title} price={tx.price} thumbnailUrl={tx.item.thumbnailUrl} />}
        <Link to={`/transactions/${txId}`} className="btn primary block">
          取引画面へ
        </Link>
        <Link to="/" className="btn ghost block">
          ホームへ
        </Link>
      </section>
    </main>
  )
}
