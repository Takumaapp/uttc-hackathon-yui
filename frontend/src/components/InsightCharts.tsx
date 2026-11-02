// 出品の分析のグラフ（軽い SVG。グラフのライブラリは使わない）。
//   - Sparkline：一覧のカードの 14 日の閲覧（小さな折れ線）
//   - DailyChart：商品の画面の 14 日の閲覧・いいね・保存（3 本の折れ線。線の種類も変えて、色が見分けにくくても読める）
// 色はアプリの色（閲覧 = --accent、いいね = --hot、保存 = --good）。ライト・ダークは CSS の変数が切り替える。
// viewBox で幅に合わせて伸び縮みする（360px・390px の画面でも文字が読める大きさ）。
import { md } from '../lib/insights'

const W = 320
const H = 160
const PAD = { l: 26, r: 10, t: 12, b: 26 }
const PW = W - PAD.l - PAD.r
const PH = H - PAD.t - PAD.b

/** 14 日の閲覧の小さな折れ線 */
export function Sparkline({ values, label }: { values: number[]; label: string }) {
  const w = 100
  const h = 30
  const max = Math.max(1, ...values)
  const x = (i: number) => (values.length < 2 ? 0 : (i / (values.length - 1)) * w)
  const y = (v: number) => h - 3 - (v / max) * (h - 8)
  const pts = values.map((v, i) => `${x(i).toFixed(1)},${y(v).toFixed(1)}`).join(' ')
  return (
    <svg className="ins-spark" viewBox={`0 0 ${w} ${h}`} role="img" aria-label={label} preserveAspectRatio="none">
      <polyline points={`0,${h} ${pts} ${w},${h}`} className="ins-spark-area" />
      <polyline points={pts} className="ins-spark-line" vectorEffect="non-scaling-stroke" />
    </svg>
  )
}

type Day = { date: string; views: number; likes: number; saves: number }

const SERIES = [
  { key: 'views', label: '見られた', cls: 'ins-s-views' },
  { key: 'likes', label: 'いいね', cls: 'ins-s-likes' },
  { key: 'saves', label: '保存', cls: 'ins-s-saves' },
] as const

/** 14 日の閲覧・いいね・保存 */
export function DailyChart({ days }: { days: Day[] }) {
  if (days.length < 2) return null
  const yMax = Math.max(3, ...days.flatMap((d) => [d.views, d.likes, d.saves]))
  const x = (i: number) => PAD.l + (i / (days.length - 1)) * PW
  const y = (v: number) => PAD.t + PH - (v / yMax) * PH
  const desc = days.map((d) => `${md(d.date)} 閲覧${d.views}・いいね${d.likes}・保存${d.saves}`).join('、')
  const mid = Math.floor(days.length / 2)
  return (
    <svg className="ins-chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`14日間の閲覧・いいね・保存の数。${desc}`}>
      <title>14日間の閲覧・いいね・保存</title>
      {[0, 0.5, 1].map((r) => (
        <g key={r}>
          <line x1={PAD.l} x2={PAD.l + PW} y1={y(yMax * r)} y2={y(yMax * r)} className={r === 0 ? 'ins-axis' : 'ins-grid'} />
          <text x={PAD.l - 5} y={y(yMax * r) + 4} className="ins-tick" textAnchor="end">
            {Math.round(yMax * r)}
          </text>
        </g>
      ))}
      {SERIES.map((s) => {
        const pts = days.map((d, i) => `${x(i).toFixed(1)},${y(d[s.key]).toFixed(1)}`).join(' ')
        const last = days.length - 1
        return (
          <g key={s.key} className={s.cls}>
            <polyline points={pts} className="ins-line" />
            <circle cx={x(last)} cy={y(days[last][s.key])} r={3.2} className="ins-dot" />
          </g>
        )
      })}
      <text x={PAD.l} y={H - 8} className="ins-tick" textAnchor="start">
        {md(days[0].date)}
      </text>
      <text x={x(mid)} y={H - 8} className="ins-tick" textAnchor="middle">
        {md(days[mid].date)}
      </text>
      <text x={PAD.l + PW} y={H - 8} className="ins-tick" textAnchor="end">
        今日
      </text>
    </svg>
  )
}

/** グラフの凡例（線の見本つき） */
export function ChartLegend() {
  return (
    <ul className="ins-legend">
      {SERIES.map((s) => (
        <li key={s.key} className={s.cls}>
          <svg width="26" height="8" viewBox="0 0 26 8" aria-hidden="true">
            <line x1="1" x2="25" y1="4" y2="4" className="ins-line" />
          </svg>
          {s.label}
        </li>
      ))}
    </ul>
  )
}
