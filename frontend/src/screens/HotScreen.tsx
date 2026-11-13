// ホット：近日ホットなジャンルのランキング（GET /api/demand/rankings）と、
// 「あなたが持っていそうな物」（GET /api/users/me/likely-items）。
// 「人気」「急上昇」の切り替えと「あなたに合うものだけ」は URL のクエリに入れる（戻ったときに同じ表示になる）。
// 上の切り替えで「需要マップ」（出品者向け。components/DemandMap.tsx）にもできる（?view=map&dim=height&mg=mens）。
// 3 つめの「探してます」は、買いたい人の投稿の一覧（components/WantedView.tsx。?view=wanted&wcat=jacket）。
import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { CondText } from '../components/CondText'
import { CountUp } from '../components/CountUp'
import { DemandMap, type MapGender } from '../components/DemandMap'
import { DemandTag } from '../components/DemandTag'
import { FlameIcon } from '../components/Icons'
import { PageHeader } from '../components/PageHeader'
import { SkeletonCards, SkeletonRows } from '../components/Skeleton'
import { WantedView } from '../components/WantedView'
import { api } from '../lib/api'
import { genreQuery, growthText, materialLine, rankMove, sellPath } from '../lib/demand'
import { agoLabel, yen } from '../lib/labels'
import type { DemandGenre, LikelyItemsResponse, RankingsResponse } from '../lib/types'

/** ランキング 1 行の高さ（px）。スケルトンをこれに合わせる（CLS 対策） */
const RANK_ROW_H = 104

export function HotScreen() {
  const [sp, setSp] = useSearchParams()
  const { state } = useAuth()
  const v = sp.get('view')
  const view = v === 'map' || v === 'wanted' ? v : 'ranking'
  const dim = sp.get('dim') === 'height' ? 'height' : 'color'
  // 需要マップの「メンズ／レディース／すべて」：選んでいなければ、よく着る服（プロフィール）に合わせる
  const myGender = 'me' in state ? state.me.gender : null
  const preferred: MapGender = myGender === 'male' ? 'mens' : myGender === 'female' ? 'womens' : 'all'
  const mg = sp.get('mg')
  const gender: MapGender = mg === 'mens' || mg === 'womens' || mg === 'all' ? mg : preferred

  function setView(patch: { view?: 'ranking' | 'map' | 'wanted'; dim?: string; gender?: MapGender }) {
    const q = new URLSearchParams(sp)
    if (patch.view === 'map' || patch.view === 'wanted') q.set('view', patch.view)
    else if (patch.view === 'ranking') q.delete('view')
    if (patch.dim === 'height') q.set('dim', 'height')
    else if (patch.dim === 'color') q.delete('dim')
    if (patch.gender) q.set('mg', patch.gender)
    setSp(q, { replace: true })
  }

  return (
    <main className="screen tabbed">
      <PageHeader title="ホット" />
      <div className="seg" role="group" aria-label="ホットの表示">
        <button type="button" className="seg-btn" aria-pressed={view === 'ranking'} onClick={() => setView({ view: 'ranking' })}>
          ランキング
        </button>
        <button type="button" className="seg-btn" aria-pressed={view === 'map'} onClick={() => setView({ view: 'map' })}>
          需要マップ
        </button>
        <button type="button" className="seg-btn" aria-pressed={view === 'wanted'} onClick={() => setView({ view: 'wanted' })}>
          探してます
        </button>
      </div>
      {view === 'map' && <DemandMap dim={dim} gender={gender} onChange={(p) => setView(p)} />}
      {view === 'wanted' && <WantedView />}
      {view === 'ranking' && <RankingView />}
    </main>
  )
}

function RankingView() {
  const [sp, setSp] = useSearchParams()
  const sort = sp.get('sort') === 'growth' ? 'growth' : 'people'
  const forMe = sp.get('forMe') === 'true'
  // 読んだ結果は「どの表示の結果か（key）」と一緒に持つ。切り替えたら、新しい結果が届くまで読み込み中にする
  const key = `${sort}|${forMe}`
  const [res, setRes] = useState<{ key: string; data?: RankingsResponse; error?: string } | null>(null)
  const data = res?.key === key ? (res.data ?? null) : null
  const error = res?.key === key ? (res.error ?? null) : null

  useEffect(() => {
    let alive = true
    const q = new URLSearchParams({ limit: '30', sort })
    if (forMe) q.set('forMe', 'true')
    const k = `${sort}|${forMe}`
    api<RankingsResponse>('GET', `/demand/rankings?${q}`).then(
      (r) => alive && setRes({ key: k, data: r }),
      (err: unknown) => alive && setRes({ key: k, error: err instanceof Error ? err.message : '読み込めませんでした。' }),
    )
    return () => {
      alive = false
    }
  }, [sort, forMe])

  function update(patch: { sort?: string; forMe?: boolean }) {
    const q = new URLSearchParams(sp)
    if (patch.sort !== undefined) {
      if (patch.sort === 'growth') q.set('sort', 'growth')
      else q.delete('sort')
    }
    if (patch.forMe !== undefined) {
      if (patch.forMe) q.set('forMe', 'true')
      else q.delete('forMe')
    }
    setSp(q, { replace: true })
  }

  return (
    <>
      <LikelySection />

      <section className="stack">
        <div className="sec-row">
          <h2 className="sec-h">近日ホットなジャンル</h2>
          {data?.snapshotAt && <span className="note">{agoLabel(data.snapshotAt)}</span>}
        </div>
        <div className="seg" role="group" aria-label="ランキングの種類">
          <button type="button" className="seg-btn" aria-pressed={sort === 'people'} onClick={() => update({ sort: 'people' })}>
            人気
          </button>
          <button type="button" className="seg-btn" aria-pressed={sort === 'growth'} onClick={() => update({ sort: 'growth' })}>
            急上昇
          </button>
        </div>
        <label className="switch">
          <input type="checkbox" role="switch" checked={forMe} onChange={(e) => update({ forMe: e.target.checked })} />
          <span className="switch-track" aria-hidden="true" />
          あなたに合うものだけ
        </label>
        <p className="note">
          {sort === 'growth'
            ? '前の週より探している人が増えた順です（3人以上のジャンルだけ）。'
            : '探している人が多い順です。'}
        </p>

        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {/* 読み込み中の箱は本物の 1 行（約 104px）と同じ高さ：出てきたときに下が動かない */}
        {!data && !error && <SkeletonRows count={5} rowHeight={RANK_ROW_H} />}
        {data && data.items.length === 0 && (
          <div className="empty-state">
            <span className="empty-ic" aria-hidden="true">
              <FlameIcon size={28} />
            </span>
            <p className="empty-t">{forMe ? 'いまは、あなたに合うジャンルがランキングにありません。' : 'まだランキングがありません。'}</p>
          </div>
        )}
        {data && data.items.length > 0 && (
          <ol className="rank-list">
            {data.items.map((g) => (
              <li key={g.label}>
                <RankRow genre={g} growthMode={sort === 'growth'} />
              </li>
            ))}
          </ol>
        )}
        <p className="note">
          人数は同じ条件を探した人の数です（同じ人の繰り返し検索は1人）。3人未満は「少数」と表示し、くわしい数字は出しません。
        </p>
      </section>
    </>
  )
}

function RankRow({ genre: g, growthMode }: { genre: DemandGenre; growthMode: boolean }) {
  const no = growthMode && g.growthRank ? g.growthRank : g.rank
  const move = rankMove(g)
  const growth = growthText(g)
  const mat = materialLine(g)
  return (
    <Link to={`/hot/genre?${genreQuery(g)}`} state={{ genre: g }} className={`rank-row${g.matchesMe ? ' mine' : ''}`}>
      <span className={`rank-no${no <= 3 ? ' top' : ''}`}>
        <span>
          {no}
          <small>位</small>
        </span>
        {!growthMode && move && (
          <span className={`rank-move ${move.cls}`} aria-label={move.aria}>
            {move.text}
          </span>
        )}
      </span>
      <span className="rank-body">
        <span className="rank-label">
          <CondText text={g.label} />
          {g.matchesMe && <span className="you-chip">あなたに合う</span>}
        </span>
        {/* 需要の見た目はホームと同じ丸い札にそろえる（オーナー決定 2026-11-01） */}
        <DemandTag showFew label={g.peopleLabel} hint="過去30日にこの条件を探している人の数（名前は出ません）" />
        <span className="rank-meta">
          予算の中心{' '}
          {g.budgetCenter != null ? yen(g.budgetCenter) : '—'}
          {growthMode && <> ・ 人気{g.rank}位</>}
        </span>
        {mat && <span className="rank-mat">{mat}</span>}
      </span>
      {growth && (
        <span className={`trend ${growth.cls}`} aria-label={growth.aria}>
          {growth.text}
        </span>
      )}
    </Link>
  )
}

/** あなたが持っていそうな物：身長・よく着る服が同じ人に人気のジャンル（上位 2 件を出す） */
function LikelySection() {
  const [data, setData] = useState<LikelyItemsResponse | null>(null)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let alive = true
    api<LikelyItemsResponse>('GET', '/users/me/likely-items').then(
      (r) => alive && setData(r),
      () => alive && setFailed(true),
    )
    return () => {
      alive = false
    }
  }, [])
  if (failed) return null

  return (
    <section className="stack-s">
      <h2 className="sec-h">あなたが持っていそうな物</h2>
      {/* 先に「持っていそうな物」のカード 2 枚ぶんの高さを取っておく（届いてから下のランキングが押し下げられない） */}
      {!data && <SkeletonCards count={2} />}
      {data?.reason === 'HEIGHT_NOT_SET' && (
        <div className="act-card">
          <p>身長を登録すると、あなたと同じ体型の人に人気のジャンルが出ます。</p>
        </div>
      )}
      {data && !data.reason && data.items.length === 0 && (
        <div className="act-card">
          <p>いまは、あなたの身長・よく着る服に合う需要が少なめです。ランキングが変わったらお知らせします。</p>
        </div>
      )}
      {data?.items.slice(0, 2).map(({ genre: g, message }) => (
        <article key={g.label} className="mine-card">
          <div className="mine-top">
            <span className="rank-badge">人気{g.rank}位</span>
            {growthText(g) && <span className={`trend ${growthText(g)!.cls}`}>{growthText(g)!.text}</span>}
          </div>
          <h3 className="mine-label"><CondText text={g.label} /></h3>
          <p className="note">{message}</p>
          <div className="mine-stats">
            <div>
              <span className="demand-n">
                <CountUp value={g.peopleLabel} />
              </span>
              <span className="lbl-s">探している人</span>
            </div>
            <div>
              <span className="stat-n">{g.budgetCenter != null ? yen(g.budgetCenter) : '—'}</span>
              <span className="lbl-s">予算の中心</span>
            </div>
          </div>
          <div className="btn-row">
            <Link to={sellPath(g)} className="btn primary grow">
              この条件で出品する
            </Link>
            <Link to={`/hot/genre?${genreQuery(g)}`} state={{ genre: g }} className="btn secondary">
              くわしく
            </Link>
          </div>
        </article>
      ))}
    </section>
  )
}
