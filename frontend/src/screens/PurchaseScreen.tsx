// 購入確認（POST /api/items/{itemId}/purchase）。疑似決済なので、実際のお金は動かない。
// 配送先はデモ用の固定の住所（住所の登録はまだ作っていない）。
import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ItemMini } from '../components/ItemMini'
import { PageHeader } from '../components/PageHeader'
import { api, ApiError } from '../lib/api'
import { shippingLabels, yen } from '../lib/labels'
import type { ItemDetail, ItemResponse, Me, TransactionResponse } from '../lib/types'

export function PurchaseScreen({ me }: { me: Me }) {
  const { itemId } = useParams()
  const navigate = useNavigate()
  const [item, setItem] = useState<ItemDetail | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let alive = true
    api<ItemResponse>('GET', `/items/${itemId}`).then(
      (r) => {
        if (alive) setItem(r.item)
      },
      (err: unknown) => {
        if (alive) setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [itemId])

  async function confirm() {
    if (!item) return
    setBusy(true)
    setError(null)
    try {
      const r = await api<TransactionResponse>('POST', `/items/${item.id}/purchase`, { paymentMethod: 'mock' })
      navigate(`/transactions/${r.transaction.id}/done`, { replace: true })
    } catch (err) {
      if (err instanceof ApiError && err.code === 'ITEM_NOT_AVAILABLE') {
        setError('ひと足先に、ほかの人が購入しました。')
      } else if (err instanceof ApiError && err.code === 'CANNOT_BUY_OWN_ITEM') {
        setError('自分の商品は購入できません。')
      } else {
        setError(err instanceof Error ? err.message : '購入できませんでした。')
      }
      setBusy(false)
    }
  }

  if (!item) {
    return (
      <main className="screen tabbed">
        <PageHeader title="購入手続き" back />
        {error ? <p className="error">{error}</p> : <p className="muted">読み込み中…</p>}
      </main>
    )
  }

  const canBuy = item.status === 'listed' && !item.isMine
  return (
    <main className="screen tabbed">
      <PageHeader title="購入手続き" back />
      <ItemMini title={item.title} price={item.price} thumbnailUrl={item.media.find((m) => m.type === 'photo')?.url ?? null} />

      <dl className="kv-list">
        <div className="kv">
          <dt>支払い方法</dt>
          <dd>アプリ内の疑似決済（実際のお金は動きません）</dd>
        </div>
        <div className="kv">
          <dt>配送先</dt>
          <dd>東京都○○区○○ 1-2-3　{me.displayName} 様（デモ用）</dd>
        </div>
        <div className="kv">
          <dt>配送方法</dt>
          <dd>{item.shippingMethod ? shippingLabels[item.shippingMethod] : '—'}（送料は出品者負担）</dd>
        </div>
      </dl>

      <dl className="kv-list">
        <div className="kv">
          <dt>商品代金</dt>
          <dd>{yen(item.price)}</dd>
        </div>
        <div className="kv">
          <dt>送料</dt>
          <dd>¥0（込み）</dd>
        </div>
        <div className="kv total">
          <dt>支払い金額</dt>
          <dd className="price">{yen(item.price)}</dd>
        </div>
      </dl>

      <p className="note">🔒 デモのため、実際の支払いは発生しません。</p>

      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}

      <div className="cta-bar">
        <button type="button" className="btn primary block" disabled={busy || !canBuy} onClick={() => void confirm()}>
          {canBuy ? (busy ? '購入しています…' : '購入を確定する') : 'この商品は購入できません'}
        </button>
      </div>
    </main>
  )
}
