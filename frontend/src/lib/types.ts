// API の JSON の形（docs/api-design.md 4.1）。

export type Gender = 'male' | 'female' | 'other' | 'unspecified'

export type NotificationFrequency = 'off' | 'weekly' | 'daily' | 'on_rank_in'

/** 自分のプロフィール（GET /api/users/me の "user"） */
export type Me = {
  id: string
  displayName: string
  avatarUrl: string | null
  bio: string
  heightCm: number | null
  gender: Gender
  notificationFrequency: NotificationFrequency
  demandOptOut: boolean
  onboarded: boolean
  createdAt: string
}

export type UserResponse = { user: Me }

// ---- 商品・出品（docs/api-design.md 4.2〜4.4） ----

export type ItemStatus = 'standby' | 'listed' | 'sold' | 'suspended'
export type GenderTarget = 'mens' | 'womens' | 'unisex'
export type ShippingMethod = 'anonymous_small' | 'anonymous_large' | 'postal' | 'courier'

export type CodeName = { code: string; nameJa: string }
export type Category = CodeName & { children?: CodeName[] }
export type Color = CodeName & { hex: string }

/** 一覧の 1 件（GET /api/items の items） */
export type ItemSummary = {
  id: string
  title: string
  price: number
  status: ItemStatus
  thumbnailUrl: string | null
  hasVideo: boolean
  likeCount: number
  listedAt: string
}

/** 自分の出品の 1 件（GET /api/users/me/items）。スタンバイ品は価格・出品時刻が null のことがある */
export type MyItemSummary = Omit<ItemSummary, 'price' | 'listedAt'> & {
  price: number | null
  listedAt: string | null
  createdAt: string
  demandPeopleLabel: string | null
}

export type Page<T> = { items: T[]; nextCursor: string | null }

export type FitHeight = { min: number; max: number; source: 'ai' | 'seller' }

export type ItemMedia = {
  id: string
  type: 'photo' | 'video'
  url: string
  thumbnailUrl?: string
  durationSec?: number
  position: number
}

/** 商品詳細（GET /api/items/{itemId} の item） */
export type ItemDetail = {
  id: string
  title: string
  description: string
  status: ItemStatus
  price: number | null
  category: CodeName
  color: Color | null
  material: CodeName | null
  brand: string | null
  sizeLabel: string | null
  condition: number
  genderTarget: GenderTarget
  fitHeight: FitHeight | null
  shippingMethod: ShippingMethod | null
  media: ItemMedia[]
  seller: { id: string; displayName: string; avatarUrl: string | null; reviewSummary: { good: number; bad: number } }
  likeCount: number
  likedByMe: boolean
  isMine: boolean
  listedAt: string | null
  createdAt: string
}

export type ItemResponse = { item: ItemDetail }

/** POST /api/items・PATCH /api/items/{itemId} の入力 */
export type ItemInput = {
  status?: 'listed' | 'standby'
  title?: string
  description?: string
  categoryCode?: string
  colorCode?: string
  materialCode?: string
  brand?: string
  sizeLabel?: string
  condition?: number
  price?: number
  shippingMethod?: ShippingMethod
  genderTarget?: GenderTarget
  fitHeight?: { min: number; max: number; source?: 'ai' | 'seller' }
  mediaIds?: string[]
  /** AI の下書きを使ったときのジョブ ID（POST のときだけ） */
  aiJobId?: string
}

// ---- AI の下書き（docs/api-design.md 4.11） ----

export type Confidence = 'high' | 'medium' | 'low'

/** 写真から作った出品の下書き。わからなかった項目は null */
export type AIDraft = {
  title: string
  description: string
  categoryCode: string | null
  colorCode: string | null
  /** colorCode が multi のときだけ、含まれている色 */
  containedColorCodes: string[]
  materialCode: string | null
  brand: string | null
  sizeLabel: string | null
  condition: number | null
  conditionReason: string
  genderTarget: GenderTarget
  fitHeight: { min: number; max: number; source: 'ai' } | null
  suggestedPrice: number | null
  confidence: Record<string, Confidence>
  /** 出品者に確かめてほしい項目（自信が低い・空になった項目） */
  checkFields: string[]
}

/** POST /api/ai/listing-drafts/photos のレスポンス */
export type AIDraftResponse = { jobId: string; draft: AIDraft; usedMediaIds: string[] }
