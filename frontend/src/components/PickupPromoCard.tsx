// 出品者の商品ページの「ピックアップに載せる」（GET・PUT・DELETE /api/items/{itemId}/promotion）。
// ホームのピックアップの、カテゴリが合う行に「PR」付きで混ぜてもらう。30 日・無料。出品中の商品だけ。
// 押すと確認のシート → 掲載中は「ピックアップ掲載中・残り29日」と「掲載をやめる」。出品者ごとに掲載中は 3 件まで。
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ApiError } from '../lib/api'
import {
  daysLeftLabel,
  fetchPromotion,
  startPromotion,
  stopPromotion,
  type PromotionStatus,
} from '../lib/pickups'
import { showToast } from '../lib/toast'
import { SparkleIcon } from './Icons'

export function PickupPromoCard({ itemId }: { itemId: string }) {
  const [st, setSt] = useState<PromotionStatus | null>(null)
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    // 読めなくても商品ページはそのまま使えるので、失敗は気にしない（カードを出さない）
    fetchPromotion(itemId).then(
      (s) => alive && setSt(s),
      () => {},
    )
    return () => {
      alive = false
    }
  }, [itemId])

  if (!st) return null
  if (!st.active && st.reason === 'not_listed') return null // 出品中でない商品は載せられない

  async function start() {
    setBusy(true)
    setError(null)
    try {
      setSt(await startPromotion(itemId))
      setConfirm(false)
      showToast('ピックアップに載せました')
    } catch (err) {
      if (err instanceof ApiError && err.code === 'PROMOTION_LIMIT_REACHED') {
        setConfirm(false)
        setError(err.message)
        fetchPromotion(itemId).then(setSt, () => {})
      } else {
        setError(err instanceof Error ? err.message : 'うまくいきませんでした。')
      }
    } finally {
      setBusy(false)
    }
  }

  async function stop() {
    setBusy(true)
    setError(null)
    try {
      setSt(await stopPromotion(itemId))
      showToast('掲載をやめました')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'うまくいきませんでした。')
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className={`promo-card${st.active ? ' on' : ''}`} aria-label="ピックアップに載せる">
      <p className="promo-eyebrow">
        <SparkleIcon size={15} />
        {st.active ? 'ピックアップ掲載中' : 'ピックアップに載せる'}
        {st.active && <span className="promo-left">・{daysLeftLabel(st.daysLeft)}</span>}
      </p>
      {st.active ? (
        <>
          <p className="promo-lead">
            ホームのピックアップで、カテゴリが合う行に「PR」付きで表示されています。
          </p>
          <button type="button" className="btn ghost" disabled={busy} onClick={() => void stop()}>
            掲載をやめる
          </button>
        </>
      ) : (
        <>
          <p className="promo-lead">ホームのピックアップで、あなたの商品を優先して表示します（30日間・無料）</p>
          {st.reason === 'limit_reached' ? (
            <p className="note">載せられるのは{st.limit}件までです。ほかの商品の掲載をやめると、載せられます。</p>
          ) : (
            <button type="button" className="btn primary" disabled={busy} onClick={() => setConfirm(true)}>
              ピックアップに載せる
            </button>
          )}
        </>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {confirm && <ConfirmSheet busy={busy} onClose={() => setConfirm(false)} onOk={() => void start()} />}
    </section>
  )
}

function ConfirmSheet({ busy, onClose, onOk }: { busy: boolean; onClose: () => void; onOk: () => void }) {
  const sheetRef = useRef<HTMLDivElement>(null)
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

  return createPortal(
    <div className="sheet-wrap">
      <button type="button" className="sheet-backdrop" aria-label="閉じる" onClick={onClose} />
      <div className="sheet" role="dialog" aria-modal="true" aria-labelledby="promo-sheet-title" tabIndex={-1} ref={sheetRef}>
        <div className="sheet-head">
          <h2 id="promo-sheet-title">ピックアップに載せますか？</h2>
          <button type="button" className="icon-btn" aria-label="閉じる" onClick={onClose}>
            ×
          </button>
        </div>
        <div className="sheet-body stack">
          <ul className="promo-points">
            <li>ホームのピックアップで、カテゴリが合う行の先頭あたりに表示されます。</li>
            <li>買う人には「PR」と表示されます（広告だとわかるようにするためです）。</li>
            <li>30日間・無料です。いつでも「掲載をやめる」を押せます。</li>
            <li>載せられるのは出品中の商品だけ。売れたり、取り下げたりすると外れます。</li>
          </ul>
          <button type="button" className="btn primary block" disabled={busy} onClick={onOk}>
            {busy ? '載せています…' : '載せる（30日間・無料）'}
          </button>
          <button type="button" className="btn ghost block" disabled={busy} onClick={onClose}>
            やめておく
          </button>
        </div>
      </div>
    </div>,
    document.body,
  )
}
