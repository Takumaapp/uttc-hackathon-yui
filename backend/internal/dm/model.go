// Package dm は DM（商品ごと・買い手ごとのスレッドとメッセージ）の持ち主。テーブルは dm_threads と dm_messages。
// DM は買い手からしか始められない（requirements.md。DB の制約でも守る：db-design.md 1.14）。
// 相手への通知は notification に頼む（依存の向きは dm → notification。architecture.md）。
package dm

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// 立場。
const (
	RoleBuyer  = "buyer"
	RoleSeller = "seller"
)

const maxBodyLength = 1000 // dm_messages.body の上限（DB の CHECK 制約と同じ）

// Party は相手（名前だけ。身長・性別などは出さない）。
type Party struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"displayName"`
}

// ItemSummary はスレッドの商品（api-design.md の ItemSummary の一部）。スタンバイに戻った商品は価格が null。
type ItemSummary struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	Price        *int       `json:"price"`
	Status       string     `json:"status"`
	ThumbnailURL *string    `json:"thumbnailUrl"`
	ListedAt     *time.Time `json:"listedAt"`
}

// LastMessage は一覧に出す「最後のメッセージ」の頭の部分。
type LastMessage struct {
	Body string `json:"body"` // 先頭 lastMessagePreviewLength 文字まで
	Mine bool   `json:"mine"` // 自分が送ったものか
}

// Thread はスレッド（api-design.md 4.10 の Thread）。MyRole・Partner・UnreadCount は見ている人によって変わる。
type Thread struct {
	ID            uuid.UUID    `json:"id"`
	Item          ItemSummary  `json:"item"`
	Partner       Party        `json:"partner"`
	MyRole        string       `json:"myRole"`
	LastMessageAt time.Time    `json:"lastMessageAt"`
	LastMessage   *LastMessage `json:"lastMessage"`
	UnreadCount   int          `json:"unreadCount"`
}

// Record は repository が返すスレッド 1 件（見ている人から見た未読数・最後のメッセージは入っている）。
type Record struct {
	ID               uuid.UUID
	Item             ItemSummary // ThumbnailURL はまだ
	ThumbnailPath    string      // 1 枚目の写真の保存場所（なければ ""）
	Buyer            Party
	Seller           Party
	BuyerLastReadAt  *time.Time
	SellerLastReadAt *time.Time
	LastMessageAt    time.Time
	LastMessageBody  string // まだメッセージがなければ ""
	LastMessageMine  bool
	UnreadCount      int
}

// Message はメッセージ 1 件。
type Message struct {
	ID        uuid.UUID `json:"id"`
	SenderID  uuid.UUID `json:"senderId"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	// SenderKind は user（本人が書いた）か ai（AI の自動回答。SenderID は出品者）
	SenderKind string `json:"senderKind"`
	// EscalatedAt は買い手が「出品者本人にも聞く」を押した時刻（AI のメッセージだけ。まだなら null）
	EscalatedAt *time.Time `json:"escalatedAt"`
}

// ItemAccess は DM を始める前に確かめる商品のようす。
type ItemAccess struct {
	SellerID uuid.UUID
	// Visible は、見ている人がこの商品を見てよいか（出品中、または売り切れで自分がその取引の買い手）
	Visible bool
}

// StartInput は POST /items/{itemId}/dm-threads の入力。
type StartInput struct {
	FirstMessage *string `json:"firstMessage"`
}

// SendInput は POST /dm-threads/{threadId}/messages の入力。
type SendInput struct {
	Body *string `json:"body"`
}

// ListParams は GET /users/me/dm-threads の条件。
type ListParams struct {
	UserID uuid.UUID
	ItemID *uuid.UUID // あればその商品のスレッドだけ（追加。商品詳細の「メッセージ（N）」用）
	Cursor *Cursor
	Limit  int
}

// ListResult は GET /users/me/dm-threads のレスポンス。
type ListResult struct {
	Items      []Thread `json:"items"`
	NextCursor *string  `json:"nextCursor"`
}

// Cursor はスレッド一覧の続きの位置（最後のメッセージの新しい順）。
type Cursor struct {
	LastMessageAt time.Time `json:"at"`
	ID            uuid.UUID `json:"id"`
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

// MessageQuery は GET /dm-threads/{threadId}/messages の条件。Before と After は同時には使えない。
type MessageQuery struct {
	Before *uuid.UUID // これより古いもの（さかのぼって読む）
	After  *uuid.UUID // これより新しいもの（ポーリングで新着だけ読む）
	Limit  int
}

// MessagePage は GET /dm-threads/{threadId}/messages のレスポンス。Items はいつも古い順（チャットの上から下）。
type MessagePage struct {
	Items []Message `json:"items"`
	// NextCursor は続きがあるときのメッセージ ID。before で読んだときは「次に before に渡す ID」（いちばん古いもの）、
	// after で読んだときは「次に after に渡す ID」（いちばん新しいもの）。続きがなければ null。
	NextCursor *string `json:"nextCursor"`
}

// エラー（handler が HTTP のステータスに置きかえる）。
var (
	ErrNotRegistered = errors.New("user not registered")
	ErrNotFound      = errors.New("not found")
	// ErrSellerCannotStart は出品者が自分の商品で DM を始めようとした（403 SELLER_CANNOT_START_DM）。
	ErrSellerCannotStart = errors.New("seller cannot start dm")
	// ErrCursorNotFound は before / after に渡したメッセージがそのスレッドにない（400）。
	ErrCursorNotFound = errors.New("cursor message not found")
	// ErrOnlyBuyerCanEscalate は「出品者本人にも聞く」を買い手以外が押した（403）。
	ErrOnlyBuyerCanEscalate = errors.New("only the buyer can escalate")
	// ErrOnlyBuyerCanAsk は AI の自動回答を買い手以外が頼んだ（403）。
	ErrOnlyBuyerCanAsk = errors.New("only the buyer can ask the AI")
)

// ValidationError は入力の間違い（400）。Fields は「項目名 → 理由」。
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation error" }
