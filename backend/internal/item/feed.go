package item

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
	"github.com/uttc-hackathon/backend/internal/user"
)

// 動画フィード（GET /api/feed/videos。api-design.md 4.4 追記）。
//
// ホームの「動画で探す」で、出品中の動画つきの商品を 1 本ずつ縦に流すための一覧。
// 検索の一覧（ItemSummary）には動画の URL が入っていないので、検索に混ぜずに専用の API にした。
// 並び順は「見ている人に合う商品が先 → 新しい順」（requirements.md「縦スクロールの動画フィード」）。
//   - 合う：対象（メンズ・レディース・男女兼用）が本人の好みに合う ＋ 本人の身長が商品の合う身長の幅 ±5cm に入る
//   - 未ログイン・身長や好みが未設定なら、その分は点数に入らない（全部同じ点数なので新しい順になる）
//
// TODO(AI 字幕)：動画に AI の字幕・見どころを重ねるのは段階 2（requirements.md）。このフィードではまだ出さない。

// sortFeed は動画フィードのカーソルに入れる印（Cursor.Demand に合う点数、ListedAt に出品時刻を入れる）。
const sortFeed Sort = "feed"

// FeedVideo はフィードの 1 本の動画。
type FeedVideo struct {
	URL         string `json:"url"`
	DurationSec *int   `json:"durationSec"`
}

// FeedItem は動画フィードの 1 件（画面の上に重ねる情報だけ）。
type FeedItem struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	Price        int        `json:"price"`
	Brand        *string    `json:"brand"`
	SizeLabel    *string    `json:"sizeLabel"`
	GenderTarget string     `json:"genderTarget"`
	FitHeight    *FitRange  `json:"fitHeight"`
	Video        FeedVideo  `json:"video"`
	PosterURL    *string    `json:"posterUrl"` // 表紙の写真（動画を読み込むまで見せる）
	Seller       FeedSeller `json:"seller"`
	LikeCount    int        `json:"likeCount"`
	LikedByMe    bool       `json:"likedByMe"`
	SavedByMe    bool       `json:"savedByMe"`
	FitsMe       bool       `json:"fitsMe"` // 本人の身長が合う身長の幅 ±5cm に入る（画面の「あなたに合う」）
	// CommentCount は「質問」ボタンの数：人が書いた・消していない公開のコメント（質問 ＋ 返信）。AI の回答は数えない
	CommentCount int `json:"commentCount"`
	// DemandPeopleLabel は探している人（「8人」「少数」。いなければ null。2026-11-01）
	DemandPeopleLabel *string   `json:"demandPeopleLabel"`
	ListedAt          time.Time `json:"listedAt"`

	matchScore int
}

// FitRange は合う身長の幅（フィードでは AI か出品者かは出さない）。
type FitRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// FeedSeller は出品者の表示名だけ（身長・性別などは出さない）。
type FeedSeller struct {
	DisplayName string `json:"displayName"`
}

// FeedResult は GET /api/feed/videos のレスポンス。
type FeedResult struct {
	Items      []FeedItem `json:"items"`
	NextCursor *string    `json:"nextCursor"`
}

// FeedParams は repository に渡すもの。
type FeedParams struct {
	ViewerID     *uuid.UUID
	ViewerHeight *int
	ViewerTarget *string // mens / womens。nil なら「どちらも」
	Cursor       *Cursor
	Limit        int
}

// feedRow は repository が返す行（URL にする前）。
type feedRow struct {
	FeedItem
	VideoPath  string
	PosterPath string
}

// VideoFeed は動画フィードを返す（GET /api/feed/videos）。uid は未ログインなら ""。
func (u *Usecase) VideoFeed(ctx context.Context, uid string, cursor *Cursor, limit int) (FeedResult, error) {
	p := FeedParams{Cursor: cursor, Limit: limit + 1}
	if uid != "" {
		v, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
		if err != nil {
			return FeedResult{}, fmt.Errorf("find viewer: %w", err)
		}
		if found {
			p.ViewerID = &v
			if u.demand.Profiles != nil {
				height, gender, ok, err := u.demand.Profiles.BodyProfile(ctx, v)
				if err != nil {
					return FeedResult{}, fmt.Errorf("viewer profile: %w", err)
				}
				if ok {
					p.ViewerHeight = height
					p.ViewerTarget = user.TargetForGender(gender)
				}
			}
		}
	}

	rows, err := u.repo.VideoFeed(ctx, p)
	if err != nil {
		return FeedResult{}, fmt.Errorf("list video feed: %w", err)
	}
	var next *string
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		c := EncodeCursor(Cursor{Sort: sortFeed, Demand: last.matchScore, ListedAt: last.ListedAt, ID: last.ID})
		next = &c
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	labels := u.seekerLabelsFor(ctx, ids, p.ViewerID) // 探している人（1 回の SQL。見ている本人は数えない＝商品詳細と同じ人数）
	items := make([]FeedItem, len(rows))
	for i, r := range rows {
		it := r.FeedItem
		it.Video.URL = u.store.PublicURL(r.VideoPath)
		it.PosterURL = u.publicURL(r.PosterPath)
		it.DemandPeopleLabel = labels[it.ID]
		items[i] = it
	}
	return FeedResult{Items: items, NextCursor: next}, nil
}

// VideoFeed は GET /api/feed/videos?limit=10&cursor=...（認証△：ログインしていれば本人に合う順になる）。
func (h *Handler) VideoFeed(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UID(r.Context())
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	limit := feedDefaultLimit
	if n := httpx.QueryInt(q, "limit", 1, feedMaxLimit, errs); n != nil {
		limit = *n
	}
	var cursor *Cursor
	if s := httpx.QueryString(q, "cursor", errs); s != nil {
		c, err := DecodeCursor(*s)
		if err != nil || c.Sort != sortFeed {
			errs["cursor"] = "invalid"
		} else {
			cursor = &c
		}
	}
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.VideoFeed(r.Context(), uid, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// フィードは 1 画面に 1 本なので、1 回に読む数は少なめ（動画の通信量をおさえるため、画面は先読みもしない）。
const (
	feedDefaultLimit = 10
	feedMaxLimit     = 20
)
