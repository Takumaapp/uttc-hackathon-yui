// マイページの「いいねした商品」「保存した商品」（GET /api/users/me/likes・/users/me/saved-items）。
// 保存は自分だけに見える（出品者にも数は見えない）。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import type { ItemSummary, Page } from '../lib/types'
import { ItemCard } from './ItemCard'

type Tab = 'likes' | 'saved'
const paths: Record<Tab, string> = { likes: '/users/me/likes', saved: '/users/me/saved-items' }

export function MyReactedItems() {
  const [tab, setTab] = useState<Tab>('likes')
  const [items, setItems] = useState<ItemSummary[] | null>(null)
  const [cursor, setCursor] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    api<Page<ItemSummary>>('GET', `${paths[tab]}?limit=20`).then(
      (page) => {
        if (!alive) return
        setItems(page.items)
        setCursor(page.nextCursor)
        setError(null)
      },
      (err: unknown) => alive && setError(err instanceof Error ? err.message : '読み込めませんでした。'),
    )
    return () => {
      alive = false
    }
  }, [tab])

  async function more() {
    if (!cursor) return
    try {
      const page = await api<Page<ItemSummary>>('GET', `${paths[tab]}?limit=20&cursor=${encodeURIComponent(cursor)}`)
      setItems((prev) => [...(prev ?? []), ...page.items])
      setCursor(page.nextCursor)
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    }
  }

  return (
    <section className="stack">
      <h2 className="sec-h">いいね・保存した商品</h2>
      <div className="tabs two" role="tablist" aria-label="いいね・保存した商品">
        {(
          [
            ['likes', 'いいねした商品'],
            ['saved', '保存した商品'],
          ] as const
        ).map(([value, label]) => (
          <button
            key={value}
            type="button"
            role="tab"
            aria-selected={tab === value}
            onClick={() => {
              if (tab === value) return
              setItems(null)
              setTab(value)
            }}
          >
            {label}
          </button>
        ))}
      </div>
      {tab === 'saved' && <p className="note">保存は自分だけに見えます。出品者にも数は伝わりません。</p>}
      {error && <p className="error">{error}</p>}
      {items === null && !error && <p className="muted">読み込み中…</p>}
      {items?.length === 0 && (
        <p className="muted">{tab === 'likes' ? 'まだいいねした商品はありません。' : 'まだ保存した商品はありません。'}</p>
      )}
      <div className="grid">
        {items?.map((it) => (
          <ItemCard key={`${tab}-${it.id}`} id={it.id} title={it.title} price={it.price} thumbnailUrl={it.thumbnailUrl} hasVideo={it.hasVideo} status={it.status} discountPercent={it.referenceDiscountPercent} />
        ))}
      </div>
      {cursor && (
        <button type="button" className="btn secondary block" onClick={() => void more()}>
          もっと見る
        </button>
      )}
    </section>
  )
}
