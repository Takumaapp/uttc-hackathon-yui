// マイページ「あなたの需要レポート」と「取引中」で使う小さな道具。
import { api } from './api'
import { yen } from './labels'
import type { InsightSeekers, LikelyItemsResponse, NextAction, Page, Transaction, TransactionRole, TransactionStatus } from './types'

/** 取引の 4 つの段階（支払い → 発送 → 受け取り → 評価/完了） */
export const txStepLabels = ['支払い', '発送', '受け取り', '評価・完了'] as const

/**
 * 取引の状態 → 「いまの段階」の番号（0〜3）。完了したら 4（全部おわり）。
 * 購入した時点で支払いは済んでいる（疑似決済）ので、purchased は「発送」待ち。
 *   purchased → 1（発送）／ shipped → 2（受け取り）／ received → 3（評価・完了）／ completed → 4
 */
export function txStepIndex(status: TransactionStatus): number {
  switch (status) {
    case 'purchased':
      return 1
    case 'shipped':
      return 2
    case 'received':
      return 3
    case 'completed':
      return 4
  }
}

/** 自分の番か（発送・受け取り評価・買い手の評価） */
export function isMyTurn(a: NextAction): boolean {
  return a === 'ship' || a === 'receive_and_review' || a === 'seller_review'
}

/** 「次にやること」のボタンの言葉。自分の番でなければ null（待つだけ。出品者が催促できるときは「催促する」） */
export function nextActionLabel(tx: Transaction): string | null {
  switch (tx.nextAction) {
    case 'ship':
      return '発送する'
    case 'receive_and_review':
      return '受け取りました（評価する）'
    case 'seller_review':
      return '評価する'
    case 'wait_for_receive':
      return tx.reminder.canSend ? '催促する' : null
    default:
      return null
  }
}

/** 自分の番でないときの、待っている相手の言葉 */
export function waitingText(a: NextAction): string {
  switch (a) {
    case 'wait_for_shipping':
      return '出品者の発送を待っています'
    case 'wait_for_receive':
      return '購入者の受け取りを待っています'
    case 'wait_for_seller_review':
      return '出品者の評価を待っています'
    default:
      return ''
  }
}

/** 日本時間の「2026-11」 */
function jstMonth(d: Date): string {
  return d.toLocaleDateString('sv-SE', { timeZone: 'Asia/Tokyo' }).slice(0, 7)
}

/** 売上（今月）＝ 今月（日本時間）に完了した、自分が売った取引の金額の合計 */
export function monthlySales(sellerTx: Transaction[], now = new Date()): number {
  const m = jstMonth(now)
  return sellerTx
    .filter((t) => t.status === 'completed' && t.completedAt && jstMonth(new Date(t.completedAt)) === m)
    .reduce((s, t) => s + t.price, 0)
}

/** 自分の取引を新しい順に最大 3 ページ（150 件）まで読む */
export async function fetchAllTransactions(role: TransactionRole): Promise<Transaction[]> {
  const out: Transaction[] = []
  let cursor: string | null = null
  for (let i = 0; i < 3; i++) {
    const q = new URLSearchParams({ role, limit: '50' })
    if (cursor) q.set('cursor', cursor)
    const page: Page<Transaction> = await api('GET', `/users/me/transactions?${q}`)
    out.push(...page.items)
    cursor = page.nextCursor
    if (!cursor) break
  }
  return out
}

/** 探している人の増減：両方の人数が分かれば % 、なければ向きだけ。出せなければ null */
export function seekersChange(s: InsightSeekers): { cls: 'up' | 'down' | 'flat'; text: string } | null {
  if (!s.trend) return null
  const prev = s.previousLabel?.match(/^(\d+)人$/)
  if (s.count != null && prev && Number(prev[1]) > 0) {
    const pct = Math.round(((s.count - Number(prev[1])) / Number(prev[1])) * 100)
    if (pct > 0) return { cls: 'up', text: `▲ ${pct}%` }
    if (pct < 0) return { cls: 'down', text: `▼ ${-pct}%` }
    return { cls: 'flat', text: '± 0%' }
  }
  return s.trend === 'up' ? { cls: 'up', text: '▲ 増えています' } : s.trend === 'down' ? { cls: 'down', text: '▼ 減っています' } : { cls: 'flat', text: '先週と同じくらい' }
}

/** クローゼットの推定価値（目安）＝「持っていそうな物」のジャンルの予算の中心の合計。分からなければ null */
export function closetValue(r: LikelyItemsResponse): { total: number; count: number } | null {
  const vals = r.items.map((i) => i.genre.budgetCenter).filter((v): v is number => v != null && v > 0)
  if (vals.length === 0) return null
  return { total: vals.reduce((a, b) => a + b, 0), count: vals.length }
}

/** 出品のチャンス：「持っていそうな物」のうち、先週より人数が増えている（％が出ている）いちばん伸びたジャンル */
export function topChance(r: LikelyItemsResponse) {
  let best: { genre: LikelyItemsResponse['items'][number]['genre']; percent: number } | null = null
  for (const i of r.items) {
    const p = i.genre.growth?.percent
    if (p != null && p > 0 && (!best || p > best.percent)) best = { genre: i.genre, percent: p }
  }
  return best
}

export { yen }
