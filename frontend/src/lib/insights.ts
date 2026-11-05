// 出品の分析の小さな道具（変化の言葉・探している人の増減の言葉）。
import type { InsightChange, InsightSeekers } from './types'

export type ChangeView = { cls: 'up' | 'down' | 'flat'; text: string; aria: string }

/** 直近 7 日と、その前の 7 日の比べ。色だけに頼らず、矢印と言葉も付ける */
export function changeView(c: InsightChange, unit = '回'): ChangeView {
  const { current, previous } = c
  if (current === previous) {
    return { cls: 'flat', text: previous === 0 ? 'まだありません' : '先週と同じ', aria: '先週と同じです' }
  }
  if (previous === 0) {
    return { cls: 'up', text: `▲ 先週は0${unit}`, aria: `先週は0${unit}でした` }
  }
  const pct = Math.round(((current - previous) / previous) * 100)
  if (pct === 0) return { cls: 'flat', text: '先週とほぼ同じ', aria: '先週とほぼ同じです' }
  return pct > 0
    ? { cls: 'up', text: `▲ ${pct}%`, aria: `先週より${pct}パーセント増えました` }
    : { cls: 'down', text: `▼ ${-pct}%`, aria: `先週より${-pct}パーセント減りました` }
}

/** 探している人の増減（両方 3 人未満なら出さない） */
export function seekerTrendView(s: InsightSeekers): ChangeView | null {
  switch (s.trend) {
    case 'up':
      return { cls: 'up', text: '▲ 増えています', aria: '先週より増えています' }
    case 'down':
      return { cls: 'down', text: '▼ 減っています', aria: '先週より減っています' }
    case 'flat':
      return { cls: 'flat', text: '先週と同じくらい', aria: '先週と同じくらいです' }
    default:
      return null
  }
}

/** 「10/20」 */
export function md(date: string): string {
  const [, m, d] = date.split('-')
  return `${Number(m)}/${Number(d)}`
}

/** 画面に出す探している人：ライブの人数（WebSocket）が届いていればそれ、なければ REST の値。増減の矢印（trend）は REST のまま */
export function withLiveSeekers(s: InsightSeekers, live: { count: number | null; label: string | null } | undefined): InsightSeekers {
  return live ? { ...s, count: live.count, label: live.label } : s
}
