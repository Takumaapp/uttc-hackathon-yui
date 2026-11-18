// ホームの一番上の「いまホット」：色つきのカードが、左へ自動で流れる（ZOZOTOWN のクーポンの帯のように）。
// 中身は GET /api/demand/rankings（先週より伸びたものを先に、足りなければ人気順で足す）。ゲストも読める（optionalAuth）。
// 3 人未満の「少数」のジャンルは出さない（誰かを特定させない k = 3。docs/requirements.md）。
// 動き：3.5 秒ごとに 1 枚ずつ左へ（最後まで行ったら最初へ戻る）。指で触っている間・タブが隠れている間・
// 触ったあとの数秒は止める。「視差効果を減らす」の人には自動では動かさない（指で横にスワイプはできる）。
// 横のタップでも切り替えられる：左右の端の ‹ › ボタン、端に少し見えているカードを押すとそのカードへ。
import { useCallback, useEffect, useRef, useState, type UIEvent } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { genreQuery, growthText } from '../lib/demand'
import { yen } from '../lib/labels'
import type { DemandGenre, RankingsResponse } from '../lib/types'
import { condParts } from '../lib/cond'
import { CondText } from './CondText'
import { FlameIcon } from './Icons'

const MAX_CARDS = 8
const MIN_GROWTH_CARDS = 3 // 伸びたものがこれより少なければ、人気順で足す
const ADVANCE_MS = 3500
const RESUME_MS = 6000 // 触ったあと、自動で動くのを再開するまで

/** 少数（3 人未満）は出さない。人数が分からないものも出さない */
function visible(g: DemandGenre): boolean {
  return g.peopleCount != null && g.peopleLabel !== '少数'
}

async function loadHot(): Promise<DemandGenre[]> {
  const g = await api<RankingsResponse>('GET', '/demand/rankings?limit=10&sort=growth')
  const rising = g.items.filter((x) => {
    const t = growthText(x)
    return visible(x) && (t?.cls === 'up' || t?.cls === 'new')
  })
  if (rising.length >= MIN_GROWTH_CARDS) return rising.slice(0, MAX_CARDS)
  const p = await api<RankingsResponse>('GET', '/demand/rankings?limit=10&sort=people')
  const seen = new Set(rising.map((x) => x.label))
  const rest = p.items.filter((x) => visible(x) && !seen.has(x.label))
  return [...rising, ...rest].slice(0, MAX_CARDS)
}

function useReducedMotion(): boolean {
  const [reduced, setReduced] = useState(() => window.matchMedia('(prefers-reduced-motion: reduce)').matches)
  useEffect(() => {
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
    const on = () => setReduced(mq.matches)
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [])
  return reduced
}

export function HotCarousel({ variant = 'page' }: { variant?: 'page' | 'overlay' }) {
  // 読み込み中は null、失敗・0 件は [] （何も出さない）
  const [genres, setGenres] = useState<DemandGenre[] | null>(null)
  useEffect(() => {
    let alive = true
    loadHot().then(
      (r) => alive && setGenres(r),
      () => alive && setGenres([]),
    )
    return () => {
      alive = false
    }
  }, [])

  if (genres === null) {
    return (
      <div className={`hotc ${variant}`} aria-busy="true">
        <span className="visually-hidden">読み込み中…</span>
        <div className="hotc-track" aria-hidden="true">
          <span className="hotc-card skel" />
          <span className="hotc-card skel" />
        </div>
      </div>
    )
  }
  if (genres.length === 0) return null
  return <HotTrack genres={genres} variant={variant} />
}

function cardText(g: DemandGenre) {
  const t = growthText(g)
  // 見出しは条件の名前だけ（長い文にすると 3 行になって「す！」だけ残るため）。「いま探されている人」は下の行に出す
  const title = g.label
  const growth = !t ? null : t.cls === 'new' ? '新しく出てきました' : t.cls === 'up' ? `先週より${t.text}` : null
  return { title, growth }
}

function HotTrack({ genres, variant }: { genres: DemandGenre[]; variant: 'page' | 'overlay' }) {
  const ref = useRef<HTMLDivElement>(null)
  const [index, setIndex] = useState(0)
  const [paused, setPaused] = useState(false) // 「とめる」ボタン
  const reduced = useReducedMotion()
  const holdUntil = useRef(0) // この時刻まで自動では動かさない
  const touching = useRef(false)
  const indexRef = useRef(0)

  const hold = useCallback(() => {
    holdUntil.current = Date.now() + RESUME_MS
  }, [])

  // i 番目のカードを、トラックの左端（スナップの位置）へ
  const goTo = useCallback((i: number) => {
    const el = ref.current
    const card = el?.children[i] as HTMLElement | undefined
    if (!el || !card) return
    el.scrollTo({ left: card.offsetLeft - el.offsetLeft - parseFloat(getComputedStyle(el).paddingLeft), behavior: 'smooth' })
  }, [])

  // 3.5 秒ごとに次の 1 枚へ
  useEffect(() => {
    if (reduced || paused || genres.length < 2) return
    const id = window.setInterval(() => {
      if (document.hidden || touching.current || Date.now() < holdUntil.current) return
      goTo((indexRef.current + 1) % genres.length)
    }, ADVANCE_MS)
    return () => window.clearInterval(id)
  }, [reduced, paused, genres.length, goTo])

  // いま左端にあるカード（ドットの印）。スクロールの位置から一番近いものを選ぶ
  function onScroll(e: UIEvent<HTMLDivElement>) {
    const el = e.currentTarget
    let best = 0
    let bestD = Infinity
    for (let i = 0; i < el.children.length; i++) {
      const c = el.children[i] as HTMLElement
      const d = Math.abs(c.offsetLeft - el.offsetLeft - parseFloat(getComputedStyle(el).paddingLeft) - el.scrollLeft)
      if (d < bestD) {
        bestD = d
        best = i
      }
    }
    indexRef.current = best
    setIndex(best)
  }

  // 前・次へ（端まで行ったら反対の端へ）
  function step(d: 1 | -1) {
    hold()
    goTo((indexRef.current + d + genres.length) % genres.length)
  }

  const touch = (on: boolean) => () => {
    touching.current = on
    hold()
  }

  return (
    <section className={`hotc ${variant}`} aria-label="いまホットなもの" aria-roledescription="carousel">
      {variant === 'page' && (
        <div className="sec-row">
          <h2 className="sec-h">いまホット</h2>
          <Link to="/hot" className="sec-link">
            すべて見る
          </Link>
        </div>
      )}
      <div className="hotc-view">
        <div
          className="hotc-track"
          ref={ref}
          onScroll={onScroll}
          onPointerDown={touch(true)}
          onPointerUp={touch(false)}
          onPointerCancel={touch(false)}
          onTouchStart={touch(true)}
          onTouchEnd={touch(false)}
          onTouchCancel={touch(false)}
          onFocus={hold}
          onWheel={hold}
        >
          {genres.map((g, i) => {
            const { title, growth } = cardText(g)
            return (
              <Link
                key={g.label}
                to={`/hot/genre?${genreQuery(g)}`}
                state={{ genre: g }}
                className={`hotc-card c${i % 6}`}
                aria-roledescription="slide"
                onClick={(e) => {
                  // 端に少し見えているカードは、開かずにそのカードへ移る
                  if (i === index) return
                  e.preventDefault()
                  hold()
                  goTo(i)
                }}
              >
                <span className="hotc-title">
                  <FlameIcon size={18} />
                  <span className="hotc-t"><CondText text={title} /></span>
                </span>
                <span className="hotc-meta">
                  <span className="hotc-n">{g.peopleLabel}</span>が探しています
                  {growth && (
                    <>
                      ・<span className="hotc-n">{growth}</span>
                    </>
                  )}
                </span>
                {g.budgetCenter != null && variant === 'page' && (
                  <span className="hotc-sub">予算の中心 {yen(g.budgetCenter)}</span>
                )}
              </Link>
            )
          })}
        </div>
        {genres.length > 1 && (
          <>
            <button type="button" className="hotc-nav prev" aria-label="前のカード" onClick={() => step(-1)}>
              ‹
            </button>
            <button type="button" className="hotc-nav next" aria-label="次のカード" onClick={() => step(1)}>
              ›
            </button>
          </>
        )}
      </div>
      {genres.length > 1 && (
        <div className="hotc-ctl">
          <div className="hotc-dots">
            {genres.map((g, i) => (
              <button
                key={g.label}
                type="button"
                className={i === index ? 'on' : ''}
                aria-label={`${i + 1}枚目を見る`}
                aria-current={i === index}
                onClick={() => {
                  hold()
                  goTo(i)
                }}
              />
            ))}
          </div>
          {!reduced && (
            <button
              type="button"
              className="hotc-pp"
              aria-pressed={paused}
              aria-label="自動で流す（押すと止まる・もう一度で再開）"
              onClick={() => setPaused((p) => !p)}
            >
              {paused ? '▶' : '❚❚'}
            </button>
          )}
        </div>
      )}
    </section>
  )
}

/**
 * 「動画で探す」の上に出す、1 行の小さなチップ（「🔥 ホワイト／スニーカーを探している人 15人」）。
 * 動画に重ねる帯を横に流すと、カードが途中で切れて動画の被写体にも重なったので、いちばん探されている 1 つだけを 1 行で見せる。
 * 条件は色・カテゴリだけに縮める（身長・対象まで入れると 1 行に収まらず、途中で切れる）。3 人未満は出さない（k = 3）。
 */
export function HotChip() {
  const [g, setG] = useState<DemandGenre | null>(null)
  useEffect(() => {
    let alive = true
    loadHot().then(
      (r) => alive && setG(r[0] ?? null),
      () => {},
    )
    return () => {
      alive = false
    }
  }, [])
  if (!g) return null
  const short = condParts(g.label).main
  return (
    <Link to={`/hot/genre?${genreQuery(g)}`} state={{ genre: g }} className="hotchip" aria-label={`いまホット：${g.label}を探している人 ${g.peopleLabel}`}>
      <FlameIcon size={14} />
      <span className="hotchip-t">{short}</span>
      <span className="hotchip-n">を探している人 {g.peopleLabel}</span>
    </Link>
  )
}
