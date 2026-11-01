// ホームの需要まわり（需要の見える化。2026-11-01）：
//   - 今週のあなた向けの需要（GET /api/users/me/demand-highlight）：3 人以上のジャンルがなければ出さない
//   - いま探されているもの（GET /api/demand/rankings の上位 3 件。先週からの伸び ↑）
//   - あなたの検索から生まれた新着（GET /api/feed/from-my-searches）
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { genreQuery, growthText, sellPath } from '../lib/demand'
import { yen } from '../lib/labels'
import type { DemandGenre, DemandHighlight, ItemSummary, Page, RankingsResponse } from '../lib/types'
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
  return (
    <section className="demand-hl" aria-label="今週のあなた向けの需要">
      <span className="eyebrow-hot">🔥 今週のあなた向けの需要</span>
      <p className="demand-hl-main">
        <b>{g.peopleCount}人</b>が『{phraseOf(data.message, g)}』を探しています
      </p>
      <p className="note">
        {data.reason ? reasonText[data.reason] : ''}
        {g.budgetCenter != null && <> ・ 予算の中心 {yen(g.budgetCenter)}</>} ・ ホット{g.rank}位
      </p>
      <div className="btn-row">
        <Link to={sellPath(g)} className="btn primary grow">
          出品する
        </Link>
        <Link to={`/hot/genre?${genreQuery(g)}`} state={{ genre: g }} className="btn secondary">
          くわしく
        </Link>
      </div>
    </section>
  )
}

/** サーバーの文「12人が『…』を探しています」から『』の中を取り出す（なければ見出し） */
function phraseOf(message: string | undefined, g: DemandGenre): string {
  const m = message?.match(/『(.+)』/)
  return m ? m[1] : g.label
}

function arrow(g: DemandGenre): { cls: string; text: string; aria: string } | null {
  const t = growthText(g)
  if (!t) return null
  if (t.cls === 'up') return { ...t, text: `↑ ${t.text}` }
  if (t.cls === 'down') return { ...t, text: `↓ ${t.text}` }
  if (t.cls === 'new') return { ...t, text: '↑ NEW' }
  return { ...t, text: `→ ${t.text}` }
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
          const a = arrow(g)
          return (
            <li key={g.label}>
              <Link to={`/hot/genre?${genreQuery(g)}`} state={{ genre: g }} className="seek-row">
                <span className="rank-n">{g.rank}</span>
                <span className="seek-body">
                  <span>{g.label}</span>
                  <span className="note">探している人 {g.peopleLabel}</span>
                </span>
                {a && (
                  <span className={`trend ${a.cls}`} aria-label={`先週から：${a.aria}`}>
                    {a.text}
                  </span>
                )}
              </Link>
            </li>
          )
        })}
      </ol>
      <p className="note">↑ は先週（7日前の集計）からの、探している人の増え方です。</p>
    </section>
  )
}

export function FromMySearches() {
  const data = useLoad<Page<ItemSummary>>('/feed/from-my-searches')
  if (!data || data.items.length === 0) return null
  return (
    <section className="stack-s">
      <h2 className="sec-h">あなたの検索から生まれた新着</h2>
      <p className="note">あなたが探した条件に合う商品が、そのあとに出品されました。</p>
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
          />
        ))}
      </div>
    </section>
  )
}
