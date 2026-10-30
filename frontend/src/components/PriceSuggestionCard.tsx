// AI の価格提案のカード（GET /api/items/{itemId}/price-suggestion。docs/wireframe/index.html のマイページ「AIの価格提案」）。
// 下げる・上げる・このまま を、根拠（探している人・予算の中心・見た人・いいね・保存・出品からの日数・同じジャンルの出品）と一緒に見せる。
// 「このままにする」も正しい選択肢：押すと 7 日間はこの商品の提案を出さない（この端末の localStorage に覚える）。
// 「¥X に変更」は PATCH /api/items/{itemId} で価格を変える（値下げなら、いいね・保存した人に通知がいく）。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { yen } from '../lib/labels'
import { showToast } from '../lib/toast'
import type { ItemResponse, PriceSuggestion } from '../lib/types'

const DISMISS_DAYS = 7
const dismissKey = (itemId: string) => `priceSuggestionDismissed:${itemId}`

function isDismissed(itemId: string): boolean {
  try {
    const at = Number(window.localStorage.getItem(dismissKey(itemId)))
    return at > 0 && Date.now() - at < DISMISS_DAYS * 24 * 60 * 60 * 1000
  } catch {
    return false
  }
}

function dismiss(itemId: string) {
  try {
    window.localStorage.setItem(dismissKey(itemId), String(Date.now()))
  } catch {
    // 覚えられなくても、今回は閉じる
  }
}

const headings = { lower: 'AIの価格提案（値下げ）', raise: 'AIの価格提案（値上げ）', keep: 'AIの価格提案' }
const confidenceLabels = { high: '根拠：多め', medium: '根拠：ふつう', low: '根拠：少なめ' }

type Props = {
  itemId: string
  /** 商品名（マイページで、どの商品の提案かを出す） */
  title?: string
  /** true なら「このまま」の提案は出さない（マイページでは、見直しをすすめる商品だけ並べる） */
  hideKeep?: boolean
  onPriceChanged?: (price: number) => void
}

export function PriceSuggestionCard({ itemId, title, hideKeep, onPriceChanged }: Props) {
  const [sugg, setSugg] = useState<PriceSuggestion | null>(null)
  const [hidden, setHidden] = useState(() => isDismissed(itemId))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (hidden) return
    let alive = true
    api<PriceSuggestion>('GET', `/items/${itemId}/price-suggestion`).then(
      (s) => {
        if (alive) setSugg(s)
      },
      () => {
        // 提案が読めなくても、ほかの画面はそのまま使える（カードを出さないだけ）
      },
    )
    return () => {
      alive = false
    }
  }, [itemId, hidden])

  if (hidden || !sugg || (hideKeep && sugg.action === 'keep')) return null

  async function apply() {
    if (!sugg) return
    setBusy(true)
    setError(null)
    try {
      const r = await api<ItemResponse>('PATCH', `/items/${itemId}`, { price: sugg.suggestedPrice })
      showToast(`価格を ${yen(r.item.price)} に変更しました`)
      dismiss(itemId)
      setHidden(true)
      if (r.item.price != null) onPriceChanged?.(r.item.price)
    } catch (err) {
      setError(err instanceof Error ? err.message : '変更できませんでした。')
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="price-sugg" aria-label={headings[sugg.action]}>
      <div className="price-sugg-head">
        <span>
          <span className="ai-tag">AI</span> {headings[sugg.action]}
        </span>
        <span className="muted small">{confidenceLabels[sugg.confidence]}</span>
      </div>
      {title && <p className="li-t">{title}</p>}
      {sugg.action === 'keep' ? (
        <p className="price-sugg-price">{yen(sugg.currentPrice)}（このままでOK）</p>
      ) : (
        <p className={`price-sugg-price ${sugg.action}`}>
          {yen(sugg.currentPrice)}
          <span className="arrow" aria-label="から">
            →
          </span>
          <span className="to">{yen(sugg.suggestedPrice)}</span>
        </p>
      )}
      {sugg.timing && <p className="price-sugg-timing">おすすめのタイミング：{sugg.timing}</p>}
      <p className="price-sugg-msg">{sugg.message}</p>
      <dl className="price-sugg-facts">
        {sugg.reasons.map((r) => (
          <div key={r.key} style={{ display: 'contents' }}>
            <dt>{r.label}</dt>
            <dd>{r.value}</dd>
          </div>
        ))}
      </dl>
      <p className="muted small">ジャンル：{sugg.genre}</p>
      {error && (
        <p className="error small" role="alert">
          {error}
        </p>
      )}
      {sugg.action !== 'keep' && (
        <div className="btn-row">
          <button type="button" className="btn sm primary" disabled={busy} onClick={() => void apply()}>
            {yen(sugg.suggestedPrice)} に変更
          </button>
          <button
            type="button"
            className="btn sm secondary"
            disabled={busy}
            onClick={() => {
              dismiss(itemId)
              setHidden(true)
              showToast(`いまの価格のままにします。${DISMISS_DAYS}日後にまた見直します`)
            }}
          >
            このままにする
          </button>
        </div>
      )}
    </section>
  )
}
