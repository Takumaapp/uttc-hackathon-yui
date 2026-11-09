// お知らせ（GET /api/notifications）：自分あての通知を新しい順に。押すとその画面へ（質問・コメントは商品詳細のコメント欄まで下げる）。
// 押した通知は既読にする。「すべて既読にする」で未読をまとめて既読に。
import { useEffect, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { BellIcon, BoxIcon, ChatIcon, FlameIcon, MailIcon, SearchIcon, StarIcon, TagIcon } from '../components/Icons'
import { PageHeader } from '../components/PageHeader'
import { agoLabel } from '../lib/comments'
import { celebrate } from '../lib/celebrate'
import {
  fetchNotifications,
  markRead,
  notificationTarget,
  notificationText,
  type AppNotification,
} from '../lib/notifications'

/** 種類ごとのアイコンと色（試作 docs/wireframe の「お知らせ一覧」と同じ丸いアイコン） */
function typeIcon(type: string): { icon: ReactNode; tone: string } {
  switch (type) {
    case 'item_comment':
    case 'comment_reply':
      return { icon: <ChatIcon size={20} />, tone: 'ai' }
    case 'dm_message':
    case 'dm_escalation':
      return { icon: <MailIcon size={20} />, tone: 'ai' }
    case 'transaction':
    case 'receive_reminder': // 受け取り評価のお願い（買い手）
      return { icon: <BoxIcon size={20} />, tone: 'ok' }
    case 'review':
      return { icon: <StarIcon size={20} />, tone: 'ok' }
    case 'price_drop':
    case 'offer_received': // 値下げ交渉が届いた（出品者）
    case 'offer_answered': // 交渉に返事が来た（買い手）
    case 'seeker_offer': // 探していた服が値下げされた（探している人へのオファー）
    case 'price_hint': // 値下げの提案（出品者へ）
      return { icon: <TagIcon size={20} />, tone: 'hot' }
    case 'wanted_owner': // 探している人がいる（需要）＝ オレンジの炎
    case 'sell_timing': // 売りどきアラート（需要が増えた）
    case 'closet_watch': // 見張っている服の売りどき
      return { icon: <FlameIcon size={20} />, tone: 'hot' }
    case 'wanted_match': // 探していた服が出品された
      return { icon: <SearchIcon size={20} />, tone: 'ai' }
    default:
      return { icon: <BellIcon size={20} />, tone: '' }
  }
}

export function NotificationsScreen() {
  const navigate = useNavigate()
  const [items, setItems] = useState<AppNotification[]>([])
  const [cursor, setCursor] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [marking, setMarking] = useState(false)

  // 最初の 1 ページ
  useEffect(() => {
    let alive = true
    fetchNotifications(null)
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

  async function more() {
    if (!cursor) return
    setLoading(true)
    setError(null)
    try {
      const page = await fetchNotifications(cursor)
      setItems((prev) => [...prev, ...page.items])
      setCursor(page.nextCursor)
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    } finally {
      setLoading(false)
    }
  }

  async function readAll() {
    setMarking(true)
    setError(null)
    try {
      await markRead()
      setItems((prev) => prev.map((n) => ({ ...n, read: true })))
    } catch (err) {
      setError(err instanceof Error ? err.message : '既読にできませんでした。')
    } finally {
      setMarking(false)
    }
  }

  function open(n: AppNotification) {
    if (!n.read) {
      setItems((prev) => prev.map((x) => (x.id === n.id ? { ...x, read: true } : x)))
      // 既読にできなくても画面は開く（次に一覧を開いたとき、まだ未読に見えるだけ）
      markRead([n.id]).catch(() => {})
    }
    if (n.type === 'transaction' && n.title === '売上金が入りました') {
      const m = /¥([0-9,]+)/.exec(n.body)
      celebrate(m ? `売れました！¥${m[1]}が売上金に入りました` : '売れました！売上金に入りました')
    }
    const to = notificationTarget(n)
    if (to) navigate(to)
  }

  const hasUnread = items.some((n) => !n.read)

  return (
    <main className="screen tabbed">
      <PageHeader
        title="お知らせ"
        back
        right={
          hasUnread && (
            <button type="button" className="link-btn" onClick={() => void readAll()} disabled={marking}>
              すべて既読にする
            </button>
          )
        }
      />

      {items.length === 0 && !loading && !error && (
        <section className="empty-state">
          <span className="empty-ic" aria-hidden="true">
            <BellIcon size={28} />
          </span>
          <p className="empty-t">まだお知らせはありません</p>
          <p className="muted small">商品への質問や返信、メッセージ、取引の進み具合、「探してます」のお知らせがここに届きます。</p>
        </section>
      )}

      {items.length > 0 && (
        <ul className="notif-list">
          {items.map((n) => {
            const { main, sub } = notificationText(n)
            const { icon, tone } = typeIcon(n.type)
            return (
              <li key={n.id}>
                <button
                  type="button"
                  className={n.read ? 'notif' : 'notif unread'}
                  onClick={() => open(n)}
                >
                  <span className={`li-ic ${tone}`} aria-hidden="true">
                    {icon}
                  </span>
                  <span className="notif-main">
                    <span className="notif-t">
                      {!n.read && <span className="visually-hidden">未読：</span>}
                      {main}
                    </span>
                    {sub && <span className="notif-s">{sub}</span>}
                    <span className="notif-time">{agoLabel(n.createdAt)}</span>
                  </span>
                  {!n.read && <span className="unread-dot" aria-hidden="true" />}
                </button>
              </li>
            )
          })}
        </ul>
      )}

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
    </main>
  )
}
