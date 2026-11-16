// 購入確認（POST /api/items/{itemId}/purchase）。疑似決済なので、実際のお金は動かない。
// 支払い方法は 3 つ（クレジットカード・コンビニ払い・売上金）。売上金は残高が商品代金以上のときだけ選べる
// （残高はサーバーが購入のときに改めて確かめる）。配送先はデモ用の固定の住所（住所の登録はまだ作っていない）。
import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ItemMini } from '../components/ItemMini'
import { PageHeader } from '../components/PageHeader'
import { api, ApiError } from '../lib/api'
import { shippingLabels, yen } from '../lib/labels'
import { fetchMyOffer, remainingLabel, usableOffer, type Offer } from '../lib/offers'
import type { BalanceResponse, ItemDetail, ItemResponse, Me, TransactionResponse } from '../lib/types'

type Method = 'card' | 'konbini' | 'balance'

export function PurchaseScreen({ me }: { me: Me }) {
  const { itemId } = useParams()
  const navigate = useNavigate()
  const [item, setItem] = useState<ItemDetail | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [balance, setBalance] = useState<number | null>(null)
  const [method, setMethod] = useState<Method>('card')
  const [myOffer, setMyOffer] = useState<Offer | null>(null) // 値下げ交渉：承認済みなら、その値段で買える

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

  useEffect(() => {
    let alive = true
    fetchMyOffer(itemId ?? '').then(
      (o) => {
        if (alive) setMyOffer(o)
      },
      () => {}, // 読めなければ、元の価格で進める
    )
    return () => {
      alive = false
    }
  }, [itemId])

  useEffect(() => {
    let alive = true
    api<BalanceResponse>('GET', '/users/me/balance').then(
      (r) => {
        if (alive) setBalance(r.balance)
      },
      () => {
        if (alive) setBalance(0) // 読めなければ、売上金は選べないことにする
      },
    )
    return () => {
      alive = false
    }
  }, [])

  // 交渉成立価格（承認済みで期限内の提案）。表示のためだけ：実際の値段はサーバーが提案から決める（クライアントの値は送らない）
  const deal = item?.price != null ? usableOffer(myOffer) : null
  const listPrice = item?.price ?? 0
  const price = deal ? Math.min(deal.price, listPrice) : listPrice
  const shortBy = balance === null ? 0 : Math.max(0, price - balance)
  const balanceOk = balance !== null && shortBy === 0
  const chosen: Method = method === 'balance' && !balanceOk ? 'card' : method

  async function confirm() {
    if (!item) return
    setBusy(true)
    setError(null)
    try {
      const r = await api<TransactionResponse>('POST', `/items/${item.id}/purchase`, { paymentMethod: chosen })
      navigate(`/transactions/${r.transaction.id}/done`, { replace: true })
    } catch (err) {
      if (err instanceof ApiError && err.code === 'ITEM_NOT_AVAILABLE') {
        setError('ひと足先に、ほかの人が購入しました。')
      } else if (err instanceof ApiError && err.code === 'INSUFFICIENT_BALANCE') {
        setError('売上金が足りません。ほかの支払い方法を選んでください。')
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
    <main className="screen tabbed has-bar">
      <PageHeader title="購入手続き" back />
      <ItemMini title={item.title} price={price} thumbnailUrl={item.media.find((m) => m.type === 'photo')?.url ?? null} />

      {deal && (
        <p className="deal-banner" role="status">
          <span className="deal-banner-main">
            交渉成立価格 <b>{yen(price)}</b>（元の価格 {yen(listPrice)}）
          </span>
          <span className="deal-banner-sub">{remainingLabel(deal.expiresAt)}、この価格で買えます</span>
        </p>
      )}

      <fieldset className="pay-list">
        <legend>支払い方法</legend>
        <label className="pay-row">
          <input type="radio" name="pay" checked={chosen === 'card'} onChange={() => setMethod('card')} />
          <span className="pay-body">
            <span className="pay-name">クレジットカード</span>
            <span className="pay-sub">VISA •••• 4242（デモ）</span>
          </span>
        </label>
        <label className="pay-row">
          <input type="radio" name="pay" checked={chosen === 'konbini'} onChange={() => setMethod('konbini')} />
          <span className="pay-body">
            <span className="pay-name">コンビニ払い</span>
            <span className="pay-sub">デモのため、すぐ支払い済みになります</span>
          </span>
        </label>
        <label className={`pay-row highlight${balanceOk ? '' : ' disabled'}`}>
          <input
            type="radio"
            name="pay"
            checked={chosen === 'balance'}
            disabled={!balanceOk}
            onChange={() => setMethod('balance')}
          />
          <span className="pay-body">
            <span className="pay-name">売上金で払う</span>
            <span className="pay-sub">{balance === null ? '残高を確認しています…' : `売上金 ${yen(balance)}`}</span>
            {balance !== null && !balanceOk && <span className="pay-short">あと{yen(shortBy)}足りません</span>}
          </span>
        </label>
      </fieldset>

      <dl className="kv-list">
        <div className="kv">
          <dt>配送先</dt>
          <dd>
            <span className="kv-line">{me.displayName} 様</span>
            <span className="kv-line">東京都○○区○○ 1-2-3</span>
            <span className="kv-sub">デモ用の住所です</span>
          </dd>
        </div>
        <div className="kv">
          <dt>配送方法</dt>
          <dd>
            <span className="kv-line">{item.shippingMethod ? shippingLabels[item.shippingMethod] : '—'}</span>
            <span className="kv-sub">送料は出品者が払います</span>
          </dd>
        </div>
      </dl>

      <dl className="kv-list">
        <div className="kv">
          <dt>商品代金</dt>
          <dd>{deal ? `${yen(price)}（交渉成立価格）` : yen(price)}</dd>
        </div>
        <div className="kv">
          <dt>送料</dt>
          <dd>¥0（込み）</dd>
        </div>
        <div className="kv total">
          <dt>支払い金額</dt>
          <dd className="price">{yen(price)}</dd>
        </div>
      </dl>

      <p className="note">🔒 デモのため、実際の支払いは発生しません。</p>

      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}

      {/* 画面の下に貼りつく帯：支払い金額と確定ボタン（スクロールしなくても押せる）。帯が出ている間は下のタブを隠す */}
      <div className="sticky-bar" role="region" aria-label="購入の確定">
        <p className="sb-price">
          <span className="sb-label">支払い金額</span> <b>{yen(price)}</b>
          {deal && <s className="sb-was">{yen(listPrice)}</s>}
        </p>
        <div className="sb-row">
          <button type="button" className="btn primary sb-main" disabled={busy || !canBuy} onClick={() => void confirm()}>
            {canBuy ? (busy ? '購入しています…' : '購入を確定する') : 'この商品は購入できません'}
          </button>
        </div>
      </div>
    </main>
  )
}
