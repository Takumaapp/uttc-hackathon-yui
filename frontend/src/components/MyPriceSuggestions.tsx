// マイページの「AIの価格提案」：出品中の商品（新しい順に 3 件まで）のうち、見直しをすすめるものだけカードを出す。
// 「このまま」の商品は出さない（商品詳細では「このままでOK」も見られる）。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import type { MyItemSummary, Page } from '../lib/types'
import { PriceSuggestionCard } from './PriceSuggestionCard'

const MAX_ITEMS = 3

export function MyPriceSuggestions() {
  const [items, setItems] = useState<MyItemSummary[]>([])

  useEffect(() => {
    let alive = true
    api<Page<MyItemSummary>>('GET', '/users/me/items?status=listed').then(
      (page) => {
        if (alive) setItems(page.items.slice(0, MAX_ITEMS))
      },
      () => {},
    )
    return () => {
      alive = false
    }
  }, [])

  if (items.length === 0) return null
  return (
    <section className="stack-s">
      <h2 className="sec-h">AIの価格提案</h2>
      <p className="muted small">需要の増減・予算の中心・見た人・いいね・保存から、出品中の商品の価格を見直します。下げずにそのままでも大丈夫です。</p>
      {items.map((it) => (
        <PriceSuggestionCard key={it.id} itemId={it.id} title={it.title} hideKeep />
      ))}
    </section>
  )
}
