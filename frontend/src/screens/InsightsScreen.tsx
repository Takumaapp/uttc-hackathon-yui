// 出品の分析（一覧。/mypage/insights。GET /api/users/me/insights）：
// 直近 7 日の閲覧・いいね・保存・探している人の合計（その前の 7 日との比べつき）と、出品中の商品ごとのカード
// （14 日の閲覧の小さな折れ線・探している人・ひとことアドバイス）。誰が見たかは出ない（数だけ）。
import { useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { CountUp } from '../components/CountUp'
import { EmptyState } from '../components/EmptyState'
import { SparkleIcon } from '../components/Icons'
import { LiveDot } from '../components/LiveDot'
import { DemandTag } from '../components/DemandTag'
import { Sparkline } from '../components/InsightCharts'
import { PageHeader } from '../components/PageHeader'
import { api } from '../lib/api'
import { changeView, seekerTrendView, withLiveSeekers, type ChangeView } from '../lib/insights'
import { yen } from '../lib/labels'
import { useLiveSeller } from '../lib/live'
import { usePulse } from '../lib/usePulse'
import type { InsightChange, InsightSeekers, InsightsOverview } from '../lib/types'

function ChangeBadge({ v }: { v: ChangeView }) {
  return (
    <span className={`ins-chg ${v.cls}`} aria-label={v.aria}>
      {v.text}
    </span>
  )
}

function Tile({ label, value, change, pulse = '', live = false }: { label: string; value: ReactNode; change: ChangeView | null; pulse?: string; live?: boolean }) {
  return (
    <div className="ins-tile">
      <span className="ins-tile-l">
        {label}
        {live && <LiveDot />}
      </span>
      <b className={`ins-tile-n ${pulse}`.trim()}>{value}</b>
      {change && <ChangeBadge v={change} />}
    </div>
  )
}

export function CountTile({ label, c }: { label: string; c: InsightChange }) {
  return <Tile label={label} value={c.current.toLocaleString('ja-JP')} change={changeView(c)} />
}

export function SeekerTile({ s, label = '探している人', live = false }: { s: InsightSeekers; label?: string; live?: boolean }) {
  const value = s.label ?? '0人'
  const pulse = usePulse(value) // ライブで人数が変わったときだけ光る
  // まだ 0 人のときは「ライブ」の印を出さない（何も動いていないのに「ライブ」と出ていた）
  return <Tile label={label} value={<CountUp value={value} mount={false} />} change={seekerTrendView(s)} pulse={pulse} live={live && s.label != null} />
}

export function InsightsScreen() {
  const [data, setData] = useState<InsightsOverview | null>(null)
  const [error, setError] = useState<string | null>(null)
  const { data: liveData, live } = useLiveSeller() // 探している人をライブで受ける（つながらなければ REST の値のまま）

  useEffect(() => {
    let alive = true
    api<InsightsOverview>('GET', '/users/me/insights').then(
      (d) => alive && setData(d),
      (e: unknown) => alive && setError(e instanceof Error ? e.message : '読み込めませんでした。'),
    )
    return () => {
      alive = false
    }
  }, [])

  return (
    <main className="screen tabbed">
      <PageHeader title="出品の分析" back />
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!data && !error && <p className="muted">読み込み中…</p>}
      {data && (
        <>
          <section className="stack-s">
            <h2 className="sec-h">直近7日</h2>
            <p className="muted small">出品中の商品の合計です。▲▼はその前の7日との比べ。見た人・いいねした人の名前は出ません。</p>
            <div className="ins-tiles">
              <CountTile label="見られた" c={data.totals.views} />
              <CountTile label="いいね" c={data.totals.likes} />
              <CountTile label="保存" c={data.totals.saves} />
              <SeekerTile s={withLiveSeekers(data.totals.seekers, liveData?.seekers)} label="探している人（のべ）" live={live} />
            </div>
          </section>

          <section className="stack-s">
            <h2 className="sec-h">出品中の商品</h2>
            {data.items.length === 0 && (
              <EmptyState
                icon={<SparkleIcon size={28} />}
                title="出品中の商品がまだありません"
                text="出品すると、見られた数や探している人の数が、ここに出ます。"
                actionTo="/sell"
                actionLabel="出品して需要を見る"
              />
            )}
            {data.items.map((it) => (
              <Link key={it.id} to={`/mypage/insights/${it.id}`} className="ins-card">
                <span className="ins-card-ph">{it.thumbnailUrl ? <img src={it.thumbnailUrl} alt="" /> : null}</span>
                <span className="ins-card-main">
                  <span className="ins-card-t">{it.title}</span>
                  <span className="ins-card-p">{yen(it.price)}</span>
                </span>
                <span className="ins-card-spark">
                  <Sparkline values={it.viewsDaily} label={`14日間の閲覧の推移。直近7日で${it.views7}回`} />
                  <span className="ins-card-cap">14日の閲覧 ・ 直近7日 {it.views7}回</span>
                </span>
                <span className="ins-card-foot">
                  <DemandTag showFew label={withLiveSeekers(it.seekers, liveData?.items[it.id]).label} />
                  <span className={`ins-advice-chip ${it.advice.level}`}>{it.advice.text}</span>
                </span>
              </Link>
            ))}
          </section>
        </>
      )}
    </main>
  )
}
