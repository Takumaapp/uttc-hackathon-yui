// 公式の情報をAIで調べる（docs/api-design.md 4.11 の追記）。
// ブランド（必須）・商品名・カテゴリ・型番を渡すと、Gemini が Google 検索でその型の公式の情報を調べて返す（5〜15 秒ほど）。
import { api } from './api'
import type { OfficialInfoResponse } from './types'

export type OfficialInfoQuery = { brand: string; title?: string; categoryCode?: string; modelNumber?: string }

/** 失敗したら ApiError（429 RATE_LIMITED・429 DAILY_LIMIT_REACHED・502 AI_UNAVAILABLE など） */
export function requestOfficialInfo(q: OfficialInfoQuery): Promise<OfficialInfoResponse> {
  return api<OfficialInfoResponse>('POST', '/ai/official-info', q)
}
