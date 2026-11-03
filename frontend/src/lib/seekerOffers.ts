// 探している人にオファーを送る（api-design.md 4.19。出品者 → 探している人）：型・API 呼び出し・送れない理由の言葉。
// だれに届いたかは出品者にも分からない（人数だけ）。サーバーの internal/offer/seeker.go と同じきまり。
import { api } from './api'
import { remindAtLabel } from './labels'

export type SeekerSend = {
  id: string
  price: number
  /** 送ったときの出品価格 */
  listingPrice: number
  message: string
  /** 届いた人数 */
  recipientCount: number
  /** そのうち買った人の数 */
  purchasedCount: number
  sentAt: string
}

export type SeekerBlockedReason = 'unavailable' | 'limit' | 'cooldown' | 'no_room' | 'few_seekers' | ''

export type SeekerOfferState = {
  listingPrice: number
  minPrice: number
  /** 出せる上限（出品価格より安く、前回より安く）。出せなければ 0 */
  maxPrice: number
  /** 届く人数。3 人未満は null（「少数」） */
  recipientCount: number | null
  recipientLabel: string
  minRecipients: number
  maxRecipients: number
  validHours: number
  sendsUsed: number
  maxSends: number
  canSend: boolean
  blockedReason: SeekerBlockedReason
  availableAt: string | null
  sends: SeekerSend[]
}

export const SEEKER_MESSAGE_MAX = 100

export function fetchSeekerOffers(itemId: string): Promise<SeekerOfferState> {
  return api<SeekerOfferState>('GET', `/items/${itemId}/seeker-offers`)
}

export function sendSeekerOffer(itemId: string, price: number, message: string): Promise<SeekerOfferState> {
  return api<SeekerOfferState>('POST', `/items/${itemId}/seeker-offers`, { price, message })
}

/** 「12人に届きます」。3 人未満は人数を出さない */
export function reachLabel(s: SeekerOfferState): string {
  if (s.recipientCount != null) return `${s.recipientLabel}に届きます`
  return s.recipientLabel ? `届く人は${s.recipientLabel}です` : 'いま届く人はいません'
}

/** 押せない理由（なければ ""）。いつから送れるかをそのまま書く */
export function seekerReasonText(s: SeekerOfferState): string {
  switch (s.blockedReason) {
    case 'unavailable':
      return '出品中の商品にだけ送れます（取り下げ・売り切れの商品には送れません）'
    case 'limit':
      return `この商品へのオファーは${s.maxSends}回までです`
    case 'cooldown':
      return s.availableAt
        ? `${remindAtLabel(s.availableAt)}から送れます（前回から24時間あけています）`
        : '前回から24時間あけています'
    case 'no_room':
      return 'これ以上は下げられません（出品価格の半額か300円が下限です）'
    case 'few_seekers':
      return `届く人が${s.minRecipients}人未満のときは送れません（探している人が特定されないように）`
    default:
      return ''
  }
}
