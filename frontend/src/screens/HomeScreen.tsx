// ホーム：上の切りかえで「写真で探す」（新着の商品を 2 列で並べる。GET /api/items）と
// 「動画で探す」（出品動画を 1 本ずつ縦に流す。components/VideoFeed）を選べる。選んだほうはこのブラウザに覚えておく。
// 写真のホームには、需要から作る「ピックアップ」の行（components/HomePickups。ZOZOTOWN のような横スクロールの棚）が入る。
// 見出しの右（動画のときは左上）にお知らせのベル（components/NotificationBell）。
import { lazy, Suspense, useEffect, useState, type ReactNode } from 'react'
import { DemandIndex } from '../components/DemandIndex'
import { HomePickups } from '../components/HomePickups'
import { HotCarousel } from '../components/HotCarousel'
import { DemandHighlightCard, FromMySearches, SeekingTop3 } from '../components/HomeDemand'
import { ItemCard } from '../components/ItemCard'
import { Wordmark } from '../components/Logo'
import { NotificationBell } from '../components/NotificationBell'
import { LazyFallback } from '../components/LazyFallback'
import { SkeletonGrid } from '../components/Skeleton'
import { api } from '../lib/api'
import type { ItemSummary, Page } from '../lib/types'

// 動画で探す（縦に流す画面）は、選んだときに読み込む。写真のホームの最初の表示を軽くするため
const VideoFeed = lazy(() => import('../components/VideoFeed').then((m) => ({ default: m.VideoFeed })))

const PAGE_SIZE = 20

type HomeMode = 'photo' | 'video'
const MODE_KEY = 'home-mode'

// localStorage は使えないことがある（プライベートモードなど）ので、読み書きは失敗しても気にしない
function loadMode(): HomeMode {
  try {
    return localStorage.getItem(MODE_KEY) === 'video' ? 'video' : 'photo'
  } catch {
    return 'photo'
  }
}

function saveMode(mode: HomeMode) {
  try {
    localStorage.setItem(MODE_KEY, mode)
  } catch {
    // 覚えられなくても、切りかえはそのまま使える
  }
}

function fetchPage(after: string | null): Promise<Page<ItemSummary>> {
  const q = new URLSearchParams({ limit: String(PAGE_SIZE) })
  if (after) q.set('cursor', after)
  return api<Page<ItemSummary>>('GET', `/items?${q}`)
}

export function HomeScreen() {
  const [mode, setMode] = useState<HomeMode>(loadMode)
  const change = (m: HomeMode) => {
    setMode(m)
    saveMode(m)
  }
  const toggle = <ModeToggle mode={mode} onChange={change} />
  if (mode === 'video') {
    return (
      <Suspense fallback={<LazyFallback />}>
        <VideoFeed top={toggle} left={<NotificationBell variant="video" />} banner={<HotCarousel variant="overlay" />} />
      </Suspense>
    )
  }
  return <PhotoHome toggle={toggle} />
}

function ModeToggle({ mode, onChange }: { mode: HomeMode; onChange: (m: HomeMode) => void }) {
  return (
    <div className="hseg" role="group" aria-label="ホームの表示">
      <button type="button" aria-pressed={mode === 'photo'} onClick={() => onChange('photo')}>
        写真で探す
      </button>
      <button type="button" aria-pressed={mode === 'video'} onClick={() => onChange('video')}>
        動画で探す
      </button>
    </div>
  )
}

function PhotoHome({ toggle }: { toggle: ReactNode }) {
  const [items, setItems] = useState<ItemSummary[]>([])
  const [cursor, setCursor] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  // 最初の 1 ページ
  useEffect(() => {
    let alive = true
    fetchPage(null)
      .then(
        (page) => {
          if (!alive) return
          setItems(page.items)
          setCursor(page.nextCursor)
        },
        (err: unknown) => {
          if (alive) setError(err instanceof Error ? err.message : '読み込めませんでした。')
        },
      )
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [])

  // 「もっと見る」：前のページの nextCursor の続きを読む
  async function more() {
    if (!cursor) return
    setLoading(true)
    setError(null)
    try {
      const page = await fetchPage(cursor)
      setItems((prev) => [...prev, ...page.items])
      setCursor(page.nextCursor)
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    } finally {
      setLoading(false)
    }
  }

  return (
    <main className="screen tabbed home">
      <header className="page-head">
        <div className="head-row">
          <h1>
            <Wordmark size={34} />
          </h1>
          <NotificationBell />
        </div>
        {toggle}
      </header>

      <DemandIndex />
      <HotCarousel />
      <DemandHighlightCard />
      <SeekingTop3 />
      <HomePickups />
      <FromMySearches />

      <section className="stack-s">
        <h2 className="sec-h">新着</h2>
        {items.length === 0 && !loading && !error && (
          <div className="empty-state">
            <p className="empty-t">まだ商品がありません。</p>
          </div>
        )}
        {items.length === 0 && loading && <SkeletonGrid />}
        <div className="grid">
          {items.map((it, i) => (
            <ItemCard
              key={it.id}
              priority={i < 2}
              id={it.id}
              title={it.title}
              price={it.price}
              thumbnailUrl={it.thumbnailUrl}
              hasVideo={it.hasVideo}
              status={it.status}
              demandLabel={it.demandPeopleLabel}
              discountPercent={it.referenceDiscountPercent}
              reactions={{ source: 'search', likeCount: it.likeCount, likedByMe: it.likedByMe, savedByMe: it.savedByMe }}
            />
          ))}
        </div>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {loading && items.length > 0 && <p className="muted center-text">読み込み中…</p>}
        {!loading && cursor && (
          <button type="button" className="btn secondary block" onClick={() => void more()}>
            もっと見る
          </button>
        )}
      </section>
    </main>
  )
}
