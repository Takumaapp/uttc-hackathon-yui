// Package comment は公開の「質問・コメント」（item_comments・item_comment_reports）の持ち主。
// 商品ページと動画フィードに出る、みんなに見えるコメント（requirements.md「試作レビューからの追加」、api-design.md 4.13）。
//
//   - 投稿の前に、まず決まったルール（正規表現。moderation.go）で、連絡先・外部での取引の誘い・値下げのお願い・乱暴な言葉を止める。
//     ルールで止まらなかったものは、必要なときだけ AI（Gemini）にも確かめてもらう（AIChecker。ai モジュールが満たす）。
//     AI が失敗したら、ルールの結果だけで通す（AI が止まっていても、みんなが投稿できなくならないように）
//   - 買い手の質問には、商品のデータだけで答えられるときに AI がすぐ答える（「AIの回答」。DM の自動回答と同じ考え方）。
//     チェックと回答は 1 回の Gemini の呼び出しでまとめて行い、投稿のリクエストの中で終える
//     （Cloud Run は応答のあと CPU をほぼ止めるので、裏の goroutine では答えない。internal/dm/ai.go と同じ理由）
//   - 通知・需要ログは notification・demand に頼む（依存の向きは comment → notification, demand）
package comment

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// 決まりごとの数。
const (
	maxBodyLength     = 300 // 本文の上限（DB の CHECK 制約と同じ）
	maxReasonLength   = 200 // 通報の理由の上限（DB と同じ）
	postsPerHour      = 20  // 1 人 1 時間に書けるコメントの数（使いすぎ・荒らし防止）
	defaultLimit      = 20  // 一覧の既定の件数（質問の数）
	maxLimit          = 50
	notifyTitleLength = 40 // 通知の本文に入れる商品名の長さ
	notifyBodyLength  = 60 // 通知の本文に入れるコメントの長さ
)

// 書いた人の種類（JSON の authorKind）。DB では user / ai だけを持ち、出品者かどうかは商品の出品者と比べて決める。
const (
	KindBuyer  = "buyer"  // 出品者以外の人（買いたい人）
	KindSeller = "seller" // その商品の出品者
	KindAI     = "ai"     // AI の回答
)

// DB の author_kind。
const (
	authorUser = "user"
	authorAI   = "ai"
)

// Author は書いた人（表示名だけ。身長・性別・ID などは出さない）。AI の回答は null。
type Author struct {
	DisplayName string `json:"displayName"`
}

// Comment はコメント 1 件（api-design.md 4.13）。
type Comment struct {
	ID         uuid.UUID `json:"id"`
	AuthorKind string    `json:"authorKind"` // buyer / seller / ai
	Author     *Author   `json:"author"`     // AI・消したコメントは null
	Body       *string   `json:"body"`       // 消したコメントは null（画面は「削除されたコメント」と出す）
	Deleted    bool      `json:"deleted"`
	CreatedAt  time.Time `json:"createdAt"`
	Mine       bool      `json:"mine"`      // 見ている人が書いたものか
	CanDelete  bool      `json:"canDelete"` // 見ている人が消せるか（書いた人・その商品の出品者）
	// LikeCount はいいねの数、LikedByMe は見ている人がいいねしているか（AI の回答・消したコメントはいつも 0・false）
	LikeCount int  `json:"likeCount"`
	LikedByMe bool `json:"likedByMe"`
	// Replies は質問への返信（出品者の返信・AI の回答など。古い順）。返信そのものには入らない（null）
	Replies []Comment `json:"replies,omitempty"`
}

// ListResult は GET /api/items/{itemId}/comments のレスポンス。
type ListResult struct {
	Items      []Comment `json:"items"` // 質問（いちばん上の段）を新しい順に。返信は中の replies
	NextCursor *string   `json:"nextCursor"`
	Count      int       `json:"count"` // 消していないコメントの数（返信・AI の回答も含む）
}

// PostInput は POST /api/items/{itemId}/comments の入力。
type PostInput struct {
	Body     *string `json:"body"`
	ParentID *string `json:"parentId"` // 返信なら質問の ID（返信への返信はできない）
	// Source はどの画面から書いたか：detail（商品詳細）/ feed（動画フィード）。需要ログに使う。省略可
	Source *string `json:"source"`
}

// PostResult は POST のレスポンス。AI が答えたときは AIAnswer に入る。
type PostResult struct {
	Comment  Comment  `json:"comment"`
	AIAnswer *Comment `json:"aiAnswer"`
}

// LikeResult は PUT・DELETE /api/comments/{commentId}/like のレスポンス。
type LikeResult struct {
	Liked     bool `json:"liked"`
	LikeCount int  `json:"likeCount"`
}

// ReportInput は POST /api/comments/{commentId}/report の入力（省略可）。
type ReportInput struct {
	Reason *string `json:"reason"`
}

// ItemFacts は AI が答えてよい材料（商品そのもののデータだけ）。dm.ItemFacts と同じ形にしてある
// （ai モジュールが dm.ItemFacts に変換して、DM の自動回答と同じ材料の作り方を使うため）。
type ItemFacts struct {
	Title, Description, Status, Category, Color, Material, Size, Brand, ShippingMethod, GenderTarget string
	Condition                                                                                        int
	Price                                                                                            *int
	FitHeightMin, FitHeightMax                                                                       *int
	PriceNegotiation                                                                                 string // none / ok
	PriceNegotiationMin                                                                              *int
}

// ItemRecord はコメントの前に読む商品。
type ItemRecord struct {
	ID       uuid.UUID
	SellerID uuid.UUID
	Status   string // listed / sold / standby / suspended
	Hidden   bool
	Facts    ItemFacts
	// 需要ログに使うジャンル
	CategoryCode string
	ColorCode    *string
	MaterialCode *string
}

// Record は repository が返すコメント 1 件。
type Record struct {
	ID         uuid.UUID
	ItemID     uuid.UUID
	ParentID   *uuid.UUID
	AuthorKind string // user / ai
	AuthorID   *uuid.UUID
	AuthorName string
	Body       string
	DeletedAt  *time.Time
	CreatedAt  time.Time
	LikeCount  int  // 一覧のときだけ入る
	LikedByMe  bool // 一覧のときだけ入る（見ている人がいいねしているか）
}

// NewRecord は入れるコメント。
type NewRecord struct {
	ItemID     uuid.UUID
	ParentID   *uuid.UUID
	AuthorKind string
	AuthorID   *uuid.UUID
	Body       string
	AIJobID    *uuid.UUID
}

// Cursor は質問の一覧の続きの位置（新しい順）。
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
	ErrForbidden     = errors.New("forbidden")
	ErrRateLimited   = errors.New("too many comments")
	// ErrCannotLikeOwn は自分のコメントにいいねしようとした（409 CANNOT_LIKE_OWN_COMMENT）。
	ErrCannotLikeOwn = errors.New("cannot like own comment")
	// ErrCannotLikeAI は AI の回答にいいねしようとした（409 CANNOT_LIKE_AI_ANSWER）。
	ErrCannotLikeAI = errors.New("cannot like ai answer")
)

// ValidationError は入力の間違い（400）。Fields は「項目名 → 理由」。
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation error" }

// 投稿を止めた理由（RejectedError.Reason。JSON の fields.body に入る）。
const (
	ReasonContact      = "contact_info"           // 連絡先・アプリの外での取引の誘い
	ReasonDiscountNG   = "discount_not_accepted"  // 値下げを受け付けない商品への値下げのお願い
	ReasonAskPrivately = "discount_ask_privately" // 値下げを相談できる商品：公開のコメントではなく、メッセージ（DM）で出品者に相談してもらう
	ReasonAbusive      = "abusive"                // 乱暴な言葉
)

// RejectedError は投稿の前のチェックで止めた（422 COMMENT_REJECTED）。Message は利用者に見せるやさしい文。
type RejectedError struct {
	Reason  string
	Message string
	By      string // rule（決まったルール）/ ai（AI の判定）
}

func (e *RejectedError) Error() string { return "comment rejected: " + e.Reason }
