// 出品フォームの価格のグラフ（軽い SVG。グラフのライブラリは使わない）。
//   - ReachChart：「¥X なら、予算が届く人 ○人」の階段のグラフ。入れた価格に縦の線
//   - OutlookChart：直近 14 日の日ごとの探している人（棒）と、次の 7 日の見通し（点線）
// 色はアプリの「ホット」のオレンジ（--hot / --hot-soft / --hot-ink）。1〜2 人の点は数を出さず、薄い色で「少数」。
// viewBox で幅に合わせて伸び縮みする（360px の画面でも文字が読める大きさ）。
import { yen } from '../lib/labels'
import type { DayPoint, ReachPoint } from '../lib/types'

const W = 320
const H = 150
const PAD = { l: 30, r: 10, t: 14, b: 28 }
const PW = W - PAD.l - PAD.r
const PH = H - PAD.t - PAD.b
/** 1〜2 人（数を出さない点）を描く高さ。目盛りの数字とは合わせない */
const FEW_HEIGHT = 1.5

function shortYen(n: number): string {
  if (n >= 10000) return `¥${(n / 10000).toLocaleString('ja-JP', { maximumFractionDigits: 1 })}万`
  return yen(n)
}

function heightOf(p: { people: number | null; label: string }): number {
  if (p.people != null) return p.people
  return p.label === '少数' ? FEW_HEIGHT : 0
}

/** 「¥X なら、予算が届く人 ○人」の階段のグラフ */
export function ReachChart({ points, entered }: { points: ReachPoint[]; entered: ReachPoint | null }) {
  if (points.length < 2) return null
  const lo = points[0].price
  const hi = points[points.length - 1].price
  const yMax = Math.max(3, ...points.map(heightOf))
  const x = (price: number) => PAD.l + ((Math.min(Math.max(price, lo), hi) - lo) / (hi - lo)) * PW
  const y = (v: number) => PAD.t + PH - (v / yMax) * PH
  const step = PW / (points.length - 1)

  // 階段の線：各点から次の点まで水平、そこで下がる
  let d = `M ${x(lo)} ${y(0)}`
  points.forEach((p, i) => {
    const px = x(p.price)
    const nx = i < points.length - 1 ? x(points[i + 1].price) : px + step / 2
    d += ` L ${px} ${y(heightOf(p))} L ${Math.min(nx, PAD.l + PW)} ${y(heightOf(p))}`
  })
  d += ` L ${PAD.l + PW} ${y(0)} Z`

  const mid = points[Math.floor(points.length / 2)]
  const desc = points.map((p) => `${yen(p.price)}で${p.label}`).join('、')
  return (
    <svg className="pi-chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`予算が届く人の数のグラフ。${desc}`}>
      <title>予算が届く人の数</title>
      <line x1={PAD.l} y1={y(0)} x2={PAD.l + PW} y2={y(0)} className="pi-axis" />
      <text x={PAD.l - 4} y={y(yMax) + 4} className="pi-tick" textAnchor="end">
        {Math.round(yMax)}
      </text>
      <text x={PAD.l - 4} y={y(0) + 4} className="pi-tick" textAnchor="end">
        0
      </text>
      <path d={d} className="pi-area" />
      {/* 1〜2 人の区間は薄くして「少数」 */}
      {points.map((p) =>
        p.people == null && p.label === '少数' ? (
          <rect key={p.price} x={x(p.price)} y={y(FEW_HEIGHT)} width={Math.max(0, Math.min(step, PAD.l + PW - x(p.price)))}
            height={y(0) - y(FEW_HEIGHT)} className="pi-few" />
        ) : null,
      )}
      {[points[0], mid, points[points.length - 1]].map((p, i) => (
        <text key={i} x={x(p.price)} y={H - 10} className="pi-tick" textAnchor={i === 0 ? 'start' : i === 2 ? 'end' : 'middle'}>
          {shortYen(p.price)}
        </text>
      ))}
      {entered && (
        <g>
          <line x1={x(entered.price)} y1={PAD.t - 4} x2={x(entered.price)} y2={y(0)} className="pi-mark" />
          <text x={Math.min(Math.max(x(entered.price), PAD.l + 24), PAD.l + PW - 24)} y={PAD.t - 4} className="pi-mark-label" textAnchor="middle">
            {entered.label}
          </text>
        </g>
      )}
    </svg>
  )
}

function md(date: string): string {
  const [, m, d] = date.split('-')
  return `${Number(m)}/${Number(d)}`
}

/** 直近 14 日の棒と、次の 7 日の見通し（点線） */
export function OutlookChart({ days, forecast }: { days: DayPoint[]; forecast: DayPoint[] }) {
  if (days.length === 0) return null
  const all = [...days, ...forecast]
  const yMax = Math.max(3, ...days.map(heightOf), ...forecast.map((f) => f.value ?? 0))
  const slot = PW / all.length
  const x = (i: number) => PAD.l + slot * i + slot / 2
  const y = (v: number) => PAD.t + PH - (v / yMax) * PH
  const todayX = PAD.l + slot * days.length
  const line = forecast.map((f, i) => `${x(days.length + i)},${y(f.value ?? 0)}`).join(' ')
  const last = forecast[forecast.length - 1]
  const desc =
    days.map((p) => `${md(p.date)} ${p.label}`).join('、') +
    (last ? `。見通し：${md(forecast[0].date)}〜${md(last.date)}は1日あたり${forecast.map((f) => f.label).join('・')}` : '')
  return (
    <svg className="pi-chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`日ごとの探している人のグラフ。${desc}`}>
      <title>日ごとの探している人と、次の7日の見通し</title>
      <line x1={PAD.l} y1={y(0)} x2={PAD.l + PW} y2={y(0)} className="pi-axis" />
      <text x={PAD.l - 4} y={y(yMax) + 4} className="pi-tick" textAnchor="end">
        {Math.round(yMax)}
      </text>
      <text x={PAD.l - 4} y={y(0) + 4} className="pi-tick" textAnchor="end">
        0
      </text>
      <rect x={todayX} y={PAD.t} width={PAD.l + PW - todayX} height={PH} className="pi-future" />
      {days.map((p, i) => {
        const h = heightOf(p)
        if (h <= 0) return null
        const bw = Math.max(2, slot * 0.7)
        return (
          <rect key={p.date} x={x(i) - bw / 2} y={y(h)} width={bw} height={y(0) - y(h)} rx={1.5}
            className={p.people == null ? 'pi-few' : 'pi-bar'} />
        )
      })}
      {forecast.length > 0 && (
        <polyline points={`${x(days.length - 1)},${y(heightOf(days[days.length - 1]))} ${line}`} className="pi-forecast" />
      )}
      <line x1={todayX} y1={PAD.t} x2={todayX} y2={y(0)} className="pi-axis" />
      <text x={PAD.l} y={H - 10} className="pi-tick" textAnchor="start">
        {md(days[0].date)}
      </text>
      <text x={x(days.length - 1)} y={H - 10} className="pi-tick" textAnchor="middle">
        今日
      </text>
      {last && (
        <text x={PAD.l + PW} y={H - 10} className="pi-tick" textAnchor="end">
          {md(last.date)}
        </text>
      )}
      {/* 「見通し」は下に置く（点線は上に向かうことが多く、重ならないように） */}
      <text x={(todayX + PAD.l + PW) / 2} y={PAD.t + PH - 6} className="pi-tick" textAnchor="middle">
        見通し
      </text>
    </svg>
  )
}
