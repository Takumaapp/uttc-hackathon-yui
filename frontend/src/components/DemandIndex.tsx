// ホームの一番上の「需要インデックス」（2026-11-07）：いま探している人の全体の数を、株価ボードのように見せる。
// GET /api/demand/index（ゲストも見られる）。数字は直近 7 日に、どのジャンルでもよいので 1 回でも探した人の数（イベントの数ではなく、同じ人は 1 人。ホットカードの「ジャンルごとの人数」とは別物なので「全ジャンル」と書く）、伸びは前の 7 日との比べ、線は 14 日の日ごとの人数。
// 動かし方：はじめて見えたときだけ数え上げ。リアルタイム用の話題（WebSocket）は商品・出品者ごとだけなので、
// 表示中は 60 秒ごとに読み直し、数が増えたら数字をぴくっと光らせる。「視差効果を減らす」の人には動かさない。
// 読み込み中は形だけの箱、失敗したら何も出さない（ホームの新着は見られる）。
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import type { DemandIndexResponse } from '../lib/types'
import { usePulse } from '../lib/usePulse'
import { condParts } from '../lib/cond'
import { CountUp, HERO_COUNT_MS } from './CountUp'
import { LiveDot } from './LiveDot'

const REFRESH_MS = 60_000

function useDemandIndex(): { data: DemandIndexResponse | null; loading: boolean } {
  const [data, setData] = useState<DemandIndexResponse | null>(null)
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let alive = true
    const load = () =>
      api<DemandIndexResponse>('GET', '/demand/index').then(
        (r) => {
          if (alive) setData(r)
        },
        () => {}, // 失敗したら、前の値のまま（はじめてなら何も出さない）
      )
    void load().finally(() => {
      if (alive) setLoading(false)
    })
    const tick = () => {
      if (document.visibilityState === 'visible') void load()
    }
    const id = setInterval(tick, REFRESH_MS)
    document.addEventListener('visibilitychange', tick)
    return () => {
      alive = false
      clearInterval(id)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [])
  return { data, loading }
}

const W = 280
const H = 56
const PAD = 6

/** 14 日の折れ線。最後の点を目立たせる。色は需要の緑だけ */
function Sparkline({ series }: { series: DemandIndexResponse['series'] }) {
  if (series.length < 2) return null
  const max = Math.max(...series.map((s) => s.people), 1)
  const min = Math.min(...series.map((s) => s.people))
  const span = Math.max(max - min, 1)
  const pts = series.map((s, i) => ({
    x: PAD + (i * (W - PAD * 2)) / (series.length - 1),
    y: PAD + (H - PAD * 2) * (1 - (s.people - min) / span),
  }))
  const line = pts.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')
  const area = `${PAD},${H} ${line} ${W - PAD},${H}`
  const last = pts[pts.length - 1]
  const first = series[0].people
  const end = series[series.length - 1].people
  const trend = end > first ? '増えています' : end < first ? '少しおちついています' : 'ほぼ横ばいです'
  const label = `直近${series.length}日の探している人の推移：${first.toLocaleString('ja-JP')}人から${end.toLocaleString('ja-JP')}人へ、${trend}`
  return (
    <svg className="dix-spark" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={label}>
      <polygon points={area} className="dix-spark-area" />
      <polyline points={line} className="dix-spark-line" />
      <circle cx={last.x} cy={last.y} r="7" className="dix-spark-halo" />
      <circle cx={last.x} cy={last.y} r="3.6" className="dix-spark-dot" />
    </svg>
  )
}

function Change({ rate }: { rate: number }) {
  const cls = rate > 0 ? 'up' : 'flat' // 下がっても赤にしない（ふつうのグレー）
  const aria = rate > 0 ? `先週より${rate}%増えています` : rate < 0 ? `先週より${-rate}%減っています` : '先週と同じです'
  return (
    <span className={`dix-chip ${cls}`} role="img" aria-label={aria}>
      {/* 増えたときだけ緑の ▲。減ったときは矢印も赤も使わず、数字だけを静かに出す（数は変えない） */}
      {rate > 0 ? `▲${rate}% 先週比` : rate < 0 ? `先週比 −${-rate}%` : '先週と同じ'}
    </span>
  )
}

export function DemandIndex() {
  const { data, loading } = useDemandIndex()
  const pulse = usePulse(data?.people ?? null)

  if (loading) {
    return (
      <section className="dix" aria-busy="true" aria-label="需要インデックスを読み込み中">
        <span className="skel skel-line" style={{ width: '30%' }} />
        <span className="skel dix-skel-n" />
        <span className="skel skel-line" style={{ width: '55%' }} />
        <span className="skel dix-skel-spark" />
      </section>
    )
  }
  if (!data) return null

  return (
    <section className="dix" aria-label="需要インデックス">
      <div className="dix-head">
        <span className="dix-label">需要インデックス</span>
        <LiveDot />
      </div>
      {data.people != null ? (
        <>
          <p className="dix-main">
            <b className={`dix-n ${pulse}`}>
              <CountUp value={`${data.people}`} ms={HERO_COUNT_MS} />
            </b>
            <span className="dix-unit">人が探しています（全ジャンル・7日間）</span>
          </p>
          {data.changeRate != null && <Change rate={data.changeRate} />}
        </>
      ) : (
        <p className="dix-main">
          <b className="dix-n dix-n-wait">集計中</b>
          <span className="dix-unit">みんなの「探している」を集めています</span>
        </p>
      )}
      {data.people != null && <Sparkline series={data.series} />}
      {data.topGenres.length > 0 && (
        // 1 行に「、」でつなぐと「ホワイト…」で切れて、何が探されているのかわからなかった（2026-11-20）。
        // 上位 3 つを 1 行ずつ、名前を省かずに人数と並べる
        <Link to="/hot" className="dix-genres">
          <span className="dix-genres-k">
            いま多い探しもの<span aria-hidden="true"> ›</span>
          </span>
          <ol>
            {data.topGenres.map((g) => {
              const { main, sub } = condParts(g.label)
              return (
                <li key={g.label}>
                  <span className="dix-g-l">
                    {main}
                    {sub && ' '}
                    {sub && <span className="dix-g-sub">{sub}</span>}
                  </span>
                  <span className="dix-g-n">{g.peopleLabel}</span>
                </li>
              )
            })}
          </ol>
        </Link>
      )}
    </section>
  )
}
