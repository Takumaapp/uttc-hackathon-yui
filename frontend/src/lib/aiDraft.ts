// AI の下書き（docs/api-design.md 4.11）。
// アップロード済みの写真の ID を渡すと、Gemini が写真を見て出品フォームの下書きを返す（数秒〜十数秒）。
import { api } from './api'
import type { AIDraftResponse } from './types'

/** 写真から出品の下書きを作ってもらう。失敗したら ApiError（502 AI_UNAVAILABLE・429 RATE_LIMITED など） */
export function requestPhotoDraft(mediaIds: string[]): Promise<AIDraftResponse> {
  return api<AIDraftResponse>('POST', '/ai/listing-drafts/photos', { mediaIds })
}
