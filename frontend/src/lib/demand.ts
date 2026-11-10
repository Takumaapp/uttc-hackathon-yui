// 需要（ホット）の画面で使う小さな道具。
import type { DemandGenre } from './types'
import { trendPercent } from './trend'

/** ジャンルを URL のクエリにする（ジャンルの詳細の URL と、「この条件で出品する」で使う） */
export function genreQuery(g: DemandGenre): URLSearchParams {
  const q = new URLSearchParams({ category: g.category.code })
  if (g.color) q.set('color', g.color.code)
  if (g.heightBucket != null) q.set('height', String(g.heightBucket))
  if (g.genderTarget) q.set('gender', g.genderTarget)
  return q
}

/** URL のクエリと同じジャンルか */
export function sameGenre(g: DemandGenre, q: URLSearchParams): boolean {
  return (
    g.category.code === q.get('category') &&
    (g.color?.code ?? null) === q.get('color') &&
    (g.heightBucket != null ? String(g.heightBucket) : null) === q.get('height') &&
    (g.genderTarget ?? null) === q.get('gender')
  )
}

/** 「この条件で出品する」の行き先。出品のしかた（動画か写真か）を選ぶ画面に、カテゴリ・色・対象・身長を引き継ぐ */
export function sellPath(g: DemandGenre): string {
  return sellPathFor(genreQuery(g), g.label)
}

/** 条件（category・color・height・gender のクエリ）と見出しから「この条件で出品する」の行き先を作る（需要マップでも使う） */
export function sellPathFor(cond: URLSearchParams, label: string): string {
  const q = new URLSearchParams(cond)
  q.set('from', label)
  return `/sell?${q}`
}

/** ランキングの行に出す素材の 1 行：上位 2 つ・ほか・指定なし（試作の matLine と同じ）。少数なら出さない */
export function materialLine(g: DemandGenre): string | null {
  if (g.peopleCount == null || g.materialBreakdown.length === 0) return null
  const named = g.materialBreakdown.filter((m) => m.code !== 'none')
  const none = g.materialBreakdown.find((m) => m.code === 'none')
  const parts = named.slice(0, 2).map((m) => `${m.nameJa} ${m.peopleCount}人`)
  const rest = named.slice(2).reduce((s, m) => s + m.peopleCount, 0)
  if (rest) parts.push(`ほか ${rest}人`)
  if (none) parts.push(`指定なし ${none.peopleCount}人`)
  return `素材：${parts.join('・')}`
}

/** 前回の順位からの動き（順位の数字の下に ▲5 / ▼2 / →。前回がランク外の NEW は伸びのバッジと重なるので出さない） */
export function rankMove(g: DemandGenre): { cls: 'up' | 'down' | 'flat'; text: string; aria: string } | null {
  if (g.previousRank == null || g.growth?.isNew) return null // NEW には順位の動きを出さない（サーバーも付けないが、念のため）
  const d = g.previousRank - g.rank
  if (d > 0) return { cls: 'up', text: `▲${d}`, aria: `前回の${g.previousRank}位から${d}つ上がりました` }
  if (d < 0) return { cls: 'down', text: `▼${-d}`, aria: `前回の${g.previousRank}位から${-d}つ下がりました` }
  return { cls: 'flat', text: '→', aria: '前回と同じ順位' }
}

/** 人数の伸びのバッジ（+216% / -12% / 横ばい / NEW。どの画面も同じ形）。3 人未満で隠しているときは null（何も出さない） */
export function growthText(g: DemandGenre): { cls: 'up' | 'down' | 'flat' | 'new'; text: string; aria: string } | null {
  if (!g.growth) return null
  if (g.growth.isNew) return { cls: 'new', text: 'NEW', aria: '前の回は少数か、ありませんでした' }
  const p = g.growth.percent
  if (p == null || g.growth.trend == null) return null
  return { cls: g.growth.trend, ...trendPercent(g.growth.trend, p) }
}
