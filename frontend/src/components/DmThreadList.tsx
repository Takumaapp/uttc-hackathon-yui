// DM のスレッドの一覧（GET /api/users/me/dm-threads）。買い手・出品者のどちらの立場のものも、新しい順に出す。
// 未読があればバッジで数を出す。マイページ（先頭の数件）と「メッセージ」画面（全部・商品で絞り込み）で使う。
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { EmptyState } from './EmptyState'
import { ChatIcon } from './Icons'
import { chatTime } from '../lib/dm'
import type { DmThread, Page } from '../lib/types'

type Props = {
  itemId?: string // あればその商品のスレッドだけ
  limit?: number
  showMore?: boolean // 「もっと見る」を出すか（マイページでは「すべて見る」のリンクにする）
}

function listPath(limit: number, itemId?: string, cursor?: string): string {
  const q = new URLSearchParams({ limit: String(limit) })
  if (itemId) q.set('itemId', itemId)
  if (cursor) q.set('cursor', cursor)
  return `/users/me/dm-threads?${q.toString()}`
}

export function DmThreadList({ itemId, limit = 20, showMore = true }: Props) {
  const [items, setItems] = useState<DmThread[] | null>(null)
  const [cursor, setCursor] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    api<Page<DmThread>>('GET', listPath(limit, itemId)).then(
      (page) => {
        if (!alive) return
        setItems(page.items)
        setCursor(page.nextCursor)
      },
      (err: unknown) => {
        if (alive) setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [limit, itemId])

  async function more() {
    if (!cursor) return
    try {
      const page = await api<Page<DmThread>>('GET', listPath(limit, itemId, cursor))
      setItems((prev) => [...(prev ?? []), ...page.items])
      setCursor(page.nextCursor)
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    }
  }

  return (
    <>
      {error && <p className="error">{error}</p>}
      {items === null && !error && <p className="muted">読み込み中…</p>}
      {items?.length === 0 && !showMore && <p className="muted">まだメッセージはありません。</p>}
      {items?.length === 0 && showMore && (
        <EmptyState
          icon={<ChatIcon size={28} />}
          title="まだメッセージはありません"
          text="気になる服の持ち主へは、商品ページからメッセージを送れます。"
          actionTo="/hot"
          actionLabel="いま探されている服を見る"
        />
      )}
      {items && items.length > 0 && (
        <ul className="tx-list">
          {items.map((t) => (
            <li key={t.id}>
              <Link to={`/dm/${t.id}`} className="mini">
                <span className="mini-ph">{t.item.thumbnailUrl ? <img src={t.item.thumbnailUrl} alt="" /> : null}</span>
                <span className="mini-main">
                  <span className="mini-t">
                    {t.partner.displayName}さん ・ {t.item.title}
                  </span>
                  <span className={`dm-last ${t.unreadCount > 0 ? 'unread' : ''}`}>
                    {t.lastMessage ? `${t.lastMessage.mine ? 'あなた：' : ''}${t.lastMessage.body}` : 'まだメッセージはありません'}
                  </span>
                </span>
                <span className="dm-side">
                  <time className="msg-time" dateTime={t.lastMessageAt}>
                    {chatTime(t.lastMessageAt)}
                  </time>
                  {t.unreadCount > 0 && (
                    <span className="badge" aria-label={`未読 ${t.unreadCount}件`}>
                      {t.unreadCount > 99 ? '99+' : t.unreadCount}
                    </span>
                  )}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {showMore && cursor && (
        <button type="button" className="btn secondary block" onClick={() => void more()}>
          もっと見る
        </button>
      )}
    </>
  )
}
