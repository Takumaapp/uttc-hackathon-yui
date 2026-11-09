package demand

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/user"
)

// 需要ログの行動の種類（demand_event_weights の event_type と同じ）。
const (
	EventFilteredSearch = "filtered_search" // 絞り込み検索（重み 2）
	EventZeroResult     = "zero_result"     // 検索したが 0 件（重み 3）
	EventLike           = "like"            // いいね（重み 2）
	EventItemSave       = "item_save"       // 商品の保存（重み 3）
	EventView           = "view"            // 商品を見た（重み 1）
	EventComment        = "comment"         // 商品への公開の質問（重み 2。010。comment モジュールが書く）
	EventWantedPost     = "wanted_post"     // 探してます投稿（重み 4。012。wanted モジュールが書く）
	EventPriceOffer     = "price_offer"     // 値下げ交渉（重み 4。016。offer モジュールが書く）
)

// いいね・保存をどの画面から押したか（search_events.source）。
const (
	SourceSearch = "search" // 検索・絞り込みの結果から
	SourceFeed   = "feed"   // 動画フィードから
	SourceDetail = "detail" // 商品詳細から
)

// height_source の値。
const (
	heightFromFilter  = "filter"  // 絞り込みで指定された
	heightFromProfile = "profile" // 本人のプロフィールから補った
	heightFromItem    = "item"    // 商品の合う身長の幅のまん中から補った
)

// feedAffinityWindow は、フィードからのいいねを数えるかを決めるときに見る期間。
const feedAffinityWindow = 30 * 24 * time.Hour

// SearchEvent は GET /api/items の 1 回の検索（1 ページ目）を需要ログにするための中身。
// item の usecase が「ログイン中・何か条件がある・1 ページ目」を確かめてから渡す。
// 値は「絞り込み ＋ キーワードの正規化の結果」（どちらもマスタのコードに直したもの）。
type SearchEvent struct {
	UserID        uuid.UUID
	ResultCount   int
	CategoryCode  *string
	ColorCodes    []string // 複数選択。順位用の重みは色の数で割る（ビューで計算）
	MaterialCodes []string // 内訳だけに使う
	HeightCm      *int     // 絞り込み（またはキーワード）の身長。nil ならプロフィールの身長で補う
	GenderTarget  *string  // 絞り込み（またはキーワード）の対象。nil なら本人の性別から補う
	ConditionMin  *int
	PriceMin      *int
	PriceMax      *int
	RawKeyword    *string
}

// HasMeaning は、この検索が「何を探しているか」として意味を持つか。カテゴリ・色・素材のどれかに読み取れていること
// （「zzzqqq」のようなでたらめな言葉は、どれにも読み取れないので需要として数えない。身長・対象・価格だけの条件も、服が決まらないので数えない）。
func (e SearchEvent) HasMeaning() bool {
	return e.CategoryCode != nil || len(e.ColorCodes) > 0 || len(e.MaterialCodes) > 0
}

// ItemEvent は商品へのいいね・保存・閲覧を需要ログにするための中身（商品のジャンル）。
type ItemEvent struct {
	UserID       uuid.UUID
	Type         string // EventLike / EventItemSave / EventView / EventComment
	Source       string // SourceSearch など。わからなければ ""
	ItemID       uuid.UUID
	CategoryCode string
	ColorCode    *string
	MaterialCode *string
	GenderTarget string
	FitHeightMin *int
	FitHeightMax *int
}

// EventRow は search_events に入れる 1 行。
type EventRow struct {
	UserID        uuid.UUID
	EventType     string
	CategoryCode  *string
	ColorCodes    []string
	MaterialCodes []string
	HeightBucket  *int
	HeightSource  *string
	GenderTarget  *string
	ConditionMin  *int
	PriceMin      *int
	PriceMax      *int
	RawKeyword    *string
	ResultCount   *int
	ItemID        *uuid.UUID
	Source        *string
}

// RecorderRepository は Recorder が DB に頼むこと。
type RecorderRepository interface {
	InsertEvent(ctx context.Context, row EventRow) error
	// HasGenreAffinity は、userID の人が since 以降に、同じカテゴリ・色の別の商品（itemID 以外）に
	// いいね・保存・詳細の閲覧をしたか。
	HasGenreAffinity(ctx context.Context, userID, itemID uuid.UUID, category string, color *string, since time.Time) (bool, error)
}

// Users は「ユーザー ID・uid → プロフィール」を調べるもの（user の usecase が満たす。main.go で渡す）。
type Users interface {
	UserByID(ctx context.Context, id uuid.UUID) (user.User, bool, error)
	UserByFirebaseUID(ctx context.Context, uid string) (user.User, bool, error)
}

// Recorder は需要ログ（search_events）を書く。ほかのモジュール（item）はこれを小さなインターフェース越しに呼ぶ
// （architecture.md「モジュール同士のきまり」1）。search_events の持ち主は demand。
//
// きまり（api-design.md 3 章）：
//   - 「需要に含めない」（users.demand_opt_out）の人は記録しない
//   - 1 回の検索で 1 行（0 件なら zero_result、それ以外は filtered_search）。色・素材は配列で持つ
//   - 身長：絞り込みにあればそれ（filter）、なければ本人のプロフィール（profile）
//   - 対象：絞り込みにあればそれ、なければ本人の性別（男性→mens・女性→womens。それ以外は null）
type Recorder struct {
	repo  RecorderRepository
	users Users
	now   func() time.Time
}

func NewRecorder(repo RecorderRepository, users Users) *Recorder {
	return &Recorder{repo: repo, users: users, now: time.Now}
}

// RecordSearch は検索を 1 行記録する。記録したら true（オプトアウトの人・いない人は false）。
func (r *Recorder) RecordSearch(ctx context.Context, ev SearchEvent) (bool, error) {
	if !ev.HasMeaning() {
		return false, nil // 意味のある条件に読み取れない検索は、需要として記録しない
	}
	me, ok, err := r.activeUser(ctx, ev.UserID)
	if err != nil || !ok {
		return false, err
	}

	row := EventRow{
		UserID:        ev.UserID,
		EventType:     EventFilteredSearch,
		CategoryCode:  ev.CategoryCode,
		ColorCodes:    nonNil(ev.ColorCodes),
		MaterialCodes: nonNil(ev.MaterialCodes),
		ConditionMin:  ev.ConditionMin,
		PriceMin:      ev.PriceMin,
		PriceMax:      ev.PriceMax,
		RawKeyword:    ev.RawKeyword,
	}
	if ev.ResultCount == 0 {
		row.EventType = EventZeroResult
	}
	count := ev.ResultCount
	row.ResultCount = &count

	switch {
	case ev.HeightCm != nil:
		row.HeightBucket, row.HeightSource = heightBucket(*ev.HeightCm), ptr(heightFromFilter)
	case me.HeightCm != nil:
		row.HeightBucket, row.HeightSource = heightBucket(*me.HeightCm), ptr(heightFromProfile)
	}

	row.GenderTarget = ev.GenderTarget
	if row.GenderTarget == nil {
		row.GenderTarget = user.TargetForGender(me.Gender)
	}

	if err := r.repo.InsertEvent(ctx, row); err != nil {
		return false, fmt.Errorf("insert search event: %w", err)
	}
	return true, nil
}

// WantedEvent は「探してます」の投稿を需要ログにするための中身（投稿の条件）。
type WantedEvent struct {
	UserID       uuid.UUID
	CategoryCode string
	ColorCodes   []string
	HeightCm     *int    // 投稿の身長。nil ならプロフィールの身長で補う（検索と同じ）
	GenderTarget *string // 投稿の対象。nil なら本人の性別から補う（検索と同じ）
	BudgetMax    *int    // 予算の上限 → price_max（「予算の中心」に入る）
}

// RecordWantedPost は探してます投稿を 1 行記録する（event_type = wanted_post）。記録したら true。
// 身長・対象の補い方と「需要に含めない」の扱いは検索（RecordSearch）と同じ。
func (r *Recorder) RecordWantedPost(ctx context.Context, ev WantedEvent) (bool, error) {
	me, ok, err := r.activeUser(ctx, ev.UserID)
	if err != nil || !ok {
		return false, err
	}
	category := ev.CategoryCode
	row := EventRow{
		UserID:        ev.UserID,
		EventType:     EventWantedPost,
		CategoryCode:  &category,
		ColorCodes:    nonNil(ev.ColorCodes),
		MaterialCodes: []string{},
		PriceMax:      ev.BudgetMax,
		GenderTarget:  ev.GenderTarget,
	}
	switch {
	case ev.HeightCm != nil:
		row.HeightBucket, row.HeightSource = heightBucket(*ev.HeightCm), ptr(heightFromFilter)
	case me.HeightCm != nil:
		row.HeightBucket, row.HeightSource = heightBucket(*me.HeightCm), ptr(heightFromProfile)
	}
	if row.GenderTarget == nil {
		row.GenderTarget = user.TargetForGender(me.Gender)
	}
	if err := r.repo.InsertEvent(ctx, row); err != nil {
		return false, fmt.Errorf("insert wanted post event: %w", err)
	}
	return true, nil
}

// RecordItemEvent はいいね・保存・閲覧を 1 行記録する。記録したら true。
//
// フィードからのいいね（Source = feed）は、偶然のいいねが多いので、同じ人が過去 30 日に
// 同じカテゴリ・色の「別の」商品にもいいね・保存・詳細の閲覧をしていたときだけ数える
// （requirements.md 5 章「いいねの扱い」の簡単な版。画像の近さで見る「見た目の需要」は段階3）。
func (r *Recorder) RecordItemEvent(ctx context.Context, ev ItemEvent) (bool, error) {
	me, ok, err := r.activeUser(ctx, ev.UserID)
	if err != nil || !ok {
		return false, err
	}

	// 公開の質問（comment）は文字を打って書くもので偶然ではないので、フィードからでもそのまま数える
	if ev.Source == SourceFeed && ev.Type != EventView && ev.Type != EventComment {
		has, err := r.repo.HasGenreAffinity(ctx, ev.UserID, ev.ItemID, ev.CategoryCode, ev.ColorCode, r.now().Add(-feedAffinityWindow))
		if err != nil {
			return false, fmt.Errorf("check genre affinity: %w", err)
		}
		if !has {
			return false, nil
		}
	}

	itemID := ev.ItemID
	category := ev.CategoryCode
	row := EventRow{
		UserID:        ev.UserID,
		EventType:     ev.Type,
		CategoryCode:  &category,
		ColorCodes:    codesOf(ev.ColorCode),
		MaterialCodes: codesOf(ev.MaterialCode),
		GenderTarget:  ptr(ev.GenderTarget),
		ItemID:        &itemID,
	}
	if ev.Source != "" {
		row.Source = ptr(ev.Source)
	}
	row.HeightBucket, row.HeightSource = itemEventHeight(me.HeightCm, ev.FitHeightMin, ev.FitHeightMax)

	if err := r.repo.InsertEvent(ctx, row); err != nil {
		return false, fmt.Errorf("insert item event: %w", err)
	}
	return true, nil
}

// itemEventHeight は、いいね・保存・閲覧の身長のまとまりを決める。
//   - 本人の身長が商品の合う身長の幅に入る（または商品に幅がない）→ 本人の身長（profile）
//   - 入らない（友だちへの贈り物など）→ 商品の幅のまん中（item）。「その体の人向けの需要」として数える
//   - どちらもない → なし
func itemEventHeight(myHeight, fitMin, fitMax *int) (*int, *string) {
	hasRange := fitMin != nil && fitMax != nil
	if myHeight != nil && (!hasRange || (*fitMin <= *myHeight && *myHeight <= *fitMax)) {
		return heightBucket(*myHeight), ptr(heightFromProfile)
	}
	if hasRange {
		return heightBucket((*fitMin + *fitMax) / 2), ptr(heightFromItem)
	}
	return nil, nil
}

// activeUser は記録してよい人か（登録済みで、需要に含めない設定でない）を確かめる。
func (r *Recorder) activeUser(ctx context.Context, id uuid.UUID) (user.User, bool, error) {
	me, found, err := r.users.UserByID(ctx, id)
	if err != nil {
		return user.User{}, false, fmt.Errorf("find user: %w", err)
	}
	if !found || me.DemandOptOut {
		return user.User{}, false, nil
	}
	return me, true, nil
}

// heightBucket は身長を 5cm 刻みのまとまりにする（DB の height_bucket() と同じ：168〜172 → 170）。
func heightBucket(h int) *int {
	b := (h + 2) / 5 * 5
	return &b
}

func codesOf(code *string) []string {
	if code == nil {
		return []string{}
	}
	return []string{*code}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func ptr[T any](v T) *T { return &v }
