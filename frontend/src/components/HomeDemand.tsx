// ホームの需要まわり（需要の見える化。2026-11-01）：
//   - あなた向けの需要（GET /api/users/me/demand-highlight）：「持っていませんか？売りませんか？」と出品に誘う。
//     3 人以上のジャンルがなければ出さない
//   - いま探されているもの（GET /api/demand/rankings の上位 3 件。先週からの伸び ↑）
//   - あなたの検索から生まれた新着（GET /api/feed/from-my-searches）
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { genreQuery, growthText, sellPath } from '../lib/demand'
import { yen } from '../lib/labels'
import type { DemandGenre, DemandHighlight, ItemSummary, Page, RankingsResponse } from '../lib/types'
import { CondText } from './CondText'
import { CountUp } from './CountUp'
import { DemandTag } from './DemandTag'
import { FlameIcon } from './Icons'
import { ItemCard } from './ItemCard'

/** 読み込んで、失敗したら null のまま（ホームの需要は出せなくても新着は見られるので、エラーは出さない） */
function useLoad<T>(path: string): T | null {
  const [data, setData] = useState<T | null>(null)
  useEffect(() => {
    let alive = true
    api<T>('GET', path).then(
      (r) => alive && setData(r),
      () => {},
    )
    return () => {
      alive = false
    }
  }, [path])
  return data
}

const reasonText: Record<string, string> = {
  history: 'あなたの出品・購入に近いジャンル',
  body: 'あなたの身長・よく着る服に合うジャンル',
  top: 'いちばん多く探されているジャンル',
}

export function DemandHighlightCard() {
  const data = useLoad<DemandHighlight>('/users/me/demand-highlight')
  const g = data?.genre
  if (!g || g.peopleCount == null) return null // 3 人未満しかなければカードを出さない
  // 「持っていませんか？→ 探している人がいる → 使わないなら売りませんか？」の順で、出品に誘う
  return (
    <section className="demand-hl" aria-label="あなたのクローゼットに眠っていませんか">
      <span className="eyebrow-hot">
        <FlameIcon size={16} />
        あなたのクローゼットに眠っていませんか？
      </span>
      <p className="demand-hl-ask">
        <span>『<Phrase text={phraseOf(data.message, g)} />』、<span className="nowrap">持っていませんか？</span></span>
      </p>
      <p className="demand-hl-main">
        いま{' '}
        <b className="demand-n">
          <CountUp value={`${g.peopleCount}人`} />
        </b>
        が探しています
      </p>
      <p className="demand-hl-push">
        最近着ていない・使っていないなら、断捨離ついでに売ってみませんか？
        {g.budgetCenter != null && (
          <>
            {' '}
            <b>{yen(g.budgetCenter)}</b>くらいなら買いたい人が多いです。
          </>
        )}
      </p>
      <div className="btn-row">
        <Link to={sellPath(g)} className="btn primary grow">
          売ってみる
        </Link>
        <Link to={`/hot/genre?${genreQuery(g)}`} state={{ genre: g }} className="btn ghost">
          探している人を見る
        </Link>
      </div>
      <p className="note">
        {data.reason ? `${reasonText[data.reason]} ・ ` : ''}ホット{g.rank}位
      </p>
    </section>
  )
}

/**
 * 条件の言い回し（「ブラックのジャケット 170cm前後・メンズ」）を、言葉の途中で折り返さないように出す。
 * 空白で区切った 1 かたまり（「170cm前後・メンズ」）を nowrap にして、折り返せるのは空白のところだけにする
 * （「メ／ンズ」で切れていた）。「／」でつないだ名前（ラベルのとき）は CondText に任せる。
 */
function Phrase({ text }: { text: string }) {
  if (text.includes('／')) return <CondText text={text} />
  const parts = text.split(/\s+/).filter(Boolean)
  return (
    <>
      {parts.map((p, i) => (
        <span key={i}>
          <span className="cond-seg">{p}</span>
          {i < parts.length - 1 ? ' ' : null}
        </span>
      ))}
    </>
  )
}

/** サーバーの文「12人が『…』を探しています」から『』の中を取り出す（なければ見出し） */
function phraseOf(message: string | undefined, g: DemandGenre): string {
  const m = message?.match(/『(.+)』/)
  return m ? m[1] : g.label
}

export function SeekingTop3() {
  const data = useLoad<RankingsResponse>('/demand/rankings?limit=3&growthBase=7d')
  if (!data || data.items.length === 0) return null
  return (
    <section className="stack-s">
      <div className="sec-row">
        <h2 className="sec-h">いま探されているもの</h2>
        <Link to="/hot" className="sec-link">
          ホットを見る
        </Link>
      </div>
      <ol className="seek-list">
        {data.items.map((g) => {
          const a = growthText(g) // ホット・ホームで同じ形（+216% / 横ばい / NEW）
          return (
            <li key={g.label}>
              <Link to={`/hot/genre?${genreQuery(g)}`} state={{ genre: g }} className="seek-row">
                <span className="rank-n">{g.rank}</span>
                <span className="seek-body">
                  <span className="seek-label"><CondText text={g.label} /></span>
                  <DemandTag showFew label={g.peopleLabel} hint="過去30日にこの条件を探している人の数（名前は出ません）" countUp />
                </span>
                {a && (
                  <span
                    className={`trend ${a.cls}`}
                    aria-label={`先週から：${a.aria}`}
                    title="先週（7日前の集計）からの増え方"
                  >
                    {a.text}
                  </span>
                )}
              </Link>
            </li>
          )
        })}
      </ol>
    </section>
  )
}

export function FromMySearches() {
  const data = useLoad<Page<ItemSummary>>('/feed/from-my-searches')
  if (!data || data.items.length === 0) return null
  return (
    <section className="stack-s">
      <div className="sec-h-wrap">
        <h2 className="sec-h">あなたの検索から生まれた新着</h2>
        <p className="sec-sub">探した条件に合う商品が、あとから出品されました。</p>
      </div>
      <div className="hscroll">
        {data.items.map((it) => (
          <ItemCard
            key={it.id}
            id={it.id}
            title={it.title}
            price={it.price}
            thumbnailUrl={it.thumbnailUrl}
            hasVideo={it.hasVideo}
            status={it.status}
            demandLabel={it.demandPeopleLabel}
            discountPercent={it.referenceDiscountPercent}
          />
        ))}
      </div>
    </section>
  )
}
