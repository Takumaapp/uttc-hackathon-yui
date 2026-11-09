// 「探している人の増減」の言葉（画面ぜんぶでこの 1 か所）。
// 増えた・横ばい・減ったの判定はサーバーが 1 つのきまりで決める（backend/internal/demand/trend.go の WeekTrend：
// いま ÷ 7 日前 が 1.2 倍以上で増加、0.8 倍以下で減少、その間は横ばい。どちらも 3 人未満なら言わない）。
// 画面は自分で % から判定し直さず、サーバーの trend をそのまま言葉にする。
export type Trend = 'up' | 'flat' | 'down'

/** 矢印つきの短い言葉（見張り・分析・ランキングで共通） */
export const trendMark: Record<Trend, string> = { up: '▲ 増えています', flat: '→ 横ばい', down: '▼ 減っています' }

/** 伸びの数字つきバッジ（ホット・ホーム・ジャンルで共通：+216% / -12% / 横ばい）。% は増えた・減ったときだけ出す */
export function trendPercent(trend: Trend, percent: number): { text: string; aria: string } {
  if (trend === 'up') return { text: `+${percent}%`, aria: `人数が${percent}%増えました` }
  if (trend === 'down') return { text: `${percent}%`, aria: `人数が${-percent}%減りました` }
  return { text: '横ばい', aria: '人数はほとんど変わりません' }
}
