package pickup

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// ホームの「ピックアップ」（GET /api/home/pickups。2026-11-09）：
// 需要（探している人）から自動で作る「テーマ」ごとの、横にスクロールする商品の行。
// 出品者が「ピックアップに載せる」を押した商品は、カテゴリが合う行にだけ「PR」付きで 1 つ混ざる（無料・30 日）。

// 行の種類（kind）。画面は kind では見た目を変えず、文言（eyebrow・title）をそのまま出す。
const (
	KindHot      = "hot"      // いま探されている（人数の多いジャンル）
	KindGrowth   = "growth"   // 探す人が増えている（急上昇）
	KindBudget   = "budget"   // 予算の中心がわかるジャンル
	KindPersonal = "personal" // あなたの好みに近い（ログイン中だけ）
)

// Card は行の中の商品 1 つ。
type Card struct {
	ID           uuid.UUID `json:"id"`
	Title        string    `json:"title"`
	Price        int       `json:"price"`
	Brand        *string   `json:"brand"` // なければ null（画面は「ノーブランド」）
	CategoryName string    `json:"categoryName"`
	ThumbnailURL *string   `json:"thumbnailUrl"`
	// DemandPeopleLabel は「12人」。探している人が 3 人未満なら null（画面は出さない）
	DemandPeopleLabel *string `json:"demandPeopleLabel"`
	// Promoted は出品者が「ピックアップに載せる」にした商品（画面は「PR」を出す。広告だとわかるようにするため必須）
	Promoted bool `json:"promoted"`
}

// Row はホームの 1 行。
type Row struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Eyebrow  string  `json:"eyebrow"`
	Title    string  `json:"title"`
	MoreLink *string `json:"moreLink"` // 「すべて見る」の行き先（アプリの中の URL）。なければ null
	Items    []Card  `json:"items"`
}

// Pickups は GET /api/home/pickups のレスポンス。出せる行がなければ rows は空の配列。
type Pickups struct {
	Rows []Row     `json:"rows"`
	AsOf time.Time `json:"asOf"`
}

// ItemRow は repository が返す商品（URL にする前）。
type ItemRow struct {
	ID            uuid.UUID
	Title         string
	Price         int
	Brand         *string
	CategoryCode  string
	CategoryName  string
	ParentCode    *string
	ListedAt      time.Time
	ThumbnailPath string
}

// ThemeQuery は 1 つのテーマの商品の絞り込み。nil の項目は使わない。
type ThemeQuery struct {
	ViewerID *uuid.UUID
	Category string
	Color    *string
	Gender   *string // mens / womens（男女兼用の商品も一緒に出す）
	Height   *int
	PriceMin *int
	PriceMax *int
	Limit    int
}

// ---- 掲載（PR 枠）----

// PromotionStatus は GET・PUT・DELETE /api/items/{itemId}/promotion のレスポンス（出品者本人だけ）。
type PromotionStatus struct {
	Active    bool       `json:"active"`
	StartedAt *time.Time `json:"startedAt"`
	EndsAt    *time.Time `json:"endsAt"`
	// DaysLeft は残りの日数（切り捨て。掲載中でないなら null）。0 は「あと 1 日未満」
	DaysLeft *int `json:"daysLeft"`
	// ActiveCount は出品者の掲載中の数。Limit が上限、DurationDays が掲載の日数
	ActiveCount  int `json:"activeCount"`
	Limit        int `json:"limit"`
	DurationDays int `json:"durationDays"`
	// CanStart はいま「載せる」を押せるか（出品中で、掲載中でなく、上限に達していない）。押せないときの理由は Reason
	CanStart bool    `json:"canStart"`
	Reason   *string `json:"reason"` // not_listed / limit_reached。押せるとき・掲載中は null
}

// Promotion は DB から読んだ掲載の行。
type Promotion struct {
	ItemID    uuid.UUID
	SellerID  uuid.UUID
	StartedAt time.Time
	EndsAt    time.Time
}

// PromotionTarget は掲載の対象にしたい商品の持ち主・状態。
type PromotionTarget struct {
	SellerID uuid.UUID
	Status   string
	Hidden   bool
}

var (
	// ErrNotFound は商品がない・自分の商品ではない（→ 404。他人の商品があることも教えない）。
	ErrNotFound = errors.New("not found")
	// ErrNotRegistered は Firebase にはログインしたが、まだ POST /auth/register していないこと（→ 403）。
	ErrNotRegistered = errors.New("user not registered")
	// ErrNotListed は出品中でない商品を載せようとしたこと（→ 409）。
	ErrNotListed = errors.New("item not listed")
	// ErrLimitReached は出品者の掲載中の数が上限に達していること（→ 409）。
	ErrLimitReached = errors.New("promotion limit reached")
)
