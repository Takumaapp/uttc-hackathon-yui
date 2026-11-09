// 値下げ提案のカード（出品者の商品ページ。GET /api/items/{itemId}/price-hint）。
// 「探している人はいるのに、まだ売れていない」とき、「¥14,800 → ¥12,800 に下げる」をワンタップで。理由は人数・予算の中心・似た出品の中央値。
// 「このままにする」は 14 日間、この商品の提案を出さない（サーバーに覚える）。値下げは既存の PATCH /items/{id}（いいね・保存した人に値下げが届く）。
// 出せないとき（条件に合わない・14 日以内に「このままにする」を押した）は何も出さない。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { yen } from '../lib/labels'
import { showToast } from '../lib/toast'
import { dismissPriceHint, fetchPriceHint, hintReasons, type PriceHint } from '../lib/watch'
import type { ItemResponse } from '../lib/types'
import { TagIcon } from './Icons'

type Props = {
  itemId: string
  /** 値下げしたとき（商品ページの価格を新しくする） */
  onPriceChanged?: (price: number) => void
  /** いいね・保存した人の数の言葉（"6人" / "少数"。いなければ空）。値下げが届く人 */
  audienceLabel?: string | null
}

export function PriceHintCard({ itemId, onPriceChanged, audienceLabel }: Props) {
  const [hint, setHint] = useState<PriceHint | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    // 読めなくても商品ページはそのまま使えるので、失敗は気にしない
    fetchPriceHint(itemId).then(
      (h) => alive && setHint(h),
      () => {},
    )
    return () => {
      alive = false
    }
  }, [itemId])

  if (!hint) return null

  async function apply(h: PriceHint) {
    setBusy(true)
    setError(null)
    try {
      const r = await api<ItemResponse>('PATCH', `/items/${itemId}`, { price: h.suggestedPrice })
      showToast(`価格を ${yen(r.item.price)} に変更しました`)
      setHint(null)
      if (r.item.price != null) onPriceChanged?.(r.item.price)
    } catch (err) {
      setError(err instanceof Error ? err.message : '変更できませんでした。')
    } finally {
      setBusy(false)
    }
  }

  async function keep() {
    setBusy(true)
    setError(null)
    try {
      await dismissPriceHint(itemId)
      setHint(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'うまくいきませんでした。')
    } finally {
      setBusy(false)
    }
  }

  const audience = audienceLabel === '少数' ? '少数の人' : audienceLabel ? audienceLabel : null
  return (
    <section className="hint-card" aria-label="値下げの提案">
      <p className="hint-eyebrow">
        <TagIcon size={15} />
        値下げの提案
      </p>
      <p className="hint-lead">探している人はいます。もう少し下げると、届きやすくなります。</p>
      <p className="hint-change" aria-label={`${yen(hint.currentPrice)}から${yen(hint.suggestedPrice)}`}>
        <span className="hint-old">{yen(hint.currentPrice)}</span>
        <span className="hint-arrow" aria-hidden="true">
          →
        </span>
        <span className="hint-new">{yen(hint.suggestedPrice)}</span>
      </p>
      <ul className="hint-reasons">
        {hintReasons(hint).map((r) => (
          <li key={r}>{r}</li>
        ))}
      </ul>
      {audience && <p className="hint-audience">いいね・保存した{audience}にも、値下げのお知らせが届きます</p>}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div className="hint-actions">
        <button type="button" className="btn primary" disabled={busy} onClick={() => void apply(hint)}>
          {yen(hint.currentPrice)} → {yen(hint.suggestedPrice)} に下げる
        </button>
        <button type="button" className="btn ghost" disabled={busy} onClick={() => void keep()}>
          このままにする
        </button>
      </div>
    </section>
  )
}
