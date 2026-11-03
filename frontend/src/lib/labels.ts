// 画面に出す日本語の言葉（docs/db-design.md「用語の対応」）。

import type { GenderTarget, ItemStatus, Rating, ShippingMethod, TransactionRole, TransactionStatus } from './types'

/** 商品の状態（メルカリと同じ 6 段階。数字が小さいほど良い） */
export const conditionLabels: Record<number, string> = {
  1: '新品・未使用',
  2: '未使用に近い',
  3: '目立った傷や汚れなし',
  4: 'やや傷や汚れあり',
  5: '傷や汚れあり',
  6: '全体的に状態が悪い',
}

export const shippingLabels: Record<ShippingMethod, string> = {
  anonymous_small: '匿名配送（小さめ）',
  anonymous_large: '匿名配送（大きめ）',
  postal: '郵便',
  courier: '宅配便',
}

/** どちら向けの服か（商品の対象） */
export const genderTargetLabels: Record<GenderTarget, string> = {
  mens: 'メンズ',
  womens: 'レディース',
  unisex: 'ユニセックス',
}

export const statusLabels: Record<ItemStatus, string> = {
  standby: '非公開', // スタンバイは画面から隠した（2026-11-01）。取り下げた商品・前のスタンバイ品をこう呼ぶ
  listed: '出品中',
  sold: '売り切れ',
  suspended: '停止中',
}

export function yen(price: number | null): string {
  return price == null ? '価格未定' : `¥${price.toLocaleString('ja-JP')}`
}

// サーバーが返す入力エラーの理由（fields の値）→ 画面に出す文
const reasonMessages: Record<string, string> = {
  required: '入力してください。',
  too_long: '長すぎます。',
  out_of_range: '範囲の外です。',
  invalid: '選び方・入力が正しくありません。',
  invalid_type: '形式が正しくありません。',
  invalid_encoding: '使えない文字が入っています。',
  photo_required: '写真を1枚以上入れてください。',
  too_many_photos: '写真は10枚までです。',
  too_many_videos: '動画は1本までです。',
  min_greater_than_max: '下限は上限以下にしてください。',
  min_and_max_required: '下限と上限の両方を入れてください。',
}

// 項目ごとに、より具体的な文にしたいもの
const fieldMessages: Record<string, Record<string, string>> = {
  price: { out_of_range: '価格は300〜9,999,999円にしてください。', required: '出品するには価格を入れてください。' },
  title: { too_long: 'タイトルは40文字までです。', required: 'タイトルを入れてください。' },
  description: { too_long: '説明は1000文字までです。' },
  brand: { too_long: 'ブランドは50文字までです。' },
  sizeLabel: { too_long: 'サイズ表記は20文字までです。' },
  categoryCode: { invalid: 'カテゴリを選んでください。', required: 'カテゴリを選んでください。' },
  condition: { required: '商品の状態を選んでください。', out_of_range: '商品の状態を選んでください。' },
  shippingMethod: { required: '配送方法を選んでください。' },
  fitHeight: { out_of_range: '身長は100〜230cmで入れてください。' },
  priceNegotiation: { invalid: '値下げ交渉の設定を選んでください。' },
  priceNegotiationMin: {
    out_of_range: '下限は300円以上にしてください。',
    above_price: '下限は価格以下にしてください。',
    not_allowed: '受け付けない場合、下限は入れられません。',
  },
}

/** サーバーの fields の 1 つを、画面に出す日本語にする */
export function fieldErrorMessage(field: string, reason: string): string {
  return fieldMessages[field]?.[reason] ?? reasonMessages[reason] ?? `入力内容を確認してください（${reason}）。`
}

/** 取引の状態（見ている人の立場で言い方を変える） */
export function transactionStatusLabel(status: TransactionStatus, role: TransactionRole): string {
  switch (status) {
    case 'purchased':
      return role === 'seller' ? '発送してください' : '発送待ち'
    case 'shipped':
      return role === 'buyer' ? '受け取り評価をしてください' : '受け取り待ち'
    case 'received':
      return role === 'seller' ? '購入者を評価してください' : '出品者の評価待ち'
    case 'completed':
      return '取引完了'
  }
}

/** 評価（良い・普通・悪いの 3 段階） */
export const ratingLabels: Record<Rating, { mark: string; label: string }> = {
  good: { mark: '◎', label: '良い' },
  normal: { mark: '○', label: '普通' },
  bad: { mark: '△', label: '悪い' },
}

/** 日時を「10/26 14:02」の形にする（日本時間） */
export function shortDateTime(iso: string | null): string {
  if (!iso) return ''
  return new Date(iso).toLocaleString('ja-JP', {
    timeZone: 'Asia/Tokyo',
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

/** 色見本の塗り。マルチカラーは 1 色で塗れないので、虹色の円にする */
export function swatch(code: string, hex: string): string {
  return code === 'multi' ? 'conic-gradient(#d0312d, #f2c94c, #2e8b57, #2f6fd6, #7e57c2, #d0312d)' : hex
}

/** 「3分前に更新」のような言い方 */
export function agoLabel(iso: string | null, now = Date.now()): string {
  if (!iso) return ''
  const min = Math.max(0, Math.floor((now - new Date(iso).getTime()) / 60000))
  if (min < 1) return 'たったいま更新'
  if (min < 60) return `${min}分前に更新`
  const h = Math.floor(min / 60)
  if (h < 24) return `${h}時間前に更新`
  return `${Math.floor(h / 24)}日前に更新`
}

/** 支払い方法の表示名（mock は 015 より前の取引） */
export const paymentLabels: Record<'mock' | 'card' | 'konbini' | 'balance', string> = {
  mock: 'アプリ内の疑似決済',
  card: 'クレジットカード',
  konbini: 'コンビニ払い',
  balance: '売上金',
}

/** 「11月5日 15時30分」（日本時間。催促をいつから押せるか） */
export function remindAtLabel(iso: string): string {
  const parts = new Intl.DateTimeFormat('ja-JP', {
    timeZone: 'Asia/Tokyo',
    month: 'numeric',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
    hourCycle: 'h23',
  }).formatToParts(new Date(iso))
  const p = (t: string) => parts.find((x) => x.type === t)?.value ?? ''
  const min = p('minute')
  return `${p('month')}月${p('day')}日 ${p('hour')}時${min === '00' ? '' : `${min}分`}`
}
