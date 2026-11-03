// 値下げ交渉（api-design.md 4.18）：型・API 呼び出し・金額のきまり・画面に出す言葉。
import { api } from './api'
import { yen } from './labels'

export type OfferStatus = 'pending' | 'approved' | 'declined' | 'purchased' | 'closed' | 'expired'

export type Offer = {
  id: string
  itemId: string
  itemTitle: string
  thumbnailUrl: string | null
  /** 承認されて 48 時間が過ぎたものは expired（サーバーが読むときに決める） */
  status: OfferStatus
  price: number
  /** 提案したときの出品価格 */
  listingPrice: number
  message: string
  myRole: 'buyer' | 'seller'
  /** buyer_to_seller（値下げ交渉）/ seller_to_seekers（出品者から「探している人」へのオファー。出品者の名前は出ない） */
  direction: 'buyer_to_seller' | 'seller_to_seekers'
  /** 出品者が見るときだけ入る */
  buyer: { id: string; displayName: string } | null
  respondedAt: string | null
  expiresAt: string | null
  createdAt: string
  updatedAt: string
}

// きまり（サーバーの internal/offer/model.go と同じ）：出品価格の 50% 以上・出品価格より安く・300 円以上
const MIN_PERCENT = 50
const MIN_PRICE = 300
export const OFFER_VALID_HOURS = 48
export const OFFER_MESSAGE_MAX = 100

/** 出せる最低の値段（半額の切り上げ。300 円未満にはならない）。出せる範囲がなければ null */
export function minOfferPrice(listing: number): number | null {
  const min = Math.max(MIN_PRICE, Math.ceil((listing * MIN_PERCENT) / 100))
  return min < listing ? min : null
}

/** 提案の値段のおすすめ（出品価格の 90・80・70%。10 円単位に丸め、範囲に入るものだけ） */
export function offerSuggestions(listing: number): number[] {
  const min = minOfferPrice(listing)
  if (min == null) return []
  const out: number[] = []
  for (const pct of [90, 80, 70]) {
    const p = Math.round((listing * pct) / 100 / 10) * 10
    if (p >= min && p < listing && !out.includes(p)) out.push(p)
  }
  return out
}

export function fetchMyOffer(itemId: string): Promise<Offer | null> {
  return api<{ offer: Offer | null }>('GET', `/items/${itemId}/offers/mine`).then((r) => r.offer)
}

export function postOffer(itemId: string, price: number, message: string): Promise<Offer> {
  return api<{ offer: Offer }>('POST', `/items/${itemId}/offers`, { price, message }).then((r) => r.offer)
}

export function fetchReceivedOffers(itemId?: string): Promise<Offer[]> {
  const path = itemId ? `/items/${itemId}/offers` : '/users/me/offers/received'
  return api<{ items: Offer[] }>('GET', path).then((r) => r.items)
}

export function answerOffer(offerId: string, answer: 'approve' | 'decline'): Promise<Offer> {
  return api<{ offer: Offer }>('POST', `/offers/${offerId}/${answer}`).then((r) => r.offer)
}

/** 「あと 23 時間」「あと 40 分」「期限切れ」 */
export function remainingLabel(expiresAt: string | null, now = Date.now()): string {
  if (!expiresAt) return ''
  const ms = new Date(expiresAt).getTime() - now
  if (ms <= 0) return '期限切れ'
  const hours = Math.floor(ms / 3_600_000)
  if (hours >= 1) return `あと${hours}時間`
  return `あと${Math.max(1, Math.ceil(ms / 60_000))}分`
}

/** 「○月○日 12:30」 */
export function untilLabel(expiresAt: string | null): string {
  if (!expiresAt) return ''
  const d = new Date(expiresAt)
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  return `${d.getMonth() + 1}月${d.getDate()}日 ${hh}:${mm}`
}

/** 「出品価格より 30%引き」 */
export function discountLabel(price: number, listing: number): string {
  return `出品価格より${Math.round(((listing - price) / listing) * 100)}%引き`
}

/** 買い手に見せる、自分の提案の状態 */
export function buyerStatusLabel(o: Offer): string {
  switch (o.status) {
    case 'pending':
      return '出品者の返事を待っています'
    case 'approved':
      return `${yen(o.price)}で買えます（${remainingLabel(o.expiresAt)}・${untilLabel(o.expiresAt)}まで）`
    case 'declined':
      return '今回は見送りとなりました'
    case 'expired':
      return '期限が過ぎました'
    case 'purchased':
      return 'この価格で購入しました'
    case 'closed':
      return 'ほかの人が購入しました'
  }
}

/** 購入のときに使える、承認済みで期限内の提案（なければ null） */
export function usableOffer(o: Offer | null, now = Date.now()): Offer | null {
  if (!o || o.status !== 'approved' || !o.expiresAt) return null
  return new Date(o.expiresAt).getTime() > now ? o : null
}
