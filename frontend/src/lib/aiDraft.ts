// AI の下書き（docs/api-design.md 4.11）。
// 写真：アップロード済みの写真の ID を渡すと、Gemini が写真を見て出品フォームの下書きを返す（数秒〜十数秒）。
// 動画：アップロード済みの動画の ID を渡すと、Gemini が映像と話した内容から下書きを返す（数十秒かかることがある。
// サーバーは解析が終わるまで待ってから返すので、画面はその間「解析中」を出しておく）。
import { api } from './api'
import type { AIDraftResponse, VideoDraftResponse } from './types'

/** 写真から出品の下書きを作ってもらう。失敗したら ApiError（502 AI_UNAVAILABLE・429 RATE_LIMITED など） */
export function requestPhotoDraft(mediaIds: string[]): Promise<AIDraftResponse> {
  return api<AIDraftResponse>('POST', '/ai/listing-drafts/photos', { mediaIds })
}

/** 動画（しゃべるだけ出品）から下書きを作ってもらう。失敗したら ApiError（502・429 など） */
export function requestVideoDraft(mediaId: string): Promise<VideoDraftResponse> {
  return api<VideoDraftResponse>('POST', '/ai/listing-drafts/video', { mediaId })
}
