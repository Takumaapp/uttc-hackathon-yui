// ホームの「ピックアップ」（GET /api/home/pickups）と、出品者の「ピックアップに載せる」（/items/{id}/promotion）の小さな道具。
// api-design.md 4.22 / 4.23。
import { api } from './api'

export type PickupCard = {
  id: string
  title: string
  price: number
  /** なければ null（画面は「ノーブランド」） */
  brand: string | null
  categoryName: string
  thumbnailUrl: string | null
  /** 「12人」。3 人未満は null（出さない） */
  demandPeopleLabel: string | null
  /** 出品者が「ピックアップに載せる」にした商品（「PR」を必ず出す） */
  promoted: boolean
}

export type PickupRow = {
  id: string
  kind: 'hot' | 'growth' | 'budget' | 'personal'
  eyebrow: string
  title: string
  /** 「すべて見る」の行き先（アプリの中の URL）。なければ null */
  moreLink: string | null
  items: PickupCard[]
}

export type Pickups = { rows: PickupRow[]; asOf: string }

export function fetchPickups(): Promise<Pickups> {
  return api<Pickups>('GET', '/home/pickups')
}

export type PromotionStatus = {
  active: boolean
  startedAt: string | null
  endsAt: string | null
  /** 残り日数（切り捨て。0 は「あと 1 日未満」）。掲載中でなければ null */
  daysLeft: number | null
  activeCount: number
  limit: number
  durationDays: number
  canStart: boolean
  reason: 'not_listed' | 'limit_reached' | null
}

export const fetchPromotion = (itemId: string) => api<PromotionStatus>('GET', `/items/${itemId}/promotion`)
export const startPromotion = (itemId: string) => api<PromotionStatus>('PUT', `/items/${itemId}/promotion`)
export const stopPromotion = (itemId: string) => api<PromotionStatus>('DELETE', `/items/${itemId}/promotion`)

/** 「掲載中・残り29日」 */
export function daysLeftLabel(daysLeft: number | null): string {
  if (daysLeft == null) return ''
  return daysLeft <= 0 ? 'あと1日未満' : `残り${daysLeft}日`
}
