// 「撮るだけ需要チェック」（/check）の道具。写真 → AI の下書き（既存の POST /ai/listing-drafts/photos）→
// 読み取った条件で「探している人」（既存の GET /demand/price-insight）を数える。出品はまだしない。
// 数え方・3 人未満を「少数」にするのはサーバー（出品フォームの SeekersLine と同じ）。ここでは正確な少人数を作らない。
import type { ItemPrefill } from '../components/ItemForm'
import { genderTargetLabels } from './labels'
import type { AIDraft, GenderTarget, PriceInsight } from './types'

/** 合う身長の「前後」（5cm 刻みのまとまり）。出品フォームに渡すと ±5cm の幅になる（sellPrefill.ts と同じ） */
export const HEIGHT_CENTERS = Array.from({ length: 17 }, (_, i) => 125 + i * 5) // 125〜205

/** AI の合う身長の幅（下限・上限）から、5cm 刻みの真ん中を決める。なければ null（身長の指定なし） */
export function heightCenter(fit: { min: number; max: number } | null | undefined): number | null {
  if (!fit) return null
  const c = Math.round((fit.min + fit.max) / 2 / 5) * 5
  return Math.min(HEIGHT_CENTERS[HEIGHT_CENTERS.length - 1], Math.max(HEIGHT_CENTERS[0], c))
}

/** チェックの条件（AI が読み取り、画面で直せる） */
export type CheckCondition = {
  category: string // カテゴリのコード（'' は読み取れなかった）
  color: string // '' は色の指定なし
  gender: GenderTarget
  height: number | null // 「170cm前後」の 170
}

export function conditionFromDraft(d: AIDraft): CheckCondition {
  return {
    category: d.categoryCode ?? '',
    color: d.colorCode ?? '',
    gender: d.genderTarget,
    height: heightCenter(d.fitHeight),
  }
}

/** GET /demand/price-insight のクエリ（カテゴリがなければ null） */
export function insightQuery(c: CheckCondition): string | null {
  if (!c.category) return null
  const q = new URLSearchParams({ category: c.category, gender: c.gender })
  if (c.color) q.set('color', c.color)
  if (c.height != null) {
    q.set('heightMin', String(c.height - 5))
    q.set('heightMax', String(c.height + 5))
  }
  return q.toString()
}

/** 「ブラック／ジャケット／170cm前後／メンズ」 */
export function conditionLabel(c: CheckCondition, names: { category?: string; color?: string }): string {
  return [names.color, names.category, c.height != null ? `${c.height}cm前後` : null, genderTargetLabels[c.gender]]
    .filter((s): s is string => !!s)
    .join('／')
}

/** 人数の言葉（"12人" / "少数" / null）を、大きく見せる形にする。3 人未満は人数にしない */
export type Headline =
  | { kind: 'count'; n: number }
  | { kind: 'few' }
  | { kind: 'none' }

export function headlineOf(s: Pick<PriceInsight, 'peopleCount' | 'peopleLabel'>): Headline {
  if (s.peopleCount != null && s.peopleCount >= 3) return { kind: 'count', n: s.peopleCount }
  if (s.peopleLabel) return { kind: 'few' }
  return { kind: 'none' }
}

/** 結果の下に出す一言（読点の切れ目の行ごと。画面で行を分けて、数字の途中で折り返さない） */
export function insightSentence(h: Headline, trend: 'up' | 'flat' | 'down' | undefined): string[] {
  if (h.kind === 'count') {
    return trend === 'up'
      ? ['探している人が増えています。', `いま出せば、${h.n}人に届きます`]
      : [`いま出せば、探している${h.n}人に届きます`]
  }
  if (h.kind === 'few') return ['探している人はまだ少数です。', '出品すると、これから探す人に届きます']
  return ['まだ探している人はいません。', '出品すると、これから探す人に届きます']
}

export const trendWords: Record<'up' | 'flat' | 'down', { mark: string; text: string }> = {
  up: { mark: '▲', text: 'いま増えています' },
  flat: { mark: '→', text: '横ばいです' },
  down: { mark: '▼', text: '落ち着いてきました' },
}

/**
 * 条件を出品フォームの初めの値にする（画面で直した条件は AI の下書きより優先される）。
 * 写真（アップロード済み）と AI の下書きは、この値と一緒に画面の state（location.state.demandCheck）で渡す。
 */
export function prefillOf(c: CheckCondition): ItemPrefill {
  const p: ItemPrefill = { genderTarget: c.gender }
  if (c.category) p.categoryCode = c.category
  if (c.color) p.colorCode = c.color
  if (c.height != null) p.fitHeight = { min: c.height - 5, max: c.height + 5 }
  return p
}
