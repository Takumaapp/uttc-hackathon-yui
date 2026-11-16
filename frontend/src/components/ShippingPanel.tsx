// 取引画面の「配送」：運送会社・追跡番号・「配送状況を見る」・到着の目安・目安のタイムライン。
// 追跡番号は出品者だけが入れる・直せる（買い手には表示だけ）。タイムラインは目安で、実際の荷物の位置ではない。
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { api, ApiError } from '../lib/api'
import { carrierOptions, etaText, normalizeTracking } from '../lib/shipping'
import type { Carrier, Shipping, Transaction } from '../lib/types'

type Props = {
  tx: Transaction
  /** 追跡番号を保存したあとに呼ぶ（取引を読み直す） */
  onSaved: () => Promise<void>
}

export function ShippingPanel({ tx, onSaved }: Props) {
  const s = tx.shipping
  const shipped = tx.shippedAt !== null
  const isSeller = tx.myRole === 'seller'
  // 受け取りが済んだら、追跡番号はもう要らない（入力欄・直すボタン・「登録すると表示されます」を出さない）
  const inTransit = shipped && tx.receivedAt === null
  const [editing, setEditing] = useState(false)

  return (
    <section className="act-card" aria-labelledby="ship-h">
      <h2 className="act-h" id="ship-h">
        配送
      </h2>

      {s.trackingNumber && s.carrierName && !editing && <TrackingInfo s={s} />}
      {isSeller && inTransit && (editing || !s.trackingNumber) && (
        <TrackingForm
          txId={tx.id}
          initialCarrier={s.carrier}
          initialNumber={s.trackingNumber ?? ''}
          onDone={async () => {
            await onSaved()
            setEditing(false)
          }}
          onCancel={s.trackingNumber ? () => setEditing(false) : undefined}
        />
      )}
      {isSeller && inTransit && s.trackingNumber && !editing && (
        <button type="button" className="btn ghost block" onClick={() => setEditing(true)}>
          追跡番号を直す
        </button>
      )}
      {!isSeller && inTransit && !s.trackingNumber && <p className="muted">追跡番号は、出品者が登録するとここに表示されます。</p>}

      <Estimate s={s} shipped={shipped} />
    </section>
  )
}

function TrackingInfo({ s }: { s: Shipping }) {
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await navigator.clipboard.writeText(s.trackingNumber ?? '')
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      /* コピーできない環境では、番号を長押しで選べる */
    }
  }
  return (
    <div className="track">
      <p className="track-row">
        <span className="muted small">{s.carrierName}</span>
        <b className="track-no">{s.trackingNumber}</b>
      </p>
      <div className="track-actions">
        {s.trackingUrl && (
          <a className="btn primary" href={s.trackingUrl} target="_blank" rel="noopener noreferrer">
            配送状況を見る
          </a>
        )}
        <button type="button" className={s.trackingUrl && s.trackingPrefilled ? 'btn ghost' : 'btn secondary'} onClick={() => void copy()}>
          {copied ? 'コピーしました' : '番号をコピー'}
        </button>
      </div>
      {s.trackingUrl && !s.trackingPrefilled && (
        <p className="note">{s.carrierName}の追跡ページが開きます。番号をコピーして貼りつけてください。</p>
      )}
      {!s.trackingUrl && (
        <p className="note">この運送会社の追跡ページへのリンクはありません。番号をコピーして、運送会社のサイトで調べてください。</p>
      )}
    </div>
  )
}

function Estimate({ s, shipped }: { s: Shipping; shipped: boolean }) {
  return (
    <div className="stack-s">
      <p className="eta">
        <span className="eta-l">お届けの目安</span>
        <b>{etaText(s.eta)}</b>
      </p>
      {s.eta.basis === 'generic' && s.eta.myPrefectureMissing && (
        <p className="note">
          <Link to="/mypage">マイページで都道府県を設定</Link>すると、日付の目安が出ます。
        </p>
      )}
      <p className="note" id="tl-note">
        <b>目安（実際の場所ではありません）</b>
        {shipped ? '：発送した時刻と届け先の都道府県から計算しています。' : '：発送されると表示されます。'}
      </p>
      <ol className="tl est" aria-label="配送の目安（実際の場所ではありません）" aria-describedby="tl-note">
        {s.timeline.map((st) => (
          <li
            key={st.key}
            className={st.state === 'done' ? 'done' : st.state === 'current' ? 'now' : ''}
            aria-current={st.state === 'current' ? 'step' : undefined}
          >
            <span className="dot">{st.state === 'done' ? '✓' : ''}</span>
            <span>
              <span className="t">{st.label}</span>
              <span className="s">{stepNote(st.key, s, st.state)}</span>
            </span>
          </li>
        ))}
      </ol>
    </div>
  )
}

function stepNote(key: string, s: Shipping, state: string): string {
  if (key === 'delivery') return state === 'done' ? '受け取り済み' : etaText(s.eta)
  return state === 'done' ? '済み（目安）' : state === 'current' ? 'いまここ（目安）' : '目安'
}

type FormProps = {
  txId: string
  initialCarrier: Carrier | null
  initialNumber: string
  onDone: () => Promise<void>
  onCancel?: () => void
}

function TrackingForm({ txId, initialCarrier, initialNumber, onDone, onCancel }: FormProps) {
  const [carrier, setCarrier] = useState<Carrier | ''>(initialCarrier ?? '')
  const [number, setNumber] = useState(initialNumber)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    const n = normalizeTracking(number)
    if (!carrier) return setError('運送会社を選んでください。')
    if (!n) return setError('追跡番号は、数字とハイフンで入力してください（数字8〜20桁）。')
    setBusy(true)
    setError(null)
    try {
      await api('PUT', `/transactions/${txId}/tracking`, { carrier, trackingNumber: n })
      await onDone()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'VALIDATION_ERROR') setError('運送会社か追跡番号の形が正しくありません。')
      else setError(err instanceof Error ? err.message : '保存できませんでした。')
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="stack-s" onSubmit={(e) => void submit(e)} noValidate>
      <TrackingFields carrier={carrier} number={number} onCarrier={setCarrier} onNumber={setNumber} idPrefix="trk" />
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <button type="submit" className="btn primary block" disabled={busy}>
        {busy ? '保存中…' : '追跡番号を登録する'}
      </button>
      {onCancel && (
        <button type="button" className="btn ghost block" onClick={onCancel}>
          やめる
        </button>
      )}
    </form>
  )
}

/** 運送会社の選択 ＋ 追跡番号の入力（発送のときの入力と、あとから登録するフォームで共通） */
export function TrackingFields(p: {
  carrier: Carrier | ''
  number: string
  onCarrier: (c: Carrier | '') => void
  onNumber: (n: string) => void
  idPrefix: string
}) {
  return (
    <>
      <div className="field">
        <label htmlFor={`${p.idPrefix}-carrier`}>運送会社</label>
        <select id={`${p.idPrefix}-carrier`} value={p.carrier} onChange={(e) => p.onCarrier(e.target.value as Carrier | '')}>
          <option value="">選んでください</option>
          {carrierOptions.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
      </div>
      <div className="field">
        <label htmlFor={`${p.idPrefix}-number`}>
          追跡番号<span className="hint">数字とハイフン</span>
        </label>
        <input
          id={`${p.idPrefix}-number`}
          type="text"
          inputMode="numeric"
          autoComplete="off"
          placeholder="1234-5678-9012"
          value={p.number}
          onChange={(e) => p.onNumber(e.target.value)}
        />
      </div>
    </>
  )
}
