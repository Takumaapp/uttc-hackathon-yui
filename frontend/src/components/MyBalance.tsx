// マイページの「売上金」（GET /api/users/me/balance）。売上金 ＝ 完了した売上 − 売上金で払った購入。
// 振込（出金）はデモの対象外。「売上金で買い物をする」で、売って → 買うの流れを見せる。
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { shortDateTime, yen } from '../lib/labels'
import type { BalanceResponse } from '../lib/types'

export function MyBalance() {
  const [data, setData] = useState<BalanceResponse | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    api<BalanceResponse>('GET', '/users/me/balance').then(
      (r) => {
        if (alive) setData(r)
      },
      (err: unknown) => {
        if (alive) setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [])

  return (
    <section className="stack">
      <h2 className="sec-h">売上金</h2>
      {error && <p className="error">{error}</p>}
      {!data && !error && <p className="muted">読み込み中…</p>}
      {data && (
        <>
          <div className="card balance-card">
            <p className="balance-amount">
              売上金 <b>{yen(data.balance)}</b>
            </p>
            <p className="note">振込はデモでは対象外です。</p>
            <Link to="/search" className="btn primary block">
              売上金で買い物をする
            </Link>
          </div>
          {data.history.length === 0 ? (
            <p className="muted">まだ売上金の動きはありません。商品が売れて取引が完了すると、ここに入ります。</p>
          ) : (
            <ul className="balance-list" aria-label="売上金の履歴">
              {data.history.map((h) => (
                <li key={`${h.kind}-${h.transactionId}`}>
                  <Link to={`/transactions/${h.transactionId}`} className="balance-row">
                    <span className="balance-main">
                      <span className="balance-title">{h.itemTitle}</span>
                      <span className="muted small">
                        {h.kind === 'sale' ? '売上' : '買い物'} ・ {shortDateTime(h.at)}
                      </span>
                    </span>
                    <span className={`balance-delta ${h.kind}`}>
                      {h.kind === 'sale' ? '+' : '−'}
                      {yen(h.amount)}
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  )
}
