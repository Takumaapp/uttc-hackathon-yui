// マイページの「自分の探してます」（GET /api/users/me/wanted-posts）。受付中・閉じた・期限切れを新しい順に。
// 受付中のものは「見つかった・閉じる」で閉じられる（POST /api/wanted-posts/{id}/close）。投稿がなければ入口だけ出す。
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { closeWanted, fetchMyWanted, type WantedPost } from '../lib/wanted'
import { WantedCard } from './WantedCard'

export function MyWantedPosts() {
  const [items, setItems] = useState<WantedPost[] | null>(null)
  const [cursor, setCursor] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [closing, setClosing] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    fetchMyWanted(null).then(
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
      const p = await fetchMyWanted(cursor)
      setItems((prev) => [...(prev ?? []), ...p.items])
      setCursor(p.nextCursor)
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    }
  }

  async function close(p: WantedPost) {
    setClosing(p.id)
    setError(null)
    try {
      const r = await closeWanted(p.id)
      setItems((prev) => prev?.map((x) => (x.id === p.id ? r.post : x)) ?? null)
    } catch (err) {
      setError(err instanceof Error ? err.message : '閉じられませんでした。')
    } finally {
      setClosing(null)
    }
  }

  return (
    <section className="stack">
      <div className="sec-row">
        <h2 className="sec-h">自分の探してます</h2>
        <Link to="/wanted/new" className="sec-link">
          投稿する ›
        </Link>
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {items === null && !error && <p className="muted">読み込み中…</p>}
      {items?.length === 0 && <p className="muted">まだありません。探している服を書くと、持っている人に届きます。</p>}
      {items && items.length > 0 && (
        <ul className="wanted-list">
          {items.map((p) => (
            <li key={p.id}>
              <WantedCard post={p} onClose={(x) => void close(x)} closing={closing === p.id} />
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
