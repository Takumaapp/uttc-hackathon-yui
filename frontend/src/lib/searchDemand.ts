// さがすの「この条件を探している人」（GET /demand/seekers）の道具。
// 検索のキーワードが AI で正規化された条件（カテゴリ・色・対象・身長）を、出品フォームと同じ数え方で数える。
// 3 人未満を「少数」にするのはサーバー。ここでは正確な少人数を作らない。
import { insightQuery, heightCenter, type CheckCondition } from './demandCheck'
import { genderTargetLabels } from './labels'
import type { Masters } from './masters'
import type { Normalized } from './types'
import type { SearchState } from './search'

/** 検索の条件から、需要を数える条件を作る。カテゴリが読めない・色が 2 つ以上のときは null（数えない） */
export function searchDemandCondition(state: SearchState, nz: Normalized | null): CheckCondition | null {
  const f = state.filters
  const category = f.category ?? nz?.categoryCode ?? null
  if (!category) return null // カテゴリがないと数えられない（色だけでは数えない）
  const colors = f.colors.length > 0 ? f.colors : (nz?.colorCodes ?? [])
  if (colors.length > 1) return null // 色が複数なら「この条件」がひとつに決まらない
  const gender = f.gender ?? (nz?.genderTarget === 'mens' || nz?.genderTarget === 'womens' ? nz.genderTarget : 'unisex')
  const h = f.height ?? nz?.heightCm ?? null
  return { category, color: colors[0] ?? '', gender, height: h != null ? heightCenter({ min: h, max: h }) : null }
}

/** GET /demand/seekers のクエリ。includeMe：見ている本人の検索も数える（ホット・商品の札と同じ「出品者以外の全員」） */
export function searchDemandQuery(c: CheckCondition): string | null {
  const q = insightQuery(c)
  return q ? `${q}&includeMe=true` : null
}

/** 「ブラック／ジャケット」「ブラック／ジャケット／170cm前後／メンズ」（色が先。CondText が「ブラックのジャケット」と出す） */
export function searchDemandLabel(c: CheckCondition, masters: Masters): string {
  const cat = masters.categories.flatMap((p) => [p, ...(p.children ?? [])]).find((x) => x.code === c.category)?.nameJa ?? c.category
  const col = c.color ? (masters.colors.find((x) => x.code === c.color)?.nameJa ?? c.color) : ''
  return [col, cat, c.height != null ? `${c.height}cm前後` : '', c.gender !== 'unisex' ? genderTargetLabels[c.gender] : ''].filter(Boolean).join('／')
}
