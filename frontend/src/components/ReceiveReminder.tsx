// 受け取り評価の催促（取引画面。api-design.md 4.9 の reminder）。
//   出品者：発送済み・未受取のとき「受け取り評価をお願いする」。押せないときは、理由と、いつ押せるかを出してボタンを無効にする。
//   買い手：催促が届いているあいだ、やさしいお知らせ（バナー）を出す。
import { useState } from 'react'
import { api, ApiError } from '../lib/api'
import { remindAtLabel } from '../lib/labels'
import type { Transaction } from '../lib/types'

/** 出品者の押せない理由の文。いつから押せるか（または 3 回まで）をそのまま書く */
function reminderReasonText(r: Transaction['reminder']): string {
  switch (r.blockedReason) {
    case 'limit':
      return 'お願いは3回までです'
    case 'cooldown':
      return r.availableAt
        ? `${remindAtLabel(r.availableAt)}から押せます（前回のお願いから24時間あけています）`
        : '前回のお願いから24時間あけています'
    case 'not_arrived':
      return r.availableAt
        ? `${remindAtLabel(r.availableAt)}から押せます（到着の予定日をすぎてから）`
        : '到着の予定日をすぎてから押せます'
    default:
      return ''
  }
}

type SellerProps = { tx: Transaction; onSent: () => Promise<void> }

/** 出品者：「受け取り評価をお願いする」。発送済みで未受取のときだけ出る */
export function ReminderButton({ tx, onSent }: SellerProps) {
  const r = tx.reminder
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  if (tx.myRole !== 'seller' || tx.status !== 'shipped') return null

  async function send() {
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      await api('POST', `/transactions/${tx.id}/remind-receive`)
    } catch (err) {
      // 押せない理由で断られた（ほかの端末で押した・状態が変わったなど）ときは、読み直して理由を画面に出す
      if (!(err instanceof ApiError) || ![409, 429].includes(err.status)) {
        setError(err instanceof Error ? err.message : 'うまくいきませんでした。')
        setBusy(false)
        return
      }
    }
    try {
      await onSent()
    } catch {
      setError('画面を読み込み直してください。')
    } finally {
      setBusy(false)
    }
  }

  const reason = reminderReasonText(r)
  return (
    <section className="act-card" aria-labelledby="remind-h">
      <h2 className="act-h" id="remind-h">
        受け取り評価のお願い
      </h2>
      <p className="muted">商品が届いたのに受け取り評価がまだのときは、{tx.buyer.displayName}さんにやさしく知らせられます。</p>
      <button type="button" className="btn ghost block" disabled={busy || !r.canSend} onClick={() => void send()}>
        {busy ? '送っています…' : '受け取り評価をお願いする'}
      </button>
      {reason && (
        <p className="note remind-reason" role="status">
          {reason}
        </p>
      )}
      <p className="note">
        送った回数：{r.count}/{r.max}回{r.lastSentAt && `（最後：${remindAtLabel(r.lastSentAt)}）`}
      </p>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </section>
  )
}

/** 買い手：催促が届いていて、まだ受け取り評価をしていないあいだ出る */
export function ReminderBanner({ tx }: { tx: Transaction }) {
  if (tx.myRole !== 'buyer' || !tx.reminder.pending) return null
  return (
    <aside className="remind-banner" role="status">
      <b>出品者から受け取り評価のお願いが届いています</b>
      <span>商品が届いていたら、下のボタンから「受け取り評価」をお願いします。</span>
    </aside>
  )
}
