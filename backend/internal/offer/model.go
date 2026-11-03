// Package offer は値下げ交渉（買い手 → 出品者の値段の提案）の持ち主。テーブルは price_offers。
// 出品者が承認すると、その買い手だけが 48 時間、提案の値段で買える。購入（transaction）は、商品を sold にしたあとに
// Redeem を呼んで「承認済みの提案の値段」を受け取る（依存の向きは transaction → offer。architecture.md）。
// 期限切れは行を変えず、読むときと購入のときに now() と比べる（バックグラウンドの処理は持たない）。
package offer

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// 提案の状態（db-design.md 1.13。DB の CHECK 制約と同じ）。API には、期限切れの承認済みを expired として返す。
const (
	StatusPending   = "pending"   // 返事待ち
	StatusApproved  = "approved"  // 承認（expires_at まで、その値段で買える）
	StatusDeclined  = "declined"  // お断り
	StatusPurchased = "purchased" // この提案の値段で買われた
	StatusClosed    = "closed"    // 商品が別の人に買われたなどで終了
	StatusExpired   = "expired"   // （API だけ）承認されたが 48 時間が過ぎた
)

const (
	DirectionBuyerToSeller   = "buyer_to_seller"
	DirectionSellerToSeekers = "seller_to_seekers"
)

// きまり（requirements.md「値下げ交渉の決定事項」）。
const (
	MinPercent    = 50  // 出品価格の 50% 以上
	MinPrice      = 300 // 取引の価格の下限（DB の CHECK 制約と同じ）
	ValidHours    = 48  // 承認してから買える時間
	MaxMessageLen = 100 // ひとことの上限（文字数）
	receivedLimit = 50  // 「届いた交渉」の最大件数
)

var (
	ErrNotRegistered = errors.New("user not registered")
	ErrNotFound      = errors.New("not found")
	ErrForbidden     = errors.New("forbidden")
)

// ConflictError は 409（Status が 0 以外ならそのステータス。429 など）で返すエラー。Fields は画面に渡す追加の値（availableAt など）。
type ConflictError struct {
	Code, Message string
	Status        int
	Fields        map[string]string
}

func (e *ConflictError) Error() string { return e.Code }

var (
	errOwnItem         = &ConflictError{Code: "CANNOT_OFFER_ON_OWN_ITEM", Message: "自分の商品には値下げ交渉できません"}
	errNotAvailable    = &ConflictError{Code: "ITEM_NOT_AVAILABLE", Message: "この商品は今は値下げ交渉できません"}
	errNotAccepting    = &ConflictError{Code: "NEGOTIATION_NOT_ACCEPTED", Message: "この商品は値下げ交渉を受け付けていません"}
	errNotPending      = &ConflictError{Code: "OFFER_NOT_PENDING", Message: "この交渉にはすでに返事をしています"}
	errCannotNegotiate = &ConflictError{Code: "PRICE_TOO_LOW_TO_NEGOTIATE", Message: "この価格の商品は値下げ交渉できません"}
)

// ValidationError は 400 で返す、入力の間違い（項目名 → 理由）。
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "validation error" }

// MinOfferPrice は出品価格 listing に対して出せる最低の値段（半額を切り上げ、取引の下限 300 円以上）。
// 出せる値段は MinOfferPrice(listing) 以上 listing 未満。listing が小さくて空の範囲なら ok は false。
func MinOfferPrice(listing int) (min int, ok bool) {
	min = (listing*MinPercent + 99) / 100 // 切り上げ
	if min < MinPrice {
		min = MinPrice
	}
	return min, min < listing
}

// PostInput は POST /items/{itemId}/offers の入力。
type PostInput struct {
	Price   *int    `json:"price"`
	Message *string `json:"message"`
}

// Party は提案の買い手。出品者にだけ見せる（通知には入れない）。
type Party struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"displayName"`
}

// Offer は API の提案 1 件。Buyer は出品者が見るときだけ入る。
type Offer struct {
	ID           uuid.UUID  `json:"id"`
	ItemID       uuid.UUID  `json:"itemId"`
	ItemTitle    string     `json:"itemTitle"`
	ThumbnailURL *string    `json:"thumbnailUrl"`
	Status       string     `json:"status"` // pending / approved / declined / purchased / closed / expired
	Price        int        `json:"price"`
	ListingPrice int        `json:"listingPrice"` // 提案したときの出品価格
	Message      string     `json:"message"`
	MyRole       string     `json:"myRole"`    // buyer / seller
	Direction    string     `json:"direction"` // buyer_to_seller（値下げ交渉）/ seller_to_seekers（出品者から「探している人」へのオファー。買い手には出品者の名前は見せない）
	Buyer        *Party     `json:"buyer"`
	RespondedAt  *time.Time `json:"respondedAt"`
	ExpiresAt    *time.Time `json:"expiresAt"` // 承認されたときだけ
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// Record は repository が返す提案 1 件（状態は DB の値のまま）。
type Record struct {
	ID            uuid.UUID
	ItemID        uuid.UUID
	BuyerID       uuid.UUID
	SellerID      uuid.UUID
	Direction     string
	ListingPrice  int
	Price         int
	Message       string
	Status        string
	RespondedAt   *time.Time
	ExpiresAt     *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	ItemTitle     string
	ItemStatus    string
	ThumbnailPath string
	BuyerName     string
}

// ItemRecord は提案の前に読む商品。
type ItemRecord struct {
	ID           uuid.UUID
	SellerID     uuid.UUID
	Status       string
	Hidden       bool
	Title        string
	Price        *int
	Negotiable   bool // price_negotiation = 'ok'
	CategoryCode string
	ColorCode    *string
	MaterialCode *string
	GenderTarget string
	FitHeightMin *int
	FitHeightMax *int
}

// EffectiveStatus は、期限を now と比べた API 用の状態（承認されて期限が過ぎていれば expired）。
func EffectiveStatus(status string, expiresAt *time.Time, now time.Time) string {
	if status == StatusApproved && expiresAt != nil && !expiresAt.After(now) {
		return StatusExpired
	}
	return status
}
