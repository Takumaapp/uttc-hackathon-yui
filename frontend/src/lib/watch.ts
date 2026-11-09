// 見張り（「この服を見張る」）と、値下げ提案の小さな道具（api-design.md 4.20 / 4.21）。
import { api } from './api'
import type { CheckCondition } from './demandCheck'
import { yen } from './labels'

/** 見張り 1 件（本人にだけ見える）。人数は 3 人未満なら「少数」 */
export type Watch = {
  id: string
  title: string | null
  mediaId: string | null
  photoUrl: string | null
  category: { code: string; nameJa: string }
  color: { code: string; nameJa: string } | null
  genderTarget: 'mens' | 'womens' | 'unisex'
  heightCenter: number | null
  /** 「ブラック／ジャケット／170cm前後／メンズ」 */
  conditionLabel: string
  /** いま探している人（"14人" / "少数"。0 人なら null） */
  peopleLabel: string | null
  peopleAtSaveLabel: string | null
  /** 7 日前と比べた動き。言えないときは null */
  trend: 'up' | 'flat' | 'down' | null
  /** 見張りを始めて 1 日たっていない（比べる材料がまだない。trend は null） */
  justStarted: boolean
  createdAt: string
}

export const MAX_WATCHES = 20

export function saveWatch(input: { mediaId: string; cond: CheckCondition; title?: string | null }): Promise<Watch> {
  return api<Watch>('POST', '/users/me/watches', {
    mediaId: input.mediaId,
    category: input.cond.category,
    color: input.cond.color || null,
    gender: input.cond.gender,
    heightCenter: input.cond.height,
    title: input.title || null,
  })
}

export async function fetchWatches(): Promise<Watch[]> {
  const r = await api<{ items: Watch[] }>('GET', '/users/me/watches')
  return r.items
}

export function fetchWatch(id: string): Promise<Watch> {
  return api<Watch>('GET', `/users/me/watches/${id}`)
}

export function removeWatch(id: string): Promise<void> {
  return api<void>('DELETE', `/users/me/watches/${id}`)
}

/** 値下げ提案のカード（出品者本人にだけ）。人数は 3 人以上のときだけ来る */
export type PriceHint = {
  currentPrice: number
  suggestedPrice: number
  peopleCount: number
  /** いまの価格が 10% 以上高い基準だけ入る */
  budgetCenter: number | null
  marketMedian: number | null
}

export async function fetchPriceHint(itemId: string): Promise<PriceHint | null> {
  const r = await api<{ hint: PriceHint | null }>('GET', `/items/${itemId}/price-hint`)
  return r.hint
}

export function dismissPriceHint(itemId: string): Promise<void> {
  return api<void>('POST', `/items/${itemId}/price-hint/dismiss`)
}

/** カードの理由（人数・予算の中心・似た出品の中央値） */
export function hintReasons(h: PriceHint): string[] {
  const out = [`この服を探している人 ${h.peopleCount}人`]
  if (h.budgetCenter != null) out.push(`予算の中心 ${yen(h.budgetCenter)}`)
  if (h.marketMedian != null) out.push(`似た出品の中央値 ${yen(h.marketMedian)}`)
  return out
}
