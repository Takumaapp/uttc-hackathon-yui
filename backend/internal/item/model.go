package item

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Sort は一覧の並び順。
type Sort string

const (
	SortNew       Sort = "new"        // 新着順（既定）
	SortPriceAsc  Sort = "price_asc"  // 安い順
	SortPriceDesc Sort = "price_desc" // 高い順
	SortLikes     Sort = "likes"      // いいねの多い順
)

// SearchParams は GET /api/items の検索条件（handler が入力を確かめたあとの形）。
// ポインタ・スライスの項目は nil なら「その条件で絞り込まない」。
type SearchParams struct {
	Keyword      *string
	Category     *string
	Color        *string
	Size         *string
	Height       *int
	Gender       *string
	Materials    []string // 素材の複数選択（どれか 1 つに当てはまれば出す）。重複はまとめ済み
	ConditionMin *int
	PriceMin     *int
	PriceMax     *int
	IncludeSold  bool
	Sort         Sort
	Limit        int
	Cursor       *Cursor // 2 ページ目以降だけ
}

// Summary は一覧の 1 行（api-design.md の ItemSummary）。
type Summary struct {
	ID           uuid.UUID `json:"id"`
	Title        string    `json:"title"`
	Price        int       `json:"price"`
	Status       string    `json:"status"`
	ThumbnailURL *string   `json:"thumbnailUrl"`
	HasVideo     bool      `json:"hasVideo"`
	LikeCount    int       `json:"likeCount"`
	ListedAt     time.Time `json:"listedAt"`
}

// SearchResult は GET /api/items のレスポンス。
type SearchResult struct {
	Items       []Summary `json:"items"`
	NextCursor  *string   `json:"nextCursor"` // 最後のページなら null
	TotalApprox int       `json:"totalApprox"`
}

// Cursor は「前のページの最後の行」の並び替えの値。
// 画面には base64 の文字列として渡し、画面側は中身を気にせずそのまま送り返す。
// 並び順ごとに使う値が違う（新着順なら出品時刻、価格順なら価格）。
type Cursor struct {
	Sort     Sort      `json:"s"`
	ListedAt time.Time `json:"t"`
	Price    int       `json:"p"`
	Likes    int       `json:"l"`
	ID       uuid.UUID `json:"id"`
}

// cursorAfter は、その行の次から読むためのカーソルを作る。
func cursorAfter(sort Sort, last Summary) Cursor {
	return Cursor{Sort: sort, ListedAt: last.ListedAt, Price: last.Price, Likes: last.LikeCount, ID: last.ID}
}

// EncodeCursor はカーソルを URL にそのまま入れられる文字列にする。
func EncodeCursor(c Cursor) string {
	b, _ := json.Marshal(c) // 自分で作った構造体なので失敗しない
	return base64.RawURLEncoding.EncodeToString(b)
}

var errInvalidCursor = errors.New("invalid cursor")

// DecodeCursor は EncodeCursor の逆。壊れた文字列ならエラー。
func DecodeCursor(s string) (Cursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, errInvalidCursor
	}
	var c Cursor
	if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil {
		return Cursor{}, errInvalidCursor
	}
	return c, nil
}
