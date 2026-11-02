// マイページの「買った服」（GET /api/users/me/purchased-items）。このアプリで買って取引が完了した服。
// 服ごとに「探している人」（自分は数えない）と「出品する」（ワンタップ再出品 /relist/{id}）。
// もう再出品して出品中・売れた服は、ボタンの代わりにその状態を出す（下書きなら「下書きの続き」）。
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { yen } from '../lib/labels'
import { fetchPurchased, type PurchasedItem } from '../lib/relist'
import { DemandTag } from './DemandTag'

export function MyPurchasedItems() {
  const [items, setItems] = useState<PurchasedItem[] | null>(null)
  const [cursor, setCursor] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    fetchPurchased(null).then(
      (p) => {
        if (!alive) return
        setItems(p.items)
        setCursor(p.nextCursor)
      },
      (err: unknown) => alive && setError(err instanceof Error ? err.message : '読み込めませんでした。'),
    )
    return () => {
      alive = false
    }
  }, [])

  async function more() {
    if (!cursor) return
    try {
      const p = await fetchPurchased(cursor)
      setItems((prev) => [...(prev ?? []), ...p.items])
      setCursor(p.nextCursor)
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    }
  }

  // 買った服がなければ、区切りごと出さない（読み込みに失敗したときも、ほかの欄の邪魔をしない）
  if (error || (items && items.length === 0)) return null

  return (
    <section className="stack">
      <div className="sec-row">
        <h2 className="sec-h">買った服</h2>
      </div>
      <p className="sec-sub">着なくなったら、写真や説明をそのまま使って出品できます。探している人が多いときは「売りどき」です。</p>
      {items === null && <p className="muted">読み込み中…</p>}
      {items && (
        <ul className="bought-list">
          {items.map((it) => (
            <li key={it.id} className="bought-card">
              <Link to={`/items/${it.id}`} className="bought-thumb" aria-label={`${it.title}の商品ページ`}>
                {it.thumbnailUrl ? <img src={it.thumbnailUrl} alt="" loading="lazy" /> : <span className="bought-noimg">写真なし</span>}
              </Link>
              <div className="bought-main">
                <p className="bought-title">{it.title}</p>
                <p className="bought-meta">{yen(it.price)}で購入</p>
                <DemandTag showFew label={it.demandPeopleLabel} hint="過去30日にこの服の条件で探した人の数（あなたは数えません。名前は出ません）" />
                <RelistAction item={it} />
              </div>
            </li>
          ))}
        </ul>
      )}
      {cursor && (
        <button type="button" className="btn secondary block" onClick={() => void more()}>
          もっと見る
        </button>
      )}
    </section>
  )
}

function RelistAction({ item }: { item: PurchasedItem }) {
  switch (item.relistStatus) {
    case 'listed':
      return <span className="bought-state">出品中です</span>
    case 'sold':
      return <span className="bought-state">出品して売れました</span>
    case 'standby':
      return (
        <Link to={`/relist/${item.id}`} className="btn primary sm">
          下書きの続きから出品する
        </Link>
      )
    default:
      return (
        <Link to={`/relist/${item.id}`} className="btn primary sm">
          出品する
        </Link>
      )
  }
}
