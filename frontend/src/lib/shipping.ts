// 配送まわりの画面用の小さな道具（運送会社の選択肢・都道府県・到着日の文言）。
// 追跡の URL・到着日数の表はサーバー（backend/internal/shipping）が持つ。ここは表示だけ。
import type { Carrier, Shipping } from './types'

export const carrierOptions: { value: Carrier; label: string }[] = [
  { value: 'yamato', label: 'ヤマト運輸' },
  { value: 'sagawa', label: '佐川急便' },
  { value: 'japanpost', label: '日本郵便' },
  { value: 'other', label: 'その他' },
]

// 47 都道府県（サーバーの backend/internal/shipping/prefecture.go と同じ名前・同じ順）
export const prefectures = [
  '北海道', '青森県', '岩手県', '宮城県', '秋田県', '山形県', '福島県',
  '茨城県', '栃木県', '群馬県', '埼玉県', '千葉県', '東京都', '神奈川県',
  '新潟県', '富山県', '石川県', '福井県', '山梨県', '長野県', '岐阜県', '静岡県', '愛知県',
  '三重県', '滋賀県', '京都府', '大阪府', '兵庫県', '奈良県', '和歌山県',
  '鳥取県', '島根県', '岡山県', '広島県', '山口県',
  '徳島県', '香川県', '愛媛県', '高知県',
  '福岡県', '佐賀県', '長崎県', '熊本県', '大分県', '宮崎県', '鹿児島県', '沖縄県',
] as const

const monthDay = (iso: string) =>
  new Date(iso).toLocaleDateString('ja-JP', { timeZone: 'Asia/Tokyo', month: 'numeric', day: 'numeric' })

/** 「11月4日〜11月6日ごろ到着予定」。同じ日なら 1 日だけ。発送前・都道府県が足りないときは「発送から2〜4日ほど」 */
export function etaText(eta: Shipping['eta']): string {
  if (eta.basis === 'generic' || !eta.earliestAt || !eta.latestAt) {
    return `発送から${eta.minDays}〜${eta.maxDays}日ほど`
  }
  const a = monthDay(eta.earliestAt)
  const b = monthDay(eta.latestAt)
  return a === b ? `${a}ごろ到着予定` : `${a}〜${b}ごろ到着予定`
}

/** 追跡番号の入力のゆるい確認（サーバーと同じ：数字とハイフン、数字は 8〜20 個）。整えた番号を返す。だめなら null */
export function normalizeTracking(s: string): string | null {
  const n = s
    .replace(/[\s　]/g, '')
    .replace(/[０-９]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0))
    .replace(/[－ー‐−―]/g, '-')
  if (!/^\d+(-\d+)*$/.test(n) || n.length > 30) return null
  const digits = n.replace(/-/g, '').length
  return digits >= 8 && digits <= 20 ? n : null
}
