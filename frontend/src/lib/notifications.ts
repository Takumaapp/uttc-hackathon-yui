// お知らせ（通知）の小さな道具（api-design.md 4.8）：API を呼ぶ・画面に出す一言を作る・ベルの数字を新しくする。
import { api } from './api'
import { yen } from './labels'
import type { Page } from './types'

export type NotificationType =
  | 'item_comment'
  | 'comment_reply'
  | 'dm_message'
  | 'dm_escalation'
  | 'transaction'
  | 'review'
  | 'price_drop'
  | 'likely_item'
  | 'standby_demand'
  | 'saved_search_match'
  | 'wanted_owner'
  | 'wanted_match'
  | 'sell_timing'
  | 'offer_received'
  | 'offer_answered'
  | 'receive_reminder'
  | 'seeker_offer'
  | 'closet_watch'
  | 'price_hint'

export type AppNotification = {
  id: string
  type: NotificationType | string
  /** 取引の通知の段階（purchased / shipped / received / completed）。ほかは無い */
  event?: string
  title: string
  body: string
  linkPath: string | null
  payload: Record<string, unknown>
  item: { id: string; title: string } | null
  /** 相手の表示名（わからなければ ""） */
  actorName: string
  read: boolean
  createdAt: string
}

export function fetchNotifications(cursor: string | null): Promise<Page<AppNotification>> {
  const q = new URLSearchParams({ limit: '20' })
  if (cursor) q.set('cursor', cursor)
  return api<Page<AppNotification>>('GET', `/notifications?${q}`)
}

export async function fetchUnreadCount(): Promise<number> {
  const r = await api<{ count: number }>('GET', '/notifications/unread-count')
  return r.count
}

/** 既読にする。ids を渡せばそれだけ、渡さなければすべて。返り値は残りの未読の数 */
export async function markRead(ids?: string[]): Promise<number> {
  const r = await api<{ unreadCount: number }>('POST', '/notifications/read', ids ? { ids } : { all: true })
  notifyUnreadCount(r.unreadCount)
  return r.unreadCount
}

// ベル（NotificationBell）に「未読の数が変わった」と知らせるしくみ
type Listener = (count: number) => void
const listeners = new Set<Listener>()

export function notifyUnreadCount(count: number) {
  for (const l of listeners) l(count)
}

export function onUnreadCount(l: Listener): () => void {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

/** 『商品名』（長ければ短くする）。商品がわからなければ "" */
function quote(title: string | undefined): string {
  if (!title) return ''
  const t = [...title]
  return `『${t.length > 24 ? t.slice(0, 24).join('') + '…' : title}』`
}

/** 本文の「「商品名」…：中身」から「中身」だけを取り出す（形が違えば本文のまま） */
function excerpt(body: string): string {
  const close = body.indexOf('」')
  const colon = body.indexOf('：', close < 0 ? 0 : close)
  return colon >= 0 ? body.slice(colon + 1).trim() : body
}

/**
 * 一覧に出す一言（main）と、その下の小さな説明（sub）。
 * 相手の名前（表示名）や商品名がわからない古い通知・消えたコメントでは、名前を出さない言い方にする。
 */
export function notificationText(n: AppNotification): { main: string; sub: string } {
  const who = n.actorName
  const q = quote(n.item?.title)
  const about = q ? `${q}について` : ''
  switch (n.type) {
    case 'item_comment':
      return {
        main: who ? `${who}さんがあなたの商品${q}に質問しました` : `あなたの商品${q}に質問・コメントが届きました`,
        sub: excerpt(n.body),
      }
    case 'comment_reply':
      return {
        main: who
          ? `出品者の${who}さんが、${q ? `${q}への` : ''}あなたの質問に返信しました`
          : `出品者が返信しました${q ? `（${q}）` : ''}`,
        sub: excerpt(n.body),
      }
    case 'dm_message':
      return {
        main: who ? `${who}さんから${about}メッセージが届きました` : `${about}メッセージが届きました`,
        sub: excerpt(n.body),
      }
    case 'dm_escalation':
      return {
        main: who ? `${who}さんが${about ? `${about}、` : ''}あなたの回答を待っています` : n.title,
        sub: 'AI が先に答えました。あなたからもひとこと返しましょう',
      }
    case 'transaction':
      if (n.event === 'purchased') {
        return {
          main: who ? `${who}さんがあなたの商品${q}を購入しました` : `商品${q}が購入されました`,
          sub: '発送の準備をして、発送したら取引画面で知らせてください',
        }
      }
      if (n.event === 'shipped') {
        const carrier = typeof n.payload.carrierName === 'string' ? n.payload.carrierName : ''
        return {
          main: `${q || '購入した商品'}が${carrier ? `${carrier}で` : ''}発送されました`,
          sub: carrier ? '追跡番号は取引画面で確認できます。届いたら受け取りの評価をしてください' : '届いたら取引画面で受け取りの評価をしてください',
        }
      }
      if (n.event === 'tracking') {
        const carrier = typeof n.payload.carrierName === 'string' ? n.payload.carrierName : ''
        return {
          main: `${q || '購入した商品'}の追跡番号が登録されました`,
          sub: carrier ? `${carrier}。取引画面から配送状況を確認できます` : '取引画面から配送状況を確認できます',
        }
      }
      break
    case 'review':
      if (n.event === 'received') {
        return {
          main: who ? `${who}さんが${q || '商品'}を受け取り、評価しました` : `購入者から評価が届きました${q ? `（${q}）` : ''}`,
          sub: '購入者を評価すると取引が完了します',
        }
      }
      if (n.event === 'completed') {
        return { main: `出品者から評価が届き、${q ? `${q}の` : ''}取引が完了しました`, sub: 'ありがとうございました' }
      }
      break
    case 'seeker_offer': {
      // 見出し・本文はサーバーが作る（出品者の名前は入らない）。「¥○○で買えます（48時間限定）」
      const price = typeof n.payload.price === 'number' ? yen(n.payload.price) : ''
      return { main: n.title, sub: price ? `${q || '探していた商品'}を${price}で買えます。先に買った人のものになります` : n.body }
    }
    case 'receive_reminder':
      return { main: `${q || '購入した商品'}の受け取り評価をお願いします`, sub: '商品は届きましたか？届いていたら「受け取り評価」をお願いします' }
    case 'price_drop': {
      const kind = n.title.startsWith('保存') ? '保存' : 'いいね'
      const { oldPrice, newPrice } = n.payload
      const prices = typeof oldPrice === 'number' && typeof newPrice === 'number' ? `${yen(oldPrice)} → ${yen(newPrice)}` : ''
      return { main: `${kind}した商品${q}が値下げされました`, sub: prices || n.body }
    }
    case 'wanted_owner': {
      // 見出しはサーバーが作る（「あなたが前に買った『…』に似た服を探している人がいます（予算 ¥…）」）。下に探している条件
      return { main: n.title, sub: `${n.body}　持っていれば、出品してみませんか？` }
    }
    case 'sell_timing':
      // 見出しはサーバーが作る（「前に買った『…』、いま ○人が探しています。売りどきかも」。3 人以上のときだけ届く）
      return { main: n.title, sub: n.body }
    case 'closet_watch':
      // 見出しはサーバーが作る（「撮っておいたブラックのジャケット、探す人が先週の1.5倍（14人）。いまが売りどきです」）
      return { main: n.title, sub: n.body }
    case 'price_hint': {
      // 見出しはサーバーが作る（「『…』を探している人は14人。予算の中心は¥12,000です。¥12,800にすると届きやすくなります」）
      const { price, suggestedPrice } = n.payload
      const change = typeof price === 'number' && typeof suggestedPrice === 'number' ? `${yen(price)} → ${yen(suggestedPrice)} に下げられます。` : ''
      return { main: n.title, sub: `${change}タップして、ワンタップで値下げ` }
    }
    case 'wanted_match': {
      const price = typeof n.payload.price === 'number' ? yen(n.payload.price) : ''
      return { main: '探していた条件の服が出品されました', sub: q ? `${q} ${price}` : n.body }
    }
  }
  return { main: n.title, sub: n.body }
}

/** 押したときに開く画面。質問・コメントの通知は商品詳細の「質問・コメント」まで下げる。アプリの中の画面だけ */
export function notificationTarget(n: AppNotification): string | null {
  const path = n.linkPath
  if (!path || !path.startsWith('/') || path.startsWith('//')) return null
  if (n.type === 'item_comment' || n.type === 'comment_reply') return `${path}#comments`
  // 「似た服を探している人がいます」は、前の形（出品フォーム）で届いたものも、その服のワンタップ再出品で開く
  if (n.type === 'wanted_owner' && typeof n.payload.itemId === 'string') return `/relist/${n.payload.itemId}`
  return path
}
