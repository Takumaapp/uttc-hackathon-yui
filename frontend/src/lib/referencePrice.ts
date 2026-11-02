// 新品の参考価格をAIで調べる（docs/api-design.md 4.16）。
// ブランド・商品名・カテゴリを渡すと、Gemini が Google 検索で日本の新品の一般的な価格を調べて返す（数秒〜15 秒）。
import { api } from './api'
import type { ReferencePriceResponse } from './types'

export type ReferencePriceQuery = { brand?: string; title?: string; categoryCode?: string }

/** 失敗したら ApiError（429 RATE_LIMITED・429 DAILY_LIMIT_REACHED・502 AI_UNAVAILABLE など） */
export function requestReferencePrice(q: ReferencePriceQuery): Promise<ReferencePriceResponse> {
  return api<ReferencePriceResponse>('POST', '/ai/reference-price', q)
}

/** 参考価格の出典。URL があればリンクにする。出典がなければ何も出さない */
export function referenceSourceLabel(title: string | null | undefined): string | null {
  const t = title?.trim()
  return t ? `参考：${t}` : null
}
