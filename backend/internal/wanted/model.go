// Package wanted は「探してます」投稿（wanted_posts）の持ち主（2026-11-01。requirements.md「探してます投稿の決定事項」、
// api-design.md 4.14）。買い手が「こういう服を探しています」と条件・予算・ひとことを公開で書き、
// それが需要（search_events の wanted_post）になって、持っていそうな人の出品を後押しする（需要が出品を生む）。
//
//   - だれでも読めるが、書いた人の名前・ID は外に出さない（本人には「自分の投稿」とだけわかる）
//   - ひとことの連絡先・URL は、コメントと同じ決まったルール（comment.ContainsContact）で止める。Gemini は使わない
//   - 30 日で期限切れ。書いた人は閉じられる。受付中は 1 人 5 件まで・新しい投稿は 1 日 10 件まで
//   - 投稿のリクエストの中で（応答の前に）、需要ログを書き、「このアプリで似た服を買った人」に知らせる
//     （Cloud Run は応答のあと CPU を絞るので goroutine は使わない）
//   - 商品が新しく出品されたら、条件の合う投稿の書き手に知らせる（item → WantedMatcher。usecase の NotifyWantedMatches）
//
// 依存の向きは wanted → item, demand, notification, comment（どれも wanted を import しない）。
package wanted

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// 決まりごとの数（requirements.md の決定事項と同じ）。
const (
	maxNoteLength     = 100                 // ひとことの上限（DB の CHECK と同じ）
	maxSizeLength     = 20                  // サイズ表記の上限（DB と同じ）
	maxColors         = 17                  // 色の数の上限（DB と同じ）
	maxOpenPerUser    = 5                   // 受付中の投稿は 1 人 5 件まで
	maxNewPerDay      = 10                  // 新しい投稿は 1 人 1 日（日本時間）10 件まで
	postLifetime      = 30 * 24 * time.Hour // 30 日で期限切れ
	maxOwnerNotices   = 50                  // 1 回の投稿で知らせる「似た服を買った人」は 50 人まで
	maxMatchNotices   = 50                  // 1 回の出品で知らせる「探してますの書き手」は 50 人まで
	defaultLimit      = 20
	maxLimit          = 50
	minBudget         = 300
	maxBudget         = 9_999_999
	minHeight         = 100
	maxHeight         = 230
	minPeopleToShow   = 3 // k = 3（demand と同じ）。知らせた人数も 3 人未満は「少数」
	noticeTitleLength = 24
)

// 対象（gender_target）。
var genderTargets = map[string]string{"mens": "メンズ", "womens": "レディース", "unisex": "男女兼用"}

// 投稿の状態（JSON の status）。DB は open / closed だけで、期限切れは読むときに決める。
const (
	StatusOpen    = "open"
	StatusClosed  = "closed"
	StatusExpired = "expired"
)

// CodeName はマスタのコードと日本語名。
type CodeName struct {
	Code   string `json:"code"`
	NameJa string `json:"nameJa"`
}

// Post は投稿 1 件（api-design.md 4.14）。書いた人の名前・ID は入れない。
type Post struct {
	ID           uuid.UUID  `json:"id"`
	Label        string     `json:"label"` // 「ブラック・ネイビー／ジャケット／170cm前後／メンズ」
	Category     CodeName   `json:"category"`
	Colors       []CodeName `json:"colors"`
	GenderTarget *string    `json:"genderTarget"` // null は「どちらでも」
	HeightCm     *int       `json:"heightCm"`
	SizeLabel    *string    `json:"sizeLabel"`
	BudgetMax    *int       `json:"budgetMax"`
	Note         string     `json:"note"`
	Status       string     `json:"status"` // open / closed / expired
	CreatedAt    time.Time  `json:"createdAt"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	// SeekersLabel は「同じ条件を探している人」（書いた本人も入る）。3 人未満は「少数」、0 人なら null
	SeekersLabel *string `json:"seekersLabel"`
	SeekersCount *int    `json:"seekersCount"` // 3 人以上のときだけ
	Mine         bool    `json:"mine"`         // 見ている人が書いたか（本人にだけ true）
}

// ListResult は一覧のレスポンス。
type ListResult struct {
	Items      []Post  `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// CreateInput は POST /api/wanted-posts の入力。
type CreateInput struct {
	CategoryCode *string  `json:"categoryCode"`
	ColorCodes   []string `json:"colorCodes"`
	GenderTarget *string  `json:"genderTarget"` // mens / womens / unisex。省略は「どちらでも」
	HeightCm     *int     `json:"heightCm"`
	SizeLabel    *string  `json:"sizeLabel"`
	BudgetMax    *int     `json:"budgetMax"`
	Note         *string  `json:"note"`
}

// CreateResult は POST のレスポンス。
type CreateResult struct {
	Post Post `json:"post"`
	// NotifiedLabel は「似た服を買った人」に知らせた人数（3 人未満は「少数」、0 人なら null）。だれかは出さない
	NotifiedLabel *string `json:"notifiedLabel"`
}

// Record は repository が返す投稿 1 件。
type Record struct {
	ID           uuid.UUID
	AuthorID     uuid.UUID
	CategoryCode string
	CategoryName string
	ColorCodes   []string
	ColorNames   []string
	GenderTarget *string
	HeightCm     *int
	SizeLabel    *string
	BudgetMax    *int
	Note         string
	Status       string // open / closed
	ExpiresAt    time.Time
	CreatedAt    time.Time
	Seekers      int // 正確な人数（外に出す前に k = 3 を通す）
}

// NewRecord は入れる投稿。
type NewRecord struct {
	AuthorID     uuid.UUID
	CategoryCode string
	ColorCodes   []string
	GenderTarget *string
	HeightCm     *int
	SizeLabel    *string
	BudgetMax    *int
	Note         string
	ExpiresAt    time.Time
}

// Category はカテゴリのマスタ。
type Category struct {
	Code       string
	ParentCode *string
	NameJa     string
}

// Masters は入力の確かめに使うマスタ。
type Masters struct {
	Categories map[string]Category
	Colors     map[string]string // code → 日本語名
}

// OwnerQuery は「似た服を買った人」を探す条件。
type OwnerQuery struct {
	PostID       uuid.UUID
	AuthorID     uuid.UUID
	CategoryCode string
	ColorCodes   []string
	GenderTarget *string
	DayStart     time.Time // 日本時間の今日の 0 時（1 人 1 日 1 件まで）
	Limit        int
}

// Owner は似た服を買った人 1 人と、その人が買った商品。
type Owner struct {
	UserID       uuid.UUID
	ItemID       uuid.UUID
	Title        string
	CategoryCode string
	ColorCode    *string
	GenderTarget string
	FitHeightMin *int
	FitHeightMax *int
}

// MatchQuery は新しく出品された商品に合う投稿を探す条件。
type MatchQuery struct {
	SellerID     uuid.UUID
	CategoryCode string
	ColorCode    *string
	GenderTarget string
	FitHeightMin *int
	FitHeightMax *int
	Price        int
	Limit        int
}

// Match は合った投稿と書いた人。
type Match struct {
	PostID   uuid.UUID
	AuthorID uuid.UUID
}

// Cursor は一覧の続きの位置（新しい順）。
type Cursor struct {
	CreatedAt time.Time `json:"at"`
	ID        uuid.UUID `json:"id"`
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
	if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil || c.CreatedAt.IsZero() {
		return Cursor{}, errors.New("invalid cursor")
	}
	return c, nil
}

// エラー（handler が HTTP のステータスに置きかえる）。
var (
	ErrNotRegistered = errors.New("user not registered")
	ErrNotFound      = errors.New("not found")
	// ErrTooManyOpen は受付中が 5 件ある（409 TOO_MANY_OPEN_POSTS）。
	ErrTooManyOpen = errors.New("too many open wanted posts")
	// ErrDailyLimit は今日もう 10 件書いた（429 RATE_LIMITED）。
	ErrDailyLimit = errors.New("too many wanted posts today")
)

// ValidationError は入力の間違い（400）。Fields は「項目名 → 理由」。
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation error" }

// RejectedError はひとこと・サイズに連絡先・URL があって止めた（422 WANTED_POST_REJECTED）。
type RejectedError struct {
	Field   string // note / sizeLabel
	Message string
}

func (e *RejectedError) Error() string { return "wanted post rejected: " + e.Field }
