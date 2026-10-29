// マイページの「購入した商品」「売れた商品」（GET /api/users/me/transactions?role=buyer|seller）。
// 1 行押すと取引画面へ。状態は「自分が次にすること」の言葉で出す。
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { transactionStatusLabel, yen } from '../lib/labels'
import type { Page, Transaction, TransactionRole } from '../lib/types'

const tabs: { value: TransactionRole; label: string }[] = [
  { value: 'buyer', label: '購入した商品' },
  { value: 'seller', label: '売れた商品' },
]

// 自分の番（発送・受取評価・出品者評価）なら目立たせる
const myTurn = new Set(['ship', 'receive_and_review', 'seller_review'])

function listPath(role: TransactionRole, cursor?: string): string {
  const q = new URLSearchParams({ role })
  if (cursor) q.set('cursor', cursor)
  return `/users/me/transactions?${q.toString()}`
}

export function MyTransactions() {
  const [role, setRole] = useState<TransactionRole>('buyer')
  const [items, setItems] = useState<Transaction[] | null>(null)
  const [cursor, setCursor] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    api<Page<Transaction>>('GET', listPath(role)).then(
      (page) => {
        if (!alive) return
        setItems(page.items)
        setCursor(page.nextCursor)
        setError(null)
      },
      (err: unknown) => {
        if (alive) setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [role])

  async function more() {
    if (!cursor) return
    try {
      const page = await api<Page<Transaction>>('GET', listPath(role, cursor))
      setItems((prev) => [...(prev ?? []), ...page.items])
      setCursor(page.nextCursor)
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    }
  }

  return (
    <section className="stack">
      <h2 className="sec-h">取引</h2>
      <div className="tabs" role="tablist" aria-label="取引">
        {tabs.map((t) => (
          <button
            key={t.value}
            type="button"
            role="tab"
            aria-selected={role === t.value}
            onClick={() => {
              setItems(null)
              setRole(t.value)
            }}
          >
            {t.label}
          </button>
        ))}
      </div>
      {error && <p className="error">{error}</p>}
      {items === null && !error && <p className="muted">読み込み中…</p>}
      {items?.length === 0 && <p className="muted">まだありません。</p>}
      {items && items.length > 0 && (
        <ul className="tx-list">
          {items.map((t) => (
            <li key={t.id}>
              <Link to={`/transactions/${t.id}`} className="mini">
                <span className="mini-ph">{t.item.thumbnailUrl ? <img src={t.item.thumbnailUrl} alt="" /> : null}</span>
                <span className="mini-main">
                  <span className="mini-t">{t.item.title}</span>
                  <span className="mini-p">{yen(t.price)}</span>
                </span>
                <span className={`tx-status ${myTurn.has(t.nextAction) ? 'turn' : t.status === 'completed' ? 'done' : ''}`}>
                  {transactionStatusLabel(t.status, t.myRole)}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {cursor && (
        <button type="button" className="btn secondary block" onClick={() => void more()}>
          もっと見る
        </button>
      )}
    </section>
  )
}
