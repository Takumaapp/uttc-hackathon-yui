// 値下げ交渉の入力シート（下からせり上がる）。買い手が希望の値段と、ひとこと（任意）を送る。
// 範囲は出品価格の 50% 以上・出品価格より安く（サーバーも同じルールで確かめる）。出し直すと前の提案と置きかわる。
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { portalRoot } from '../lib/phoneFrame'
import { ApiError } from '../lib/api'
import { insightBudgetCenter, insightPeople, useItemInsight } from '../lib/itemInsight'
import { yen } from '../lib/labels'
import {
  minOfferPrice,
  OFFER_MESSAGE_MAX,
  OFFER_VALID_HOURS,
  offerSuggestions,
  postOffer,
  type Offer,
} from '../lib/offers'
import type { ItemDetail } from '../lib/types'

type Props = {
  itemId: string
  title: string
  listingPrice: number
  /** 商品の条件（あれば「この条件の予算の中心」を出す） */
  item?: ItemDetail
  /** いま出している提案があれば、その値段を入れておく */
  initialPrice?: number
  onClose: () => void
  onSent: (offer: Offer) => void
}

export function OfferSheet({ itemId, title, listingPrice, item, initialPrice, onClose, onSent }: Props) {
  const sheetRef = useRef<HTMLDivElement>(null)
  const min = minOfferPrice(listingPrice)
  const [price, setPrice] = useState(initialPrice != null ? String(initialPrice) : '')
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    sheetRef.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', onKey)
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = prevOverflow
    }
  }, [onClose])

  // 「着なくなったら」（ResaleCard）と同じ price-insight。3 人未満・予算なしなら出さない（k = 3）
  const insight = useItemInsight(item)
  const seekers = insightPeople(insight)
  const center = insightBudgetCenter(insight)
  const showBudget = seekers != null && center != null
  // 金額のめやす。「みんなの予算」（予算の中心）が入れられる範囲（出品価格の半額以上・出品価格より安い）なら、それ自体も 1 つ足す
  // （めやすの金額と同じなら、その金額にラベルを付けるだけ）
  const budgetInRange = showBudget && center < listingPrice && center >= (min ?? Infinity)
  const suggestions = offerSuggestions(listingPrice)
  const chips: { price: number; label: string }[] = suggestions.map((p) => ({ price: p, label: yen(p) }))
  if (budgetInRange) {
    const label = `みんなの予算 ${yen(center)}`
    const at = chips.findIndex((c) => c.price === center)
    if (at >= 0) chips[at] = { price: center, label }
    else chips.push({ price: center, label })
  }
  chips.sort((a, b) => b.price - a.price) // 高い順に並べる（「みんなの予算」も金額の位置に入る）

  const n = price.trim() === '' ? null : Number(price)
  let problem: string | null = null
  if (n != null) {
    if (!Number.isInteger(n)) problem = '整数で入れてください。'
    else if (min != null && n < min) problem = `${yen(min)}以上で入れてください（出品価格の半額以上）。`
    else if (n >= listingPrice) problem = `出品価格（${yen(listingPrice)}）より安い金額にしてください。`
  }
  const canSend = min != null && n != null && problem == null && !busy

  async function send() {
    if (!canSend || n == null) return
    setBusy(true)
    setError(null)
    try {
      onSent(await postOffer(itemId, n, message.trim()))
    } catch (err) {
      if (err instanceof ApiError && err.code === 'ITEM_NOT_AVAILABLE') setError('この商品は今は値下げ交渉できません。')
      else if (err instanceof ApiError && err.code === 'NEGOTIATION_NOT_ACCEPTED') setError('この商品は値下げ交渉を受け付けていません。')
      else setError(err instanceof Error ? err.message : '送れませんでした。')
      setBusy(false)
    }
  }

  return createPortal(
    <div className="sheet-wrap">
      <button type="button" className="sheet-backdrop" aria-label="値下げ交渉を閉じる" onClick={onClose} />
      <div className="sheet" role="dialog" aria-modal="true" aria-labelledby="offer-sheet-title" tabIndex={-1} ref={sheetRef}>
        <div className="sheet-head">
          <h2 id="offer-sheet-title">値下げを交渉する</h2>
          <button type="button" className="icon-btn" aria-label="閉じる" onClick={onClose}>
            ×
          </button>
        </div>
        <div className="sheet-body stack">
          <p className="offer-target">
            <span className="offer-target-t">{title}</span>
            <span className="offer-target-p">出品価格 {yen(listingPrice)}</span>
          </p>

          <div className="field">
            <label htmlFor="offer-price">希望の金額</label>
            <div className="with-unit">
              <span className="unit">¥</span>
              <input
                id="offer-price"
                type="text"
                inputMode="numeric"
                autoComplete="off"
                value={price === '' ? '' : Number(price).toLocaleString('ja-JP')}
                aria-invalid={problem != null}
                aria-describedby="offer-price-hint"
                // カンマつきで見せるので、全角の数字を半角にして、数字だけを残す
                onChange={(e) => setPrice(e.target.value.replace(/[０-９]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0)).replace(/\D/g, '').slice(0, 9))}
              />
            </div>
            <span id="offer-price-hint" className="hint">
              {min != null
                ? `${yen(min)} 〜 ${yen(listingPrice - 1)} で入れられます（出品価格の半額以上）`
                : 'この価格の商品は値下げ交渉できません'}
            </span>
            {problem && <span className="field-error">{problem}</span>}
            {showBudget && (
              <p className="offer-budget">
                この条件の予算の中心 <b>{yen(center)}</b>（探している人 {seekers}人）
              </p>
            )}
            <div className="offer-chips" role="group" aria-label="金額のめやす">
              {chips.map((c) => (
                <button
                  key={c.price}
                  type="button"
                  className={c.price === n ? 'chip near-budget' : 'chip'}
                  aria-pressed={c.price === n}
                  onClick={() => setPrice(String(c.price))}
                >
                  {c.label}
                </button>
              ))}
            </div>
          </div>

          <div className="field">
            <label htmlFor="offer-message">
              ひとこと <span className="hint">（任意・{OFFER_MESSAGE_MAX}文字まで）</span>
            </label>
            <textarea
              id="offer-message"
              className="offer-message"
              rows={3}
              maxLength={OFFER_MESSAGE_MAX}
              value={message}
              placeholder="例：購入を検討しています。この金額でいかがでしょうか。"
              onChange={(e) => setMessage(e.target.value)}
            />
          </div>

          <p className="note">
            承認されると、あなただけが{OFFER_VALID_HOURS}時間、その金額で買えます。ほかの人は元の価格のままで、先に買った人が商品を手に入れます。
          </p>

          {error && (
            <p className="error" role="alert">
              {error}
            </p>
          )}
          <button type="button" className="btn primary block" disabled={!canSend} onClick={() => void send()}>
            {busy ? '送っています…' : initialPrice != null ? 'この金額で出し直す' : 'この金額で交渉する'}
          </button>
        </div>
      </div>
    </div>,
    portalRoot(),
  )
}
