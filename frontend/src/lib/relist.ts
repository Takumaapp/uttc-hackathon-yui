// 買った服・ワンタップ再出品（api-design.md 4.15）の小さな道具。
import { api } from './api'
import type { ItemDetail, Page, PriceInsight } from './types'

/** マイページの「買った服」の 1 件（本人にだけ見える） */
export type PurchasedItem = {
  id: string
  title: string
  /** 買った値段 */
  price: number
  thumbnailUrl: string | null
  completedAt: string
  /** この服の条件を探している人（自分は数えない。3 人未満は「少数」、0 人なら null） */
  demandPeopleLabel: string | null
  /** この服からの自分の再出品：listed（出品中）/ sold（売れた）/ standby（下書き）/ ''（まだ） */
  relistStatus: '' | 'listed' | 'sold' | 'standby'
}

export function fetchPurchased(cursor: string | null): Promise<Page<PurchasedItem>> {
  const q = new URLSearchParams({ limit: '20' })
  if (cursor) q.set('cursor', cursor)
  return api<Page<PurchasedItem>>('GET', `/users/me/purchased-items?${q}`)
}

/** 買った服から下書き（非公開の自分の商品）を作る。2 回目は前の下書きが返る */
export function relist(itemId: string): Promise<{ item: ItemDetail; created: boolean }> {
  return api('POST', `/items/${itemId}/relist`)
}

/** 価格の目安の「バランス」の価格（データが足りなければ null） */
export async function balancedPrice(item: ItemDetail): Promise<number | null> {
  const q = new URLSearchParams({ category: item.category.code, gender: item.genderTarget })
  if (item.color) q.set('color', item.color.code)
  if (item.fitHeight) {
    q.set('heightMin', String(item.fitHeight.min))
    q.set('heightMax', String(item.fitHeight.max))
  }
  try {
    const r = await api<PriceInsight>('GET', `/demand/price-insight?${q}`)
    return r.strategies.find((s) => s.key === 'balanced')?.price ?? null
  } catch {
    return null // 目安が出せなくても出品はできる
  }
}
