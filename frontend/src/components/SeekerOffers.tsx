// 出品者の「探している人に値下げオファーを送る」（商品詳細・この商品の分析の画面）。
//   送る前：「○人に届きます」（探している人と同じ数え方・ラベル）。3 人未満・24 時間のあいだ・3 回送ったあとはボタンを無効にして理由を出す。
//   送ったあと：履歴（金額・届いた人数・送った時刻・そのうち買った人の数）。だれに届いたかは出品者にも見せない。
import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { portalRoot } from '../lib/phoneFrame'
import { ApiError } from '../lib/api'
import { remindAtLabel, yen } from '../lib/labels'
import { discountLabel, offerSuggestions } from '../lib/offers'
import {
  fetchSeekerOffers,
  reachLabel,
  SEEKER_MESSAGE_MAX,
  seekerReasonText,
  sendSeekerOffer,
  type SeekerOfferState,
} from '../lib/seekerOffers'
import { FlameIcon } from './Icons'

type Props = {
  itemId: string
  title: string
}

export function SeekerOfferPanel({ itemId, title }: Props) {
  const [state, setState] = useState<SeekerOfferState | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [open, setOpen] = useState(false)

  const load = useCallback(() => {
    fetchSeekerOffers(itemId).then(
      (s) => {
        setState(s)
        setError(null)
      },
      (err: unknown) => setError(err instanceof Error ? err.message : '読み込めませんでした。'),
    )
  }, [itemId])

  useEffect(() => {
    load()
  }, [load])

  if (!state) return error ? <p className="error">{error}</p> : null
  const reason = seekerReasonText(state)
  const hasHistory = state.sends.length > 0
  // 出品中でないときは、履歴があるときだけ出す
  if (state.blockedReason === 'unavailable' && !hasHistory) return null

  return (
    <section className="act-card seek-offer" aria-labelledby="seek-offer-h">
      <h2 className="act-h" id="seek-offer-h">
        探している人にオファーを送る
      </h2>
      {state.blockedReason !== 'unavailable' && (
        <>
          <p className="muted">
            この商品を探している人にだけ、値下げした金額で買えるオファーが届きます。だれに届いたかは、あなたにも分かりません。
          </p>
          <p className="seek-offer-reach" aria-live="polite">
            <FlameIcon size={16} />
            <span>
              <b className="hot-n">{reachLabel(state)}</b>
            </span>
          </p>
          <button type="button" className="btn primary block" disabled={!state.canSend} onClick={() => setOpen(true)}>
            探している人に値下げオファーを送る
          </button>
          {reason && (
            <p className="note seek-offer-reason" role="status">
              {reason}
            </p>
          )}
          <p className="note">
            送った回数：{state.sendsUsed}/{state.maxSends}回（24時間に1回・毎回前回より安い金額で）
          </p>
        </>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {hasHistory && (
        <div className="seek-offer-hist">
          <h3 className="ins-sub">送った履歴</h3>
          <ul className="seek-offer-list">
            {state.sends.map((s) => (
              <li key={s.id}>
                <span className="seek-offer-top">
                  <b className="seek-offer-price">{yen(s.price)}</b>
                  <span className="seek-offer-disc">{discountLabel(s.price, s.listingPrice)}</span>
                </span>
                <span className="seek-offer-meta">
                  {s.recipientCount}人に届きました ・ 購入 {s.purchasedCount}人
                </span>
                <span className="seek-offer-meta">{remindAtLabel(s.sentAt)}に送信</span>
                {s.message && <span className="seek-offer-msg">「{s.message}」</span>}
              </li>
            ))}
          </ul>
        </div>
      )}
      {open && (
        <SeekerOfferSheet
          itemId={itemId}
          title={title}
          state={state}
          onClose={() => setOpen(false)}
          onSent={(s) => {
            setState(s)
            setOpen(false)
          }}
          onBlocked={() => {
            setOpen(false)
            load() // 同時に別の端末で送った・商品の状態が変わったときは、いまの状態に合わせる
          }}
        />
      )}
    </section>
  )
}

type SheetProps = {
  itemId: string
  title: string
  state: SeekerOfferState
  onClose: () => void
  onSent: (s: SeekerOfferState) => void
  onBlocked: () => void
}

function SeekerOfferSheet({ itemId, title, state, onClose, onSent, onBlocked }: SheetProps) {
  const sheetRef = useRef<HTMLDivElement>(null)
  const sendingRef = useRef(false)
  const listing = state.listingPrice
  const min = state.minPrice
  const max = state.maxPrice
  const [price, setPrice] = useState('')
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

  const n = price.trim() === '' ? null : Number(price)
  let problem: string | null = null
  if (n != null) {
    if (!Number.isInteger(n)) problem = '整数で入れてください。'
    else if (n < min) problem = `${yen(min)}以上で入れてください（出品価格の半額以上）。`
    else if (n > max) {
      problem = state.sends.length > 0 ? `前回（${yen(state.sends[0].price)}）より安い金額にしてください。` : `出品価格（${yen(listing)}）より安い金額にしてください。`
    }
  }
  const canSend = max >= min && n != null && problem == null && !busy

  async function send() {
    if (!canSend || n == null || sendingRef.current) return // 連打しても 1 回だけ送る
    sendingRef.current = true
    setBusy(true)
    setError(null)
    try {
      onSent(await sendSeekerOffer(itemId, n, message.trim()))
    } catch (err) {
      if (err instanceof ApiError && (err.status === 409 || err.status === 429)) {
        onBlocked()
      } else {
        setError(err instanceof Error ? err.message : '送れませんでした。')
        setBusy(false)
        sendingRef.current = false
      }
    }
  }

  const chips = offerSuggestions(listing).filter((p) => p <= max)
  return createPortal(
    <div className="sheet-wrap">
      <button type="button" className="sheet-backdrop" aria-label="閉じる" onClick={onClose} />
      <div className="sheet" role="dialog" aria-modal="true" aria-labelledby="seek-sheet-title" tabIndex={-1} ref={sheetRef}>
        <div className="sheet-head">
          <h2 id="seek-sheet-title">探している人にオファーを送る</h2>
          <button type="button" className="icon-btn" aria-label="閉じる" onClick={onClose}>
            ×
          </button>
        </div>
        <div className="sheet-body stack">
          <p className="offer-target">
            <span className="offer-target-t">{title}</span>
            <span className="offer-target-p">出品価格 {yen(listing)}</span>
          </p>
          <p className="seek-offer-reach" aria-live="polite">
            <FlameIcon size={16} />
            <span>
              <b className="hot-n">{reachLabel(state)}</b>
            </span>
          </p>

          <div className="field">
            <label htmlFor="seek-price">オファーの金額</label>
            <div className="with-unit">
              <span className="unit">¥</span>
              <input
                id="seek-price"
                type="number"
                inputMode="numeric"
                min={min}
                max={max}
                value={price}
                aria-invalid={problem != null}
                aria-describedby="seek-price-hint"
                onChange={(e) => setPrice(e.target.value)}
              />
            </div>
            <span id="seek-price-hint" className="hint">
              {max >= min
                ? `${yen(min)} 〜 ${yen(max)} で入れられます（出品価格の半額以上${state.sends.length > 0 ? '・前回より安く' : ''}）`
                : 'これ以上は下げられません'}
            </span>
            {problem && <span className="field-error">{problem}</span>}
            <div className="offer-chips" role="group" aria-label="金額のめやす">
              {chips.map((p) => (
                <button key={p} type="button" className="chip" onClick={() => setPrice(String(p))}>
                  {yen(p)}
                </button>
              ))}
            </div>
          </div>

          <div className="field">
            <label htmlFor="seek-message">
              ひとこと <span className="hint">（任意・{SEEKER_MESSAGE_MAX}文字まで）</span>
            </label>
            <textarea
              id="seek-message"
              className="offer-message"
              rows={3}
              maxLength={SEEKER_MESSAGE_MAX}
              value={message}
              placeholder="例：探している方に、お得な金額でお譲りします。"
              onChange={(e) => setMessage(e.target.value)}
            />
          </div>

          <p className="note">
            届いた人は、すぐにこの金額で買えます（{state.validHours}時間）。先に買った人が商品を手に入れ、ほかのオファーは終わります。出品者の名前は通知に入りません。
          </p>
          {error && (
            <p className="error" role="alert">
              {error}
            </p>
          )}
          <button type="button" className="btn primary block" disabled={!canSend} onClick={() => void send()}>
            {busy ? '送っています…' : `${state.recipientLabel}に届けて送る`}
          </button>
        </div>
      </div>
    </div>,
    portalRoot(),
  )
}
