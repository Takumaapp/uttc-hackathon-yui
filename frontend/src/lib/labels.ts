// 画面に出す日本語の言葉（docs/db-design.md「用語の対応」）。

import type { GenderTarget, ItemStatus, ShippingMethod } from './types'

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
  standby: 'スタンバイ',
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
}

/** サーバーの fields の 1 つを、画面に出す日本語にする */
export function fieldErrorMessage(field: string, reason: string): string {
  return fieldMessages[field]?.[reason] ?? reasonMessages[reason] ?? `入力内容を確認してください（${reason}）。`
}
