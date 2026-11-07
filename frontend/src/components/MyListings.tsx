// マイページ「自分の出品」：すべて / 出品中 / 売り切れ（GET /api/users/me/items）。自分だけに見える数字つき。
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import type { MyItemSummary, Page } from '../lib/types'
import { FlameIcon } from './Icons'
import { ItemCard } from './ItemCard'
import { MyPriceSuggestions } from './MyPriceSuggestions'

// スタンバイのタブは出さない（2026-11-01 決定。取り下げた・前にスタンバイにした商品は「すべて」に「非公開」として並ぶ）
type Tab = 'all' | 'listed' | 'sold'
const tabs: { value: Tab; label: string }[] = [
  { value: 'all', label: 'すべて' },
  { value: 'listed', label: '出品中' },
  { value: 'sold', label: '売り切れ' },
]

function itemsPath(tab: Tab, cursor?: string): string {
  const q = new URLSearchParams()
  if (tab !== 'all') q.set('status', tab)
  if (cursor) q.set('cursor', cursor)
  const s = q.toString()
  return `/users/me/items${s ? `?${s}` : ''}`
}

export function MyListings() {
  const [tab, setTab] = useState<Tab>('listed')
  const [items, setItems] = useState<MyItemSummary[] | null>(null)
  const [cursor, setCursor] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    api<Page<MyItemSummary>>('GET', itemsPath(tab)).then(
      (page) => {
        if (!alive) return
        setItems(page.items)
        setCursor(page.nextCursor)
        setError(null)
      },
      (err: unknown) => {
        if (alive) setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [tab])

  async function more() {
    if (!cursor) return
    try {
      const page = await api<Page<MyItemSummary>>('GET', itemsPath(tab, cursor))
      setItems((prev) => [...(prev ?? []), ...page.items])
      setCursor(page.nextCursor)
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    }
  }

  return (
    <div className="stack">
      <MyPriceSuggestions />
      <div className="sec-row">
        <h2 className="sec-h">自分の出品</h2>
        <Link to="/mypage/insights" className="sec-link">
          出品の分析
        </Link>
      </div>
      <div className="tabs" role="tablist" aria-label="自分の出品">
        {tabs.map((t) => (
          <button
            key={t.value}
            type="button"
            role="tab"
            aria-selected={tab === t.value}
            onClick={() => {
              setItems(null)
              setTab(t.value)
            }}
          >
            {t.label}
          </button>
        ))}
      </div>
      {error && <p className="error">{error}</p>}
      {items === null && !error && <p className="muted">読み込み中…</p>}
      {items?.length === 0 && <p className="muted">まだありません。</p>}
      <div className="grid">
        {items?.map((it) => (
          <div key={it.id} className="my-item">
            <ItemCard
              id={it.id}
              title={it.title}
              price={it.price}
              thumbnailUrl={it.thumbnailUrl}
              hasVideo={it.hasVideo}
              status={it.status}
              showStatus
            />
            <MyItemStats item={it} />
          </div>
        ))}
      </div>
      {cursor && (
        <button type="button" className="btn secondary block" onClick={() => void more()}>
          もっと見る
        </button>
      )}
    </div>
  )
}

/** 自分の出品の数字（出品者本人にだけ見える）。探している人は 3 人未満なら「少数」（サーバーが決める） */
function MyItemStats({ item }: { item: MyItemSummary }) {
  return (
    <p className="my-stats" aria-label="この商品の数字（あなたにだけ見えます）">
      <span className="dem-n">
        <FlameIcon size={13} />
        探している人 <b>{item.demandPeopleLabel ?? '0人'}</b>
      </span>
      <span>
        閲覧 <b>{item.viewCount}</b>
      </span>
      <span>
        いいね <b>{item.likeCount}</b>
      </span>
      <span>
        保存 <b>{item.saveCount}</b>
      </span>
    </p>
  )
}
