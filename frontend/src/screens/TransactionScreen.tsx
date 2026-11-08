// 取引画面（GET /api/transactions/{txId}）。購入 → 発送 → 受取・評価 → 完了 の流れと、いま自分がすることを出す。
//   出品者：「発送しました」→（買い手の受取評価のあと）買い手を評価して完了
//   買い手：（発送されたら）「受け取りました」＋ 出品者を 3 段階で評価
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { ItemMini } from '../components/ItemMini'
import { PageHeader } from '../components/PageHeader'
import { ReminderBanner, ReminderButton } from '../components/ReceiveReminder'
import { ShippingPanel, TrackingFields } from '../components/ShippingPanel'
import { TxProgress } from '../components/TxProgress'
import { api, ApiError } from '../lib/api'
import { celebrateOnce } from '../lib/celebrate'
import { threadsForItem } from '../lib/dm'
import { normalizeTracking } from '../lib/shipping'
import { paymentLabels, ratingLabels, shippingLabels, shortDateTime, yen } from '../lib/labels'
import type { Carrier, DmThread, Rating, Review, Transaction, TransactionDetailResponse } from '../lib/types'

// 取引相手とのメッセージへの入口。買い手：スレッドがあれば開く・なければ始められる。
// 出品者：買い手が始めたスレッドがあるときだけ（出品者からは始められない）。
function TxDmLink({ tx, threads }: { tx: Transaction; threads: DmThread[] }) {
  const partnerId = tx.myRole === 'buyer' ? tx.seller.id : tx.buyer.id
  const thread = threads.find((t) => t.partner.id === partnerId)
  const label = tx.myRole === 'buyer' ? '出品者にメッセージ' : '購入者とのメッセージ'
  const badge = thread && thread.unreadCount > 0 && (
    <span className="badge" aria-label={`未読 ${thread.unreadCount}件`}>
      {thread.unreadCount}
    </span>
  )
  if (thread) {
    return (
      <Link to={`/dm/${thread.id}`} className="btn ghost block">
        {label}
        {badge}
      </Link>
    )
  }
  if (tx.myRole !== 'buyer') return null
  return (
    <Link to={`/items/${tx.item.id}/dm`} className="btn ghost block">
      {label}
    </Link>
  )
}

export function TransactionScreen() {
  const { txId } = useParams()
  const [tx, setTx] = useState<Transaction | null>(null)
  const [reviews, setReviews] = useState<Review[]>([])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [threads, setThreads] = useState<DmThread[]>([])

  useEffect(() => {
    let alive = true
    api<TransactionDetailResponse>('GET', `/transactions/${txId}`).then(
      (r) => {
        if (!alive) return
        setTx(r.transaction)
        setReviews(r.reviews)
        // この商品の DM（読めなくても取引画面はそのまま使える）
        threadsForItem(r.transaction.item.id).then(
          (ts) => {
            if (alive) setThreads(ts)
          },
          () => {},
        )
      },
      (err: unknown) => {
        if (!alive) return
        if (err instanceof ApiError && err.status === 404) setError('この取引は見つかりませんでした。')
        else setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [txId])

  // 出品者が取引を完了した（売上金が入った）とき、一度だけ祝う
  const sold = tx?.myRole === 'seller' && tx.status === 'completed' ? tx.price : null
  useEffect(() => {
    if (sold != null) celebrateOnce(`sale:${txId}`, `売れました！${yen(sold)}が売上金に入りました`)
  }, [sold, txId])

  // 発送・受取評価・出品者評価のどれか。成功したら取引を読み直して画面を新しくする
  async function act(path: 'ship' | 'receive' | 'seller-review', body?: ActBody) {
    setBusy(true)
    setError(null)
    try {
      await api('POST', `/transactions/${txId}/${path}`, body)
      const r = await api<TransactionDetailResponse>('GET', `/transactions/${txId}`)
      setTx(r.transaction)
      setReviews(r.reviews)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'INVALID_TRANSACTION_STATE') {
        setError('取引の状態が変わっています。画面を読み込み直してください。')
      } else {
        setError(err instanceof Error ? err.message : 'うまくいきませんでした。')
      }
    } finally {
      setBusy(false)
    }
  }

  // 追跡番号を保存したあと、取引を読み直す
  async function reload() {
    const r = await api<TransactionDetailResponse>('GET', `/transactions/${txId}`)
    setTx(r.transaction)
    setReviews(r.reviews)
  }

  if (!tx) {
    return (
      <main className="screen tabbed">
        <PageHeader title="取引画面" back />
        {error ? <p className="error">{error}</p> : <p className="muted">読み込み中…</p>}
      </main>
    )
  }

  const partner = tx.myRole === 'buyer' ? tx.seller : tx.buyer
  return (
    <main className="screen tabbed">
      <PageHeader title="取引画面" back />
      <Link to={`/items/${tx.item.id}`} className="mini-link">
        <ItemMini title={tx.item.title} price={tx.price} thumbnailUrl={tx.item.thumbnailUrl} />
      </Link>
      <p className="muted small">
        {tx.myRole === 'buyer' ? '出品者' : '購入者'}：{partner.displayName}さん ／ 配送：{shippingLabels[tx.shippingMethod]} ／ 支払い：{paymentLabels[tx.paymentMethod]}
      </p>

      <div className="tx-top">
        <TxProgress status={tx.status} />
      </div>

      <TxDmLink tx={tx} threads={threads} />

      <ReminderBanner tx={tx} />

      <Steps tx={tx} />

      <Action tx={tx} partnerName={partner.displayName} busy={busy} onAct={act} />

      <ReminderButton tx={tx} onSent={reload} />

      <ShippingPanel tx={tx} onSaved={reload} />

      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}

      {reviews.length > 0 && (
        <section className="stack-s">
          <h2 className="sec-h">評価</h2>
          <ul className="review-list">
            {reviews.map((r) => (
              <li key={r.id} className="review">
                <span className="review-mark" aria-hidden="true">
                  {ratingLabels[r.rating].mark}
                </span>
                <span>
                  <span className="li-t">
                    {r.reviewerRole === 'buyer' ? '購入者' : '出品者'}（{r.reviewer.displayName}）→ {ratingLabels[r.rating].label}
                  </span>
                  {r.comment && <span className="review-c">{r.comment}</span>}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </main>
  )
}

// 取引の流れ（購入 → 発送 → 受取・評価 → 完了）。済んだところは時刻つき、いまの段階は強調。
function Steps({ tx }: { tx: Transaction }) {
  const steps = [
    { label: '購入', note: `支払いが完了しました（${paymentLabels[tx.paymentMethod]}・疑似決済）`, at: tx.purchasedAt },
    { label: '発送', note: '出品者が発送します', at: tx.shippedAt },
    { label: '受取・評価', note: '買い手が受け取って出品者を評価します', at: tx.receivedAt },
    { label: '完了', note: '出品者が買い手を評価して完了', at: tx.completedAt },
  ]
  const now = steps.findIndex((s) => !s.at)
  return (
    <ol className="tl" aria-label="取引の流れ">
      {steps.map((s, i) => (
        <li key={s.label} className={s.at ? 'done' : i === now ? 'now' : ''} aria-current={i === now ? 'step' : undefined}>
          <span className="dot">{s.at ? '✓' : i + 1}</span>
          <span>
            <span className="t">{s.label}</span>
            <span className="s">{s.at ? shortDateTime(s.at) : s.note}</span>
          </span>
        </li>
      ))}
    </ol>
  )
}

// 発送は「運送会社・追跡番号」（なくてもよい）、評価は「評価・コメント」を送る
type ActBody = { rating: Rating; comment: string } | { carrier: Carrier; trackingNumber: string }

type ActProps = {
  tx: Transaction
  partnerName: string
  busy: boolean
  onAct: (path: 'ship' | 'receive' | 'seller-review', body?: ActBody) => Promise<void>
}

// いま自分がすること。立場と状態は API の nextAction で決まる。
function Action({ tx, partnerName, busy, onAct }: ActProps) {
  switch (tx.nextAction) {
    case 'ship':
      return (
        <ShipForm partnerName={partnerName} busy={busy} onShip={(body) => onAct('ship', body)} />
      )
    case 'receive_and_review':
      return (
        <RatingForm
          title="商品が届いたら、受け取り評価をしてください"
          button="受け取って評価する"
          note="押すと「受け取り」と「出品者の評価」がいっしょに完了します。"
          busy={busy}
          onSubmit={(body) => onAct('receive', body)}
        />
      )
    case 'seller_review':
      return (
        <RatingForm
          title={`${partnerName}さんを評価して、取引を完了してください`}
          button="評価して取引を完了する"
          busy={busy}
          onSubmit={(body) => onAct('seller-review', body)}
        />
      )
    case 'wait_for_shipping':
      return <Wait title="出品者の発送を待っています" note="発送されると通知が届きます。" />
    case 'wait_for_receive':
      return <Wait title="購入者の受け取りを待っています" note="受け取りの評価が届くと通知が届きます。" />
    case 'wait_for_seller_review':
      return <Wait title="出品者の評価を待っています" note="出品者があなたを評価すると取引が完了します。" />
    case 'none':
      return (
        <section className="act-card ok">
          <h2 className="act-h">取引が完了しました</h2>
          <p className="muted">ご利用ありがとうございました。</p>
        </section>
      )
  }
}

// 発送のカード：運送会社と追跡番号は、わかっていれば一緒に入れる（あとからでも入れられる）。
function ShipForm({ partnerName, busy, onShip }: { partnerName: string; busy: boolean; onShip: (body?: ActBody) => Promise<void> }) {
  const [carrier, setCarrier] = useState<Carrier | ''>('')
  const [number, setNumber] = useState('')
  const [error, setError] = useState<string | null>(null)

  function submit() {
    if (carrier === '' && number.trim() === '') return void onShip()
    const n = normalizeTracking(number)
    if (carrier === '') return setError('運送会社を選んでください。')
    if (!n) return setError('追跡番号は、数字とハイフンで入力してください（数字8〜20桁）。')
    setError(null)
    void onShip({ carrier, trackingNumber: n })
  }

  return (
    <section className="act-card">
      <h2 className="act-h">商品を発送してください</h2>
      <p className="muted">発送したらボタンを押してください。{partnerName}さんに通知が届きます。</p>
      <TrackingFields carrier={carrier} number={number} onCarrier={setCarrier} onNumber={setNumber} idPrefix="ship" />
      <p className="note">運送会社と追跡番号は、あとから登録することもできます。</p>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <button type="button" className="btn primary block" disabled={busy} onClick={submit}>
        発送しました
      </button>
    </section>
  )
}

function Wait({ title, note }: { title: string; note: string }) {
  return (
    <section className="act-card">
      <h2 className="act-h">{title}</h2>
      <p className="muted">{note}</p>
    </section>
  )
}

type RatingFormProps = {
  title: string
  button: string
  note?: string
  busy: boolean
  onSubmit: (body: { rating: Rating; comment: string }) => Promise<void>
}

// 3 段階の評価 ＋ 任意のコメント（300 文字まで）。
function RatingForm({ title, button, note, busy, onSubmit }: RatingFormProps) {
  const [rating, setRating] = useState<Rating | null>(null)
  const [comment, setComment] = useState('')
  return (
    <section className="act-card">
      <h2 className="act-h">{title}</h2>
      <div className="rate" role="group" aria-label="評価">
        {(Object.keys(ratingLabels) as Rating[]).map((r) => (
          <button key={r} type="button" aria-pressed={rating === r} onClick={() => setRating(r)}>
            <b aria-hidden="true">{ratingLabels[r].mark}</b>
            {ratingLabels[r].label}
          </button>
        ))}
      </div>
      <div className="field">
        <label htmlFor="rate-text">コメント（なくてもOK）</label>
        <textarea
          id="rate-text"
          maxLength={300}
          rows={3}
          value={comment}
          onChange={(e) => setComment(e.target.value)}
          placeholder="ていねいな梱包でした など"
        />
      </div>
      <button
        type="button"
        className="btn primary block"
        disabled={busy || rating === null}
        onClick={() => rating && void onSubmit({ rating, comment })}
      >
        {rating === null ? '評価を選んでください' : button}
      </button>
      {note && <p className="note">{note}</p>}
    </section>
  )
}
