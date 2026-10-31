// ホーム：新着の商品を 2 列で並べる（GET /api/items）。「もっと見る」で続きを読む。カードからいいね・保存できる。
import { useEffect, useState } from 'react'
import { ItemCard } from '../components/ItemCard'
import { api } from '../lib/api'
import type { ItemSummary, Page } from '../lib/types'

const PAGE_SIZE = 20

function fetchPage(after: string | null): Promise<Page<ItemSummary>> {
  const q = new URLSearchParams({ limit: String(PAGE_SIZE) })
  if (after) q.set('cursor', after)
  return api<Page<ItemSummary>>('GET', `/items?${q}`)
}

export function HomeScreen() {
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
    <main className="screen tabbed">
      <header className="page-head">
        <h1>需要が見えるフリマ</h1>
      </header>

      <section className="stack">
        <h2 className="sec-h">新着</h2>
        {items.length === 0 && !loading && !error && <p className="muted">まだ商品がありません。</p>}
        <div className="grid">
          {items.map((it) => (
            <ItemCard
              key={it.id}
              id={it.id}
              title={it.title}
              price={it.price}
              thumbnailUrl={it.thumbnailUrl}
              hasVideo={it.hasVideo}
              status={it.status}
              reactions={{ source: 'search', likeCount: it.likeCount, likedByMe: it.likedByMe, savedByMe: it.savedByMe }}
            />
          ))}
        </div>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {loading && <p className="muted center-text">読み込み中…</p>}
        {!loading && cursor && (
          <button type="button" className="btn secondary block" onClick={() => void more()}>
            もっと見る
          </button>
        )}
      </section>
    </main>
  )
}
