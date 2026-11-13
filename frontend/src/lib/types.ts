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
  /** 都道府県の名前（任意。到着日数の目安にだけ使う） */
  prefecture: string | null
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
  /** 見ている人がいいね・保存しているか（自分の出品の一覧では入らない） */
  likedByMe?: boolean
  savedByMe?: boolean
  /** 探している人（「8人」か「少数」）。いなければ入らない */
  demandPeopleLabel?: string
  /** 新品参考価格より安いときだけ入る「○%お得」の○（サーバーが計算。安くなければ入らない）。api-design.md 4.16 */
  referenceDiscountPercent?: number
  listedAt: string
}

/** 自分の出品の 1 件（GET /api/users/me/items）。スタンバイ品は価格・出品時刻が null のことがある */
export type MyItemSummary = Omit<ItemSummary, 'price' | 'listedAt' | 'demandPeopleLabel'> & {
  price: number | null
  listedAt: string | null
  createdAt: string
  demandPeopleLabel: string | null
  /** 出品者本人にだけ見える数（閲覧した人・保存した人） */
  viewCount: number
  saveCount: number
}

export type Page<T> = { items: T[]; nextCursor: string | null }

// ---------- おすすめ（api-design.md 4.4。2026-11-02） ----------

/** GET /api/items/{itemId}/recommendations。出せない列は空の配列 */
export type RecommendationsResponse = { coViewed: ItemSummary[]; similar: ItemSummary[] }

/** 検索が 0 件のときに外した条件（外した順） */
export type RelaxedCondition = 'size' | 'height' | 'color' | 'material' | 'price' | 'condition' | 'category' | 'keyword'

/** GET /api/items/similar-search。見つからなければ items も relaxed も空 */
export type SimilarSearchResponse = { items: ItemSummary[]; relaxed: RelaxedCondition[] }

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
  // 値下げ交渉の設定。priceNegotiationMin（「〇円まで」）は出品者本人にだけ入る
  priceNegotiation: PriceNegotiation
  priceNegotiationMin: number | null
  media: ItemMedia[]
  seller: { id: string; displayName: string; avatarUrl: string | null; reviewSummary: { good: number; normal: number; bad: number } }
  likeCount: number
  likedByMe: boolean
  savedByMe: boolean
  isMine: boolean
  /** このアプリで買った人がワンタップ再出品した商品（「このアプリで受け継がれた服」の札） */
  inherited?: boolean
  /** 探している人（「8人」か「少数」）。いなければ null */
  demandPeopleLabel: string | null
  /** 値下げしたら通知が届く人（いいね・保存した人。「8人」「少数」）。出品者本人・出品中のときだけ。0 人なら null */
  priceDropAudienceLabel?: string | null
  /** 新品の参考価格（AI が調べた目安・円）。なければ null。出典の題名・URL は返ったときだけ。api-design.md 4.16 */
  referencePrice?: number | null
  referencePriceSource?: string | null
  referencePriceUrl?: string | null
  /** 出品価格が参考価格より安いときだけ入る「○%お得」の○ */
  referenceDiscountPercent?: number | null
  // 見ている人がこの商品の取引の当事者（買い手か出品者）のときだけ入る
  transactionId: string | null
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
  // 値下げ交渉（送るときは priceNegotiationMin も一緒に。null なら下限なし）
  priceNegotiation?: PriceNegotiation
  priceNegotiationMin?: number | null
  mediaIds?: string[]
  /** AI の下書きを使ったときのジョブ ID（POST のときだけ） */
  aiJobId?: string
  /** 新品の参考価格を調べたジョブ ID（POST のときだけ。価格そのものは送らない。サーバーが記録から読む） */
  referencePriceJobId?: string
}

// ---- AI の下書き（docs/api-design.md 4.11） ----

export type Confidence = 'high' | 'medium' | 'low'

/** 出品物の AI の確認の理由（バックエンドの safetyReasonCodes と同じ） */
export type AISafetyReason =
  | 'counterfeit_suspected'
  | 'used_underwear'
  | 'not_clothing'
  | 'weapon_or_dangerous'
  | 'personal_info_visible'
  | 'adult_content'
  | 'other'

/** ok：問題なし / caution：疑い（出品はできる）/ block：出品できない */
export type AISafety = { level: 'ok' | 'caution' | 'block'; reasons: AISafetyReason[]; note: string }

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
  /** 出品してよい物かの AI の確認。block のとき出品は止まる（古い下書きにはない） */
  safety?: AISafety
}

/** POST /api/ai/listing-drafts/photos のレスポンス */
export type AIDraftResponse = { jobId: string; draft: AIDraft; usedMediaIds: string[] }

/** POST /api/ai/listing-drafts/video のレスポンス。transcript は動画で話した内容の AI の聞き取り */
export type VideoDraftResponse = { jobId: string; status: 'succeeded'; draft: AIDraft; transcript: string; mediaId: string }

/** AI が Google 検索で調べた公式の情報 1 つ（POST /ai/official-info）。出典はサーバーが検索の根拠から取ったもの */
export type OfficialFact = { label: string; value: string; sourceTitle: string; sourceUrl: string }
/** Google 検索の候補。根拠つきの答えを見せるときは、Google の決まりで必ず一緒に見せる */
export type SearchSuggestions = { renderedContent: string; webSearchQueries: string[] }
export type OfficialInfoResponse = { jobId: string; facts: OfficialFact[]; searchSuggestions: SearchSuggestions | null }

/** POST /api/ai/reference-price。調べられなかったときも 200 で referencePrice は null（api-design.md 4.16） */
export type ReferencePriceResponse = {
  jobId: string
  referencePrice: number | null
  sourceTitle: string | null
  sourceUrl: string | null
}

// ---- 取引（api-design.md 4.9） ----

export type TransactionStatus = 'purchased' | 'shipped' | 'received' | 'completed'
export type TransactionRole = 'buyer' | 'seller'
export type NextAction =
  | 'ship'
  | 'wait_for_shipping'
  | 'receive_and_review'
  | 'wait_for_receive'
  | 'seller_review'
  | 'wait_for_seller_review'
  | 'none'
export type Rating = 'good' | 'normal' | 'bad'

export type Party = { id: string; displayName: string }

export type Transaction = {
  id: string
  status: TransactionStatus
  price: number
  shippingMethod: ShippingMethod
  paymentMethod: PaymentMethod
  item: { id: string; title: string; price: number; status: ItemStatus; thumbnailUrl: string | null; listedAt: string | null }
  buyer: Party
  seller: Party
  purchasedAt: string
  shippedAt: string | null
  receivedAt: string | null
  sellerReviewedAt: string | null
  completedAt: string | null
  myRole: TransactionRole
  nextAction: NextAction
  shipping: Shipping
  reminder: Reminder
}

/** 受け取り評価の催促（出品者には押せるか・理由・いつから、買い手には届いているか） */
export type Reminder = {
  count: number
  max: number
  lastSentAt: string | null
  pending: boolean
  canSend: boolean
  blockedReason: '' | 'not_arrived' | 'cooldown' | 'limit'
  availableAt: string | null
}

export type Carrier = 'yamato' | 'sagawa' | 'japanpost' | 'other'

export type ShippingStep = {
  key: 'shipped' | 'in_transit' | 'nearby' | 'delivery'
  label: string
  state: 'done' | 'current' | 'upcoming'
  at: string | null
}

/** 運送会社・追跡番号・到着の目安・目安のタイムライン（実際の荷物の位置ではない） */
export type Shipping = {
  carrier: Carrier | null
  carrierName: string | null
  trackingNumber: string | null
  /** 公式の追跡ページ。「その他」は null */
  trackingUrl: string | null
  /** true なら URL に番号が入っている。false なら番号をコピーして貼る */
  trackingPrefilled: boolean
  eta: {
    minDays: number
    maxDays: number
    earliestAt: string | null
    latestAt: string | null
    basis: 'prefecture' | 'generic'
    myPrefectureMissing: boolean
  }
  timeline: ShippingStep[]
}


export type Review = {
  id: string
  rating: Rating
  comment: string
  reviewerRole: TransactionRole
  reviewer: Party
  createdAt: string
}

export type TransactionResponse = { transaction: Transaction }
export type TransactionDetailResponse = { transaction: Transaction; reviews: Review[] }

// ---------- DM（api-design.md 4.10） ----------

export type DmRole = 'buyer' | 'seller'

/** DM のスレッド。partner は相手（自分が買い手なら出品者、出品者なら買い手） */
export type DmThread = {
  id: string
  item: { id: string; title: string; price: number | null; status: ItemStatus; thumbnailUrl: string | null; listedAt: string | null }
  partner: Party
  myRole: DmRole
  lastMessageAt: string
  lastMessage: { body: string; mine: boolean } | null
  unreadCount: number
}

/** senderKind が ai なら AI の自動回答（senderId は出品者）。escalatedAt は「出品者本人にも聞く」を押した時刻 */
export type DmMessage = {
  id: string
  senderId: string
  body: string
  createdAt: string
  senderKind: 'user' | 'ai'
  escalatedAt: string | null
}

export type DmThreadResponse = { thread: DmThread }
export type DmStartResponse = { thread: DmThread; message: DmMessage }
export type DmMessageResponse = { message: DmMessage }

// ---------- 検索（api-design.md 4.4 GET /items） ----------

export type SortKey = 'rec' | 'new' | 'price_asc' | 'price_desc' | 'likes' | 'views' | 'demand'

/** キーワードをどう読み取ったか（q がなければ null） */
export type Normalized = {
  categoryCode: string | null
  colorCodes: string[]
  materialCodes: string[]
  heightCm: number | null
  genderTarget: GenderTarget | null
  remainingKeyword: string
  from: 'rule' | 'cache' | 'ai' | 'none'
  /** 実際に絞り込みに足した項目（category / color / material / height / gender） */
  applied: string[]
}

export type SearchResponse = Page<ItemSummary> & { totalApprox: number; normalized: Normalized | null; demandRecorded: boolean }

// ---------- いいね・保存（api-design.md 4.5） ----------

/** どの画面から押したか */
export type ReactionSource = 'search' | 'feed' | 'detail'

// ---------- 需要（api-design.md 4.7） ----------

export type MaterialCount = { code: string; nameJa: string; peopleCount: number }

/** 需要の 1 行。3 人未満なら peopleCount・budgetCenter・growth は null（「少数」） */
export type DemandGenre = {
  rank: number
  previousRank: number | null
  label: string
  category: CodeName
  color: CodeName | null
  heightBucket: number | null
  genderTarget: GenderTarget | null
  peopleCount: number | null
  peopleLabel: string
  budgetCenter: number | null
  conditionMin: number | null
  materialBreakdown: MaterialCount[]
  matchesMe?: boolean
  growth: { percent: number | null; trend: 'up' | 'flat' | 'down' | null; isNew: boolean } | null
  growthRank?: number
}

export type RankingsResponse = {
  snapshotAt: string | null
  sort: 'people' | 'growth'
  growthBase: '7d' | '24h'
  baseSnapshotAt: string | null
  items: DemandGenre[]
}

/** GET /api/demand/map（出品者向けの需要マップ）。人数の言葉・品薄・色の濃さはサーバーが決める（3 人未満は「少数」） */
export type DemandMapDim = 'color' | 'height'
export type DemandMapColumn = { code: string; label: string; hex: string | null }
export type DemandMapCell = {
  column: string
  peopleCount: number | null
  peopleLabel: string | null
  listedCount: number
  budgetCenter: number | null
  level: 0 | 1 | 2 | 3 | 4
  short: boolean
}
export type DemandMapRow = { category: CodeName; peopleCount: number | null; peopleLabel: string; cells: DemandMapCell[] }
export type DemandMapResponse = {
  dim: DemandMapDim
  gender: 'mens' | 'womens' | null
  columns: DemandMapColumn[]
  rows: DemandMapRow[]
}

export type LikelyItem = { genre: DemandGenre; message: string; myStandbyItems: { id: string; title: string }[] }

export type LikelyItemsResponse = {
  heightBucket: number | null
  genderTarget: GenderTarget | null
  items: LikelyItem[]
  reason?: 'HEIGHT_NOT_SET'
}

// ---------- 値下げ交渉・価格提案（段階 2） ----------

/** none = 値下げ交渉を受け付けない / ok = 受け付ける（下限があれば「〇円まで」） */
export type PriceNegotiation = 'none' | 'ok'

/** GET /api/items/{itemId}/price-suggestion */
export type PriceSuggestion = {
  itemId: string
  action: 'lower' | 'raise' | 'keep'
  currentPrice: number
  suggestedPrice: number
  timing: string | null
  reasons: { key: string; label: string; value: string }[]
  message: string
  messageSource: 'ai' | 'template'
  confidence: 'high' | 'medium' | 'low'
  genre: string
}

/** 動画フィードの 1 件（GET /api/feed/videos の items） */
export type FeedItem = {
  id: string
  title: string
  price: number
  brand: string | null
  sizeLabel: string | null
  genderTarget: GenderTarget
  fitHeight: { min: number; max: number } | null
  video: { url: string; durationSec: number | null }
  posterUrl: string | null
  seller: { displayName: string }
  likeCount: number
  likedByMe: boolean
  savedByMe: boolean
  /** 「コメント」ボタンの数：人が書いた・消していないコメント（質問 ＋ 返信）。AI の回答は数えない */
  commentCount: number
  /** 見ている人の身長が、合う身長の幅 ±5cm に入る */
  fitsMe: boolean
  /** 探している人（「8人」か「少数」）。いなければ null */
  demandPeopleLabel: string | null
  listedAt: string
}

// ---------- 公開の「質問・コメント」（api-design.md 4.13） ----------

/** コメント 1 件。名前は表示名だけ。消したコメントは body・author が null（返信が残っているときだけ一覧に出る） */
export type ItemComment = {
  id: string
  authorKind: 'buyer' | 'seller' | 'ai'
  author: { displayName: string } | null
  body: string | null
  deleted: boolean
  createdAt: string
  mine: boolean
  canDelete: boolean
  /** いいねの数と、自分がいいねしているか（AI の回答・消したコメントはいつも 0・false） */
  likeCount: number
  likedByMe: boolean
  /** 質問への返信（出品者の返信・AI の回答など。古い順）。返信そのものにはない */
  replies?: ItemComment[]
}

export type CommentPage = Page<ItemComment> & { count: number }

export type CommentPostResponse = { comment: ItemComment; aiAnswer: ItemComment | null }

// ---------- 需要の見える化（2026-11-01） ----------

/** GET /api/users/me/demand-highlight（ホームの「あなた向けの需要（出品のお誘い）」）。出せるものがなければ genre は null */
export type DemandHighlight = {
  genre: DemandGenre | null
  message?: string
  reason?: 'history' | 'body' | 'top'
}

/** GET /api/demand/seekers（出品フォーム）。3 人未満なら peopleCount は null、0 人なら peopleLabel も null */
export type Seekers = { peopleCount: number | null; peopleLabel: string | null; budgetCenter: number | null }

/** PUT /api/items/{itemId}/like */
export type LikeResponse = { liked: boolean; likeCount: number; countedAsDemand?: boolean }

/** GET /api/demand/price-insight の 1 点（価格と、その価格に予算が届く人。1〜2 人は people = null・label = 「少数」） */
export type ReachPoint = { price: number; people: number | null; label: string }
/** 1 日分（過去は people・label、見通しは value も） */
export type DayPoint = { date: string; people: number | null; value: number | null; label: string }
export type PriceStrategy = {
  key: 'fast' | 'balanced' | 'high'
  label: string
  price: number
  reachPeople: number | null
  reachLabel: string
  ease: string
  note: string
}
/** GET /api/demand/price-insight（出品フォームの価格のグラフと 3 つの作戦） */
export type PriceInsight = {
  peopleCount: number | null
  peopleLabel: string | null
  budget: {
    available: boolean
    reason?: 'few_people' | 'few_budgets'
    budgetPeople: number | null
    center: number | null
    points: ReachPoint[]
    entered: ReachPoint | null
  }
  outlook: {
    available: boolean
    reason?: 'few_people'
    days: DayPoint[]
    forecast: DayPoint[]
    trend?: 'up' | 'flat' | 'down'
    summary?: string
    note: string
  }
  rivals: { count: number; priceMedian: number | null }
  strategies: PriceStrategy[]
}

/** 支払い方法。'mock' は 015 より前の取引の値（新しい購入では使わない） */
export type PaymentMethod = 'mock' | 'card' | 'konbini' | 'balance'

/** 売上金の出入り 1 件。amount は常に正で、符号は kind（sale は +、purchase は −） */
export type BalanceEntry = {
  transactionId: string
  kind: 'sale' | 'purchase'
  amount: number
  itemTitle: string
  at: string
}

/** GET /users/me/balance */
export type BalanceResponse = { balance: number; history: BalanceEntry[] }

// ---------- 出品の分析（api-design.md 4.17。2026-11-02） ----------

export type InsightAdvice = { code: string; level: 'good' | 'warn' | 'info'; text: string }
export type InsightChange = { current: number; previous: number }
/** 探している人（3 人未満は人数を出さず「少数」。trend は両方 3 人未満なら null） */
export type InsightSeekers = {
  count: number | null
  label: string | null
  previousLabel: string | null
  trend: 'up' | 'flat' | 'down' | null
}

export type InsightsOverview = {
  dates: string[]
  totals: { views: InsightChange; likes: InsightChange; saves: InsightChange; seekers: InsightSeekers }
  items: {
    id: string
    title: string
    price: number
    thumbnailUrl: string | null
    viewsDaily: number[]
    views7: number
    seekers: InsightSeekers
    advice: InsightAdvice
  }[]
}

export type ItemInsights = {
  id: string
  title: string
  status: 'listed' | 'sold'
  thumbnailUrl: string | null
  listedAt: string | null
  listedDays: number
  days: { date: string; views: number; likes: number; saves: number }[]
  views: InsightChange
  likes: InsightChange
  saves: InsightChange
  seekers: InsightSeekers
  price: {
    price: number
    budgetCenter: number | null
    vsBudgetPercent: number | null
    referencePrice: number | null
    vsReferencePercent: number | null
  }
  priceInsight: PriceInsight
  sellTiming: { rising: boolean; message: string }
  advice: InsightAdvice[]
}

/** GET /api/demand/index（ホームの「需要インデックス」）。people は 3 人未満なら null（collecting = true の「集計中」） */
export type DemandIndexResponse = {
  people: number | null
  collecting: boolean
  prevPeople: number | null
  changeRate: number | null
  series: { date: string; people: number }[]
  topGenres: { label: string; peopleLabel: string }[]
  asOf: string
}
