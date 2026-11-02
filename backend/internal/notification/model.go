package notification

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Notification は一覧の 1 件（GET /api/notifications）。
type Notification struct {
	ID   uuid.UUID `json:"id"`
	Type string    `json:"type"`
	// Event は取引の通知（transaction / review）の段階：purchased / shipped / tracking / received / completed。ほかの種類は ""
	Event    string          `json:"event,omitempty"`
	Title    string          `json:"title"`
	Body     string          `json:"body"`
	LinkPath *string         `json:"linkPath"`
	Payload  json.RawMessage `json:"payload"`
	// Item は通知に関わる商品（いまのタイトル）。わからなければ null
	Item *ItemRef `json:"item"`
	// ActorName は相手の表示名（質問した人・返信した出品者・DM の相手・取引の相手）。わからなければ ""
	ActorName string    `json:"actorName"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"createdAt"`
}

// ItemRef は通知に付ける商品（ID とタイトルだけ）。
type ItemRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Record は DB から読んだ通知 1 件（repository → usecase）。
type Record struct {
	ID        uuid.UUID
	Type      string
	Title     string
	Body      string
	LinkPath  *string
	Payload   []byte
	DedupeKey *string
	ReadAt    *time.Time
	CreatedAt time.Time
	ItemID    string
	ItemTitle string
	ActorName string
}

// ListParams は GET /api/notifications の条件。
type ListParams struct {
	UserID uuid.UUID
	Cursor *Cursor
	Limit  int
}

// ListResult は GET /api/notifications のレスポンス。
type ListResult struct {
	Items      []Notification `json:"items"`
	NextCursor *string        `json:"nextCursor"`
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
	if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil {
		return Cursor{}, errors.New("invalid cursor")
	}
	return c, nil
}

// ReadInput は POST /api/notifications/read の入力。ids か all のどちらか 1 つ。
type ReadInput struct {
	IDs []string `json:"ids"`
	All bool     `json:"all"`
}

// ValidationError は入力の問題（400 VALIDATION_ERROR）。
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation error" }

// ErrNotRegistered はログインしているがユーザー登録がまだ（403）。
var ErrNotRegistered = errors.New("user not registered")
