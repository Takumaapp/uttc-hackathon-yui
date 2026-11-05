// 1 つの商品の分析（/mypage/insights/:itemId。GET /api/items/{itemId}/insights。出品者本人だけ）：
// 14 日の閲覧・いいね・保存のグラフ、探している人と増減、価格の比べ（予算の中心・新品の参考価格）、
// 価格の見通し（出品フォームと同じ需要のきまり）、売りどき、ひとことアドバイス（最大 3 つ。きまりで決める。AI は使わない）。
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { FlameIcon } from '../components/Icons'
import { ChartLegend, DailyChart } from '../components/InsightCharts'
import { PageHeader } from '../components/PageHeader'
import { OutlookChart, ReachChart } from '../components/PriceCharts'
import { api, ApiError } from '../lib/api'
import { yen } from '../lib/labels'
import { withLiveSeekers } from '../lib/insights'
import { useLiveSeller } from '../lib/live'
import { usePulse } from '../lib/usePulse'
import { CountUp } from '../components/CountUp'
import { LiveDot } from '../components/LiveDot'
import type { ItemInsights } from '../lib/types'
import { SeekerOfferPanel } from '../components/SeekerOffers'
import { CountTile, SeekerTile } from './InsightsScreen'

type Row = { key: string; label: string; value: number }

/** 価格の横棒：予算の中心・いまの価格・新品の参考価格を、同じ物差しで並べる */
function PriceBars({ p }: { p: ItemInsights['price'] }) {
  const all: { key: string; label: string; value: number | null }[] = [
    { key: 'budget', label: '探している人の予算の中心', value: p.budgetCenter },
    { key: 'price', label: 'いまの価格', value: p.price },
    { key: 'ref', label: '新品の参考価格', value: p.referencePrice },
  ]
  const rows = all.filter((r): r is Row => r.value != null)
  const max = Math.max(...rows.map((r) => r.value))
  const desc = rows.map((r) => `${r.label} ${yen(r.value)}`).join('、')
  return (
    <ul className="ins-bars" aria-label={`価格の比べ。${desc}`}>
      {rows.map((r) => (
        <li key={r.key} className={`ins-bar-row ${r.key}`}>
          <span className="ins-bar-l">{r.label}</span>
          <span className="ins-bar-track" aria-hidden="true">
            <span className="ins-bar-fill" style={{ width: `${Math.max(4, (r.value / max) * 100)}%` }} />
          </span>
          <b className="ins-bar-v">{yen(r.value)}</b>
        </li>
      ))}
    </ul>
  )
}

function priceVerdict(p: ItemInsights['price']): string[] {
  const out: string[] = []
  if (p.vsBudgetPercent != null) {
    const v = p.vsBudgetPercent
    out.push(v === 0 ? '予算の中心と同じ価格です' : v > 0 ? `予算の中心より ${v}% 高めです` : `予算の中心より ${-v}% 安めです`)
  } else {
    out.push('予算の中心は、予算を入れて探した人が3人以上になると出ます')
  }
  if (p.vsReferencePercent != null) out.push(`新品の参考価格の ${p.vsReferencePercent}% です`)
  return out
}

const NO_SEEKERS = { count: null, label: null, previousLabel: null, trend: null } as const

/** 「いま 12人」の数字。ライブで変わったときだけ光って数え上げる */
function HotNumber({ label, live }: { label: string; live: boolean }) {
  const pulse = usePulse(label)
  return (
    <>
      <b className={`hot-n ${pulse}`.trim()}>
        <CountUp value={label} mount={false} />
      </b>
      {live && <LiveDot />}
    </>
  )
}

export function InsightItemScreen() {
  const { itemId = '' } = useParams()
  const [data, setData] = useState<ItemInsights | null>(null)
  const [error, setError] = useState<string | null>(null)
  const { data: liveData, live } = useLiveSeller(data?.status === 'listed') // ライブの人数（つながらなければ REST の値のまま）
  const seekers = withLiveSeekers(data?.seekers ?? NO_SEEKERS, liveData?.items[itemId])

  useEffect(() => {
    let alive = true
    api<ItemInsights>('GET', `/items/${itemId}/insights`).then(
      (d) => alive && setData(d),
      (e: unknown) => {
        if (!alive) return
        setError(
          e instanceof ApiError && e.status === 404
            ? 'この商品の分析は見られません（自分の出品中・売り切れの商品だけ見られます）。'
            : e instanceof Error
              ? e.message
              : '読み込めませんでした。',
        )
      },
    )
    return () => {
      alive = false
    }
  }, [itemId])

  const pi = data?.priceInsight
  return (
    <main className="screen tabbed">
      <PageHeader title="この商品の分析" back />
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!data && !error && <p className="muted">読み込み中…</p>}
      {data && (
        <>
          <Link to={`/items/${data.id}`} className="ins-head">
            <span className="ins-card-ph">{data.thumbnailUrl ? <img src={data.thumbnailUrl} alt="" /> : null}</span>
            <span className="ins-card-main">
              <span className="ins-card-t">{data.title}</span>
              <span className="ins-card-p">
                {yen(data.price.price)}
                {data.status === 'sold' ? '（売り切れ）' : `・出品して${data.listedDays}日`}
              </span>
            </span>
          </Link>

          {data.advice.length > 0 && (
            <section className="stack-s">
              <h2 className="sec-h">アドバイス</h2>
              <ul className="ins-advice">
                {data.advice.map((a) => (
                  <li key={a.code} className={a.level}>
                    {a.text}
                  </li>
                ))}
              </ul>
              <p className="muted small">決まったきまりで選んだ、ひとことです（AIではありません）。</p>
            </section>
          )}

          <section className="stack-s">
            <h2 className="sec-h">直近7日</h2>
            <div className="ins-tiles">
              <CountTile label="見られた" c={data.views} />
              <CountTile label="いいね" c={data.likes} />
              <CountTile label="保存" c={data.saves} />
              <SeekerTile s={seekers} live={live} />
            </div>
          </section>

          <section className="stack-s">
            <h2 className="sec-h">14日の推移</h2>
            <div className="card ins-chart-card">
              <ChartLegend />
              <DailyChart days={data.days} />
              <p className="muted small">日付は日本時間。「見られた」は、同じ人が何度見ても1回です。</p>
            </div>
          </section>

          <section className="stack-s">
            <h2 className="sec-h">探している人</h2>
            <p className="seek-line" aria-live="polite">
              <FlameIcon size={16} />
              <span>
                いま <HotNumber label={seekers.label ?? '0人'} live={live} />
                {data.seekers.previousLabel && <>（1週間前は {data.seekers.previousLabel}）</>}
              </span>
            </p>
            <p className="muted">{data.sellTiming.message}</p>
          </section>
          {(data.status === 'listed' || data.status === 'sold') && <SeekerOfferPanel key={data.id} itemId={data.id} title={data.title} />}

          <section className="stack-s">
            <h2 className="sec-h">価格を比べる</h2>
            <div className="card stack-s">
              <PriceBars p={data.price} />
              <ul className="ins-verdict">
                {priceVerdict(data.price).map((t) => (
                  <li key={t}>{t}</li>
                ))}
              </ul>
            </div>
          </section>

          {pi && (pi.budget.available || pi.outlook.available) && (
            <section className="stack-s">
              <h2 className="sec-h">需要の見通し</h2>
              <div className="card stack-s">
                {pi.budget.available && (
                  <>
                    <p className="ins-sub">予算が届く人（価格ごと）</p>
                    <ReachChart points={pi.budget.points} entered={pi.budget.entered} />
                    {pi.budget.entered && <p className="muted small">縦の線がいまの価格（{pi.budget.entered.label}に届きます）</p>}
                  </>
                )}
                {pi.outlook.available && (
                  <>
                    <p className="ins-sub">日ごとの探している人と次の7日の見通し</p>
                    <OutlookChart days={pi.outlook.days} forecast={pi.outlook.forecast} />
                    {pi.outlook.summary && <p className="muted small">{pi.outlook.summary}</p>}
                  </>
                )}
                {pi.rivals.count > 0 && (
                  <p className="muted small">
                    似た出品中の商品 {pi.rivals.count}件
                    {pi.rivals.priceMedian != null && <>（価格の中央値 {yen(pi.rivals.priceMedian)}）</>}
                  </p>
                )}
              </div>
            </section>
          )}
        </>
      )}
    </main>
  )
}
