// Package transaction は購入（疑似決済）と取引（発送 → 受取評価 → 出品者評価 → 完了）の持ち主。
// テーブルは transactions と reviews。商品を sold にするのは item、通知を入れるのは notification に頼む
// （依存の向きは transaction → item, notification。architecture.md）。
package transaction

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/shipping"
)

// 取引の状態（db-design.md 1.12。DB の CHECK 制約と同じ）。
const (
	StatusPurchased = "purchased" // 購入された → 出品者が発送する
	StatusShipped   = "shipped"   // 発送された → 買い手が受け取って評価する
	StatusReceived  = "received"  // 買い手が受取評価をした → 出品者が評価する
	StatusCompleted = "completed" // 出品者も評価した → 取引完了
)

// 立場。
const (
	RoleBuyer  = "buyer"
	RoleSeller = "seller"
)

// 次にすること（api-design.md 4.9 の nextAction）。
const (
	ActionShip                = "ship"                   // 出品者：発送する
	ActionWaitForShipping     = "wait_for_shipping"      // 買い手：発送を待つ
	ActionReceiveAndReview    = "receive_and_review"     // 買い手：受け取って出品者を評価する
	ActionWaitForReceive      = "wait_for_receive"       // 出品者：受取評価を待つ
	ActionSellerReview        = "seller_review"          // 出品者：買い手を評価する
	ActionWaitForSellerReview = "wait_for_seller_review" // 買い手：出品者の評価を待つ
	ActionNone                = "none"                   // 取引完了
)

// 支払い方法（db-design.md 1.12。DB の CHECK 制約と同じ。どれも疑似決済で、実際のお金は動かない）。
const (
	PaymentCard    = "card"    // クレジットカード（デモの固定カード）
	PaymentKonbini = "konbini" // コンビニ払い（すぐ支払い済みになる）
	PaymentBalance = "balance" // 売上金で払う
	// PaymentMock は 015 より前の取引の値（新しい購入では使わない。入力で "mock" が来たら card として扱う）。
	PaymentMock = "mock"
)

// 評価（requirements.md「取引の評価」：良い・普通・悪いの 3 段階。006 のマイグレーション）。
var ratings = []string{"good", "normal", "bad"}

const maxCommentLength = 300 // reviews.comment の上限（DB の CHECK 制約と同じ）

// Party は取引の相手（名前だけ）。
type Party struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"displayName"`
}

// ItemSummary は取引の中の商品（api-design.md の ItemSummary の一部。価格は取引の価格）。
type ItemSummary struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	Price        int        `json:"price"`
	Status       string     `json:"status"`
	ThumbnailURL *string    `json:"thumbnailUrl"`
	ListedAt     *time.Time `json:"listedAt"`
}

// Transaction は取引（api-design.md 4.9 の Transaction）。MyRole・NextAction は見ている人によって変わる。
type Transaction struct {
	ID               uuid.UUID   `json:"id"`
	Status           string      `json:"status"`
	Price            int         `json:"price"`
	ShippingMethod   string      `json:"shippingMethod"`
	PaymentMethod    string      `json:"paymentMethod"`
	Item             ItemSummary `json:"item"`
	Buyer            Party       `json:"buyer"`
	Seller           Party       `json:"seller"`
	PurchasedAt      time.Time   `json:"purchasedAt"`
	ShippedAt        *time.Time  `json:"shippedAt"`
	ReceivedAt       *time.Time  `json:"receivedAt"`
	SellerReviewedAt *time.Time  `json:"sellerReviewedAt"`
	CompletedAt      *time.Time  `json:"completedAt"`
	MyRole           string      `json:"myRole"`
	NextAction       string      `json:"nextAction"`
	// Shipping は運送会社・追跡番号・到着の目安・目安のタイムライン（api-design.md 4.9）。view が作る。
	Shipping Shipping `json:"shipping"`
	// Reminder は受け取り評価の催促（api-design.md 4.9）。view が作る。
	Reminder Reminder `json:"reminder"`
}

// Record は repository が返す取引 1 件（MyRole・NextAction・サムネイルの URL はまだ）。
type Record struct {
	Transaction   Transaction
	ThumbnailPath string // 1 枚目の写真の保存場所（なければ ""）

	// 追跡番号（出品者が入れる。どちらも nil か、どちらも入っている）。
	Carrier, TrackingNumber *string
	// 両者の都道府県（到着の目安の計算にだけ使う。画面にはそのまま出さない）。
	BuyerPrefecture, SellerPrefecture *string

	// 受け取り評価の催促を送った回数と、最後に送った時刻（017）。
	ReminderCount  int
	LastReminderAt *time.Time
}

// Review は評価 1 件。
type Review struct {
	ID           uuid.UUID `json:"id"`
	Rating       string    `json:"rating"`
	Comment      string    `json:"comment"`
	ReviewerRole string    `json:"reviewerRole"`
	Reviewer     Party     `json:"reviewer"`
	CreatedAt    time.Time `json:"createdAt"`
}

// ReviewInput は POST /transactions/{txId}/receive と /seller-review の入力。
type ReviewInput struct {
	Rating  *string `json:"rating"`
	Comment *string `json:"comment"`
}

// NewReview は repository に入れてもらう評価。
type NewReview struct {
	TransactionID uuid.UUID
	ReviewerID    uuid.UUID
	RevieweeID    uuid.UUID
	ReviewerRole  string
	Rating        string
	Comment       string
}

// PurchaseInput は POST /items/{itemId}/purchase の入力。
type PurchaseInput struct {
	PaymentMethod *string `json:"paymentMethod"` // card / konbini / balance（省略か mock なら card）
}

// ListParams は GET /users/me/transactions の条件。
type ListParams struct {
	UserID    uuid.UUID
	Role      string // buyer / seller
	Completed *bool  // nil なら全部、false なら進行中だけ、true なら完了だけ
	Cursor    *Cursor
	Limit     int
}

// ListResult は GET /users/me/transactions のレスポンス。
type ListResult struct {
	Items      []Transaction `json:"items"`
	NextCursor *string       `json:"nextCursor"`
}

// Cursor は一覧の続きの位置（購入時刻の新しい順）。
type Cursor struct {
	PurchasedAt time.Time `json:"at"`
	ID          uuid.UUID `json:"id"`
}

func EncodeCursor(c Cursor) string {
	b, _ := json.Marshal(c) //nolint:errchkjson // 時刻と UUID だけなので失敗しない
	return base64.RawURLEncoding.EncodeToString(b)
}

func DecodeCursor(s string) (Cursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, err
	}
	var c Cursor
	if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil {
		return Cursor{}, errors.New("invalid cursor")
	}
	return c, nil
}

// エラー（handler が HTTP のステータスに置きかえる）。
var (
	ErrNotRegistered = errors.New("user not registered")
	ErrNotFound      = errors.New("not found")
	ErrForbidden     = errors.New("forbidden")
	// ErrAlreadyReviewed は同じ取引・同じ立場の評価がすでにある（DB の UNIQUE 制約）。
	ErrAlreadyReviewed = errors.New("already reviewed")
)

// ValidationError は入力の間違い（400）。Fields は「項目名 → 理由」。
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation error" }

// ConflictError は状態が合わない（既定は 409。Status で 429 などに変えられる）。Fields は理由の補足（催促の「いつから押せるか」など）。
type ConflictError struct {
	Code    string
	Message string
	Status  int
	Fields  map[string]string
}

func (e *ConflictError) Error() string { return e.Code }

var (
	errItemNotAvailable    = &ConflictError{Code: "ITEM_NOT_AVAILABLE", Message: "この商品は売り切れです"}
	errCannotBuyOwnItem    = &ConflictError{Code: "CANNOT_BUY_OWN_ITEM", Message: "自分の商品は購入できません"}
	errInvalidState        = &ConflictError{Code: "INVALID_TRANSACTION_STATE", Message: "取引の状態が変わっています。画面を読み込み直してください"}
	errInsufficientBalance = &ConflictError{Code: "INSUFFICIENT_BALANCE", Message: "売上金が足りません"}
)

// ShipInput は POST /transactions/{txId}/ship の入力（省略できる。運送会社と追跡番号は 2 つそろえて送る）。
type ShipInput struct {
	Carrier        *string `json:"carrier"`
	TrackingNumber *string `json:"trackingNumber"`
}

// TrackingInput は PUT /transactions/{txId}/tracking の入力（2 つとも必須）。
type TrackingInput struct {
	Carrier        *string `json:"carrier"`
	TrackingNumber *string `json:"trackingNumber"`
}

// Shipping は取引の配送情報（api-design.md 4.9 の shipping）。
type Shipping struct {
	Carrier           *string        `json:"carrier"`
	CarrierName       *string        `json:"carrierName"`
	TrackingNumber    *string        `json:"trackingNumber"`
	TrackingURL       *string        `json:"trackingUrl"`       // 公式の追跡ページ（その他は nil）
	TrackingPrefilled bool           `json:"trackingPrefilled"` // true なら URL に番号が入っている。false なら番号のコピーが必要
	ETA               ETAInfo        `json:"eta"`
	Timeline          []shippingStep `json:"timeline"`
}

type shippingStep = shipping.Step

// ETAInfo は到着の目安。実際の到着日ではない。
type ETAInfo struct {
	MinDays    int        `json:"minDays"`
	MaxDays    int        `json:"maxDays"`
	EarliestAt *time.Time `json:"earliestAt"` // 発送前は nil
	LatestAt   *time.Time `json:"latestAt"`
	// Basis は "prefecture"（両方の都道府県から計算）か "generic"（どちらかが未設定で一般的な目安）。
	Basis string `json:"basis"`
	// MyPrefectureMissing は見ている人が都道府県を設定していないこと（画面が設定をすすめる）。
	MyPrefectureMissing bool `json:"myPrefectureMissing"`
}

// 売上金の出入りの種類。
const (
	HistorySale     = "sale"     // + 完了した売上
	HistoryPurchase = "purchase" // − 売上金で払った購入
)

// BalanceEntry は売上金の出入り 1 件（api-design.md 4.9）。Amount は常に正で、符号は Kind で決まる。
type BalanceEntry struct {
	TransactionID uuid.UUID `json:"transactionId"`
	Kind          string    `json:"kind"`
	Amount        int       `json:"amount"`
	ItemTitle     string    `json:"itemTitle"`
	At            time.Time `json:"at"`
}

// Balance は GET /users/me/balance のレスポンス。
type Balance struct {
	Balance int            `json:"balance"`
	History []BalanceEntry `json:"history"`
}

const balanceHistoryLimit = 30
