// AI の下書き（docs/api-design.md 4.11）。
// 写真：アップロード済みの写真の ID を渡すと、Gemini が写真を見て出品フォームの下書きを返す（数秒〜十数秒）。
// 動画：アップロード済みの動画の ID を渡すと、Gemini が映像と話した内容から下書きを返す（数十秒かかることがある。
// サーバーは解析が終わるまで待ってから返すので、画面はその間「解析中」を出しておく）。
import { api, ApiError } from './api'
import { heightCenter } from './demandCheck'
import type { AIDraftResponse, GenderTarget, Me, VideoDraftResponse } from './types'

/** 出品者がすでに決めている条件。下書きの文章（説明・着こなし）をこれと食い違わせないために渡す */
export type DraftHint = {
  genderTarget?: GenderTarget
  fitHeightMin?: number
  fitHeightMax?: number
  /** プロフィールから作った「ゆるいヒント」。AI が対象を「確か（high）」と言い切っているときはそちらを使う（サーバーが決める） */
  soft?: boolean
}

/**
 * プロフィールの性別・身長から作るヒント（出品フォームに直接入ったとき。需要チェックからの引き継ぎには prefill の値を使う）。
 * 男性 → メンズ・女性 → レディース。「どちらも」（unspecified）・その他は対象のヒントを付けない。身長は 5cm 刻みの前後 ±5cm。
 * AI は服の見た目だけで男女を決めがちで、メンズのレザーのライダースが「レディース」になり、探している人が 0 人に見えた。
 */
export function profileHint(me: Pick<Me, 'gender' | 'heightCm'> | null | undefined): DraftHint | undefined {
  if (!me) return undefined
  const hint: DraftHint = { soft: true }
  if (me.gender === 'male') hint.genderTarget = 'mens'
  else if (me.gender === 'female') hint.genderTarget = 'womens'
  const c = me.heightCm ? heightCenter({ min: me.heightCm, max: me.heightCm }) : null
  if (c != null) {
    hint.fitHeightMin = c - 5
    hint.fitHeightMax = c + 5
  }
  return hint.genderTarget || hint.fitHeightMin ? hint : undefined
}

/**
 * 通信が切れた・サーバーの 5xx（502 AI_UNAVAILABLE など。しばらく使っていないあとの 1 回目は、起動に 30 秒以上かかって 502 になることがある）のときだけ、
 * 画面に出さずにもう 1 回だけやり直す。4xx（429 の使いすぎ・入力の誤り）はやり直しても同じなので、そのまま投げる。
 * サーバーも別のリージョンで 1 回やり直す（写真の下書きは最悪 34 秒）ので、1 回目に 40 秒以上かかっていたらこちらはやり直さない
 * （待たせる時間が 80 秒を超えないように。写真は最悪でも約 74 秒）。
 */
const RETRY_WITHIN_MS = 40_000

async function withRetry<T>(run: () => Promise<T>): Promise<T> {
  const startedAt = Date.now()
  try {
    return await run()
  } catch (err) {
    if (err instanceof ApiError && (err.status === 0 || err.status >= 500) && Date.now() - startedAt < RETRY_WITHIN_MS) return run()
    throw err
  }
}

/** 写真から出品の下書きを作ってもらう。失敗したら ApiError（502 AI_UNAVAILABLE・429 RATE_LIMITED など。5xx・通信切れは 1 回だけ自動でやり直したあとの失敗） */
export function requestPhotoDraft(mediaIds: string[], hint?: DraftHint): Promise<AIDraftResponse> {
  return withRetry(() => api<AIDraftResponse>('POST', '/ai/listing-drafts/photos', hint ? { mediaIds, hint } : { mediaIds }))
}

/** 動画（しゃべるだけ出品）から下書きを作ってもらう。失敗したら ApiError（502・429 など） */
export function requestVideoDraft(mediaId: string, hint?: DraftHint): Promise<VideoDraftResponse> {
  return withRetry(() => api<VideoDraftResponse>('POST', '/ai/listing-drafts/video', hint ? { mediaId, hint } : { mediaId }))
}
