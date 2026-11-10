// 「撮るだけ需要チェック」（/check）の道具。写真 → AI の下書き（既存の POST /ai/listing-drafts/photos）→
// 読み取った条件で「探している人」（既存の GET /demand/price-insight）を数える。出品はまだしない。
// 数え方・3 人未満を「少数」にするのはサーバー（出品フォームの SeekersLine と同じ）。ここでは正確な少人数を作らない。
import type { ItemPrefill } from '../components/ItemForm'
import { genderTargetLabels } from './labels'
import type { AIDraft, GenderTarget, Me, PriceInsight } from './types'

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

/** どの値をプロフィールから入れたか（画面に「プロフィールから」と出す） */
export type FromProfile = { gender: boolean; height: boolean }

type ProfileLike = Pick<Me, 'gender' | 'heightCm'> | null | undefined

/** プロフィールの性別を、服の対象にする（男性 → メンズ・女性 → レディース。それ以外は決めない） */
function profileGender(me: ProfileLike): GenderTarget | null {
  return me?.gender === 'male' ? 'mens' : me?.gender === 'female' ? 'womens' : null
}

/** プロフィールの身長を、5cm 刻みの真ん中にする（なければ null） */
function profileHeight(me: ProfileLike): number | null {
  return me?.heightCm ? heightCenter({ min: me.heightCm, max: me.heightCm }) : null
}

/**
 * AI の下書きから条件を作る。AI が対象を「確か（自信 high）」と言い切っていないときは、プロフィールの性別を使う
 * （AI は服の見た目だけで男女を決めがちで、レザーのライダースが「レディース」になって人数が 0 になった）。
 * 身長は、AI が決めきれていない（身長なし・自信が低い）ときだけプロフィールで補う。使ったら fromProfile に印を付ける。
 */
export function conditionFromDraftWithProfile(d: AIDraft, me: ProfileLike): { cond: CheckCondition; fromProfile: FromProfile } {
  const cond = conditionFromDraft(d)
  const fromProfile: FromProfile = { gender: false, height: false }
  const pg = profileGender(me)
  if (pg && pg !== cond.gender && d.confidence?.genderTarget !== 'high') {
    cond.gender = pg
    fromProfile.gender = true
  }
  const ph = profileHeight(me)
  if (ph != null && ph !== cond.height && (cond.height == null || d.confidence?.fitHeight === 'low')) {
    cond.height = ph
    fromProfile.height = true
  }
  return { cond, fromProfile }
}

/** 条件を変えたとき、プロフィールの値になった項目に印を付ける（前の印は、値が変わっていなければそのまま） */
export function fromProfileAfter(prev: FromProfile, from: CheckCondition, to: CheckCondition, me: ProfileLike): FromProfile {
  const pg = profileGender(me)
  const ph = profileHeight(me)
  return {
    gender: to.gender === from.gender ? prev.gender : pg != null && to.gender === pg,
    height: to.height === from.height ? prev.height : ph != null && to.height === ph,
  }
}

/** この条件の対象が、プロフィールの性別と同じか（人数が 0・少数のとき、プロフィールの対象の結果を先に見せるかの判断に使う） */
export function isProfileGender(c: CheckCondition, me: ProfileLike): boolean {
  const pg = profileGender(me)
  return pg != null && c.gender === pg
}

/**
 * 人数が 0・少数のときに試す「近い条件」（身長・対象だけ変える。多くても 4 つ）。
 * プロフィールの身長・対象 → 身長を外す → 対象を入れ替える、の順。いまの条件と同じものは入れない。
 */
export function nearbyConditions(c: CheckCondition, me: ProfileLike): CheckCondition[] {
  const pg = profileGender(me)
  const ph = profileHeight(me)
  const alt: GenderTarget = c.gender === 'mens' ? 'womens' : 'mens'
  const gender = pg ?? alt
  const list: CheckCondition[] = [
    { ...c, gender: pg ?? c.gender, height: ph ?? c.height },
    { ...c, height: null },
    { ...c, gender },
    { ...c, gender, height: null },
  ]
  const seen = new Set<string>([`${c.gender}/${c.height}`])
  return list.filter((x) => {
    const k = `${x.gender}/${x.height}`
    if (seen.has(k)) return false
    seen.add(k)
    return true
  })
}

/** 「170cm前後・メンズなら」（身長がなければ「身長を指定せず・メンズなら」） */
export function nearbyLabel(c: CheckCondition): string {
  return `${c.height != null ? `${c.height}cm前後` : '身長を指定せず'}・${genderTargetLabels[c.gender]}なら`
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

/**
 * 出品フォームに渡す下書きが、画面で確認した条件と食い違うか（対象が違う・身長の目安が違う）。
 * 食い違うと、下書きの説明文が別の対象・身長で書かれているので、フォームで確認した条件を渡して書き直してもらう。
 */
export function draftIsStale(d: AIDraft, c: CheckCondition): boolean {
  if (d.genderTarget !== c.gender) return true
  const own = heightCenter(d.fitHeight)
  return own != null && c.height != null && own !== c.height
}
