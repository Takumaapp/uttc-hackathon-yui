// 商品詳細の「この商品の条件を探している人」と予算（GET /api/demand/price-insight）。
// 「着なくなったら」（ResaleCard）と値下げ交渉のシート（OfferSheet）で同じ数字を使うので、ここで 1 回だけ取って分け合う。
// itemId を付けると、サーバーは商品の札の「探している人」と同じ数え方（出品者だけを外す）にする。
// 付けないと見ている人の行動を外すので、札が 20 人・カードが 19 人のようにずれる。
import { useEffect, useState } from 'react'
import { api } from './api'
import type { ItemDetail, PriceInsight } from './types'

/** 人数をこれ未満は出さない（k = 3） */
export const INSIGHT_K = 3

/** 商品の条件（カテゴリ・色・対象・合う身長）で作る、価格の目安のクエリ */
export function itemInsightQuery(item: ItemDetail): string {
  const q = new URLSearchParams({ category: item.category.code, gender: item.genderTarget, itemId: item.id })
  if (item.color) q.set('color', item.color.code)
  if (item.fitHeight) {
    q.set('heightMin', String(item.fitHeight.min))
    q.set('heightMax', String(item.fitHeight.max))
  }
  return q.toString()
}

// 同じ条件を続けて頼まない（失敗したときは覚えない）
const cache = new Map<string, Promise<PriceInsight>>()

function fetchInsight(key: string): Promise<PriceInsight> {
  let p = cache.get(key)
  if (!p) {
    p = api<PriceInsight>('GET', `/demand/price-insight?${key}`)
    p.catch(() => cache.delete(key))
    cache.set(key, p)
  }
  return p
}

/** 取れるまでは null。読めなくても商品詳細はそのまま使えるので、失敗も null のまま */
export function useItemInsight(item: ItemDetail | undefined): PriceInsight | null {
  const key = item ? itemInsightQuery(item) : null
  const [res, setRes] = useState<{ key: string; data: PriceInsight } | null>(null)
  useEffect(() => {
    if (key == null) return
    let alive = true
    fetchInsight(key).then(
      (r) => alive && setRes({ key, data: r }),
      () => {},
    )
    return () => {
      alive = false
    }
  }, [key])
  return res?.key === key ? res.data : null
}

/** 探している人（3 人未満は null） */
export function insightPeople(d: PriceInsight | null): number | null {
  const n = d?.peopleCount
  return n != null && n >= INSIGHT_K ? n : null
}

/** 売るなら（バランス＝予算のまん中）の価格。なければ null */
export function insightBalanced(d: PriceInsight | null): number | null {
  return d?.strategies.find((s) => s.key === 'balanced')?.price ?? null
}

/** 予算の中心（予算を入れていた人が 3 人以上のときだけサーバーが返す）。なければバランスの価格。なければ null */
export function insightBudgetCenter(d: PriceInsight | null): number | null {
  return d?.budget.center ?? insightBalanced(d)
}
