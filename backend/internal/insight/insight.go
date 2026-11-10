// Package insight は出品者の分析画面（2026-11-02、オーナー承認）。
//
//	GET /api/users/me/insights        自分の出品中の商品の「いまの調子」（直近 7 日の合計と、その前の 7 日との比べ）
//	GET /api/items/{itemId}/insights  1 つの商品の 14 日のグラフ・探している人・価格の比べ・ひとことアドバイス
//
// 数えるのは日ごとの「数」だけ。誰が見た・いいねしたかは返さない。見られるのは出品者本人だけ（他人・存在しない商品は 404）。
// アドバイスは決まったきまり（advice.go）。AI は呼ばない。すべてリクエストの中で同期的に作る（Cloud Run は応答のあと CPU を絞る）。
package insight

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
)

const (
	chartDays = 14 // グラフの日数（今日を含む）
	weekDays  = 7
)

var (
	// ErrNotFound は商品がない・自分の商品ではない・非表示・スタンバイ（→ 404。存在を隠す）。
	ErrNotFound = errors.New("not found")
	// ErrNotRegistered は Firebase にはログインしたが、まだ登録していないこと（→ 403）。
	ErrNotRegistered = errors.New("user not registered")
)

var jst = time.FixedZone("Asia/Tokyo", 9*60*60)

// ItemRow は DB から読んだ商品の 1 行。
type ItemRow struct {
	ID             uuid.UUID
	Title          string
	Price          int
	Status         string
	ListedAt       *time.Time
	Category       string
	Color          *string
	Gender         string
	FitHeightMin   *int
	FitHeightMax   *int
	ReferencePrice *int
	ThumbnailPath  string
}

// DayCounts は 1 日分の数。
type DayCounts struct{ Views, Likes, Saves int }

// Repository は DB の頼みごと（Postgres が満たす。テストでは偽物）。
type Repository interface {
	ListItems(ctx context.Context, sellerID uuid.UUID) ([]ItemRow, error)
	// GetItem は ない・他人の・スタンバイ・非表示のとき ErrNotFound。
	GetItem(ctx context.Context, itemID, sellerID uuid.UUID) (ItemRow, error)
	// DailyCounts は since 以降の、商品 → 日本時間の日付（2006-01-02）→ 数。1 回の SQL。
	DailyCounts(ctx context.Context, ids []uuid.UUID, sellerID uuid.UUID, since time.Time) (map[uuid.UUID]map[string]DayCounts, error)
}

// Users は uid（Firebase）→ users.id（user の usecase が満たす）。
type Users interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (uuid.UUID, bool, error)
}

// Seekers は「探している人」の正確な人数（demand の repository が満たす。数え方は 1 つだけ）。
type Seekers interface {
	CountSeekersForItems(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error)
	CountSeekersForItemsBefore(ctx context.Context, ids []uuid.UUID, daysAgo int) (map[uuid.UUID]int, error)
	// GenreWeekCountsForItems は、商品の条件に合うジャンル（ランキングの 1 行）の、いまと 7 日前の人数（集計回から。ランキングと同じ数字）。
	GenreWeekCountsForItems(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]demand.GenreWeek, error)
}

// PriceInsighter は商品の条件の価格のグラフ（demand の usecase が満たす）。
type PriceInsighter interface {
	PriceInsight(ctx context.Context, uid string, c demand.SeekerCondition, price *int) (demand.PriceInsight, error)
}

// Storage は写真の表示用 URL を作る。
type Storage interface{ PublicURL(key string) string }

type Usecase struct {
	repo    Repository
	users   Users
	seekers Seekers
	insight PriceInsighter
	store   Storage
	now     func() time.Time
}

func NewUsecase(repo Repository, users Users, seekers Seekers, insight PriceInsighter, store Storage) *Usecase {
	return &Usecase{repo: repo, users: users, seekers: seekers, insight: insight, store: store, now: time.Now}
}

// ---- レスポンス ----

// Change は直近 7 日の数と、その前の 7 日の数。
type Change struct {
	Current  int `json:"current"`
	Previous int `json:"previous"`
}

// SeekerChange は探している人（k = 3：3 人未満は人数を出さず「少数」）。
type SeekerChange struct {
	Count         *int    `json:"count"`         // 3 人未満なら null
	Label         *string `json:"label"`         // "12人" / "少数"。0 人なら null
	PreviousLabel *string `json:"previousLabel"` // 7 日前の時点（同じ k）
	Trend         *string `json:"trend"`         // up / flat / down。両方 3 人未満なら null
}

// Totals は一覧の上の合計（出品中の全部の商品）。探している人は商品ごとの人数の合計（同じ人が複数の商品に数えられることがある）。
type Totals struct {
	Views   Change       `json:"views"`
	Likes   Change       `json:"likes"`
	Saves   Change       `json:"saves"`
	Seekers SeekerChange `json:"seekers"`
}

// OverviewItem は一覧のカード 1 枚。
type OverviewItem struct {
	ID           uuid.UUID    `json:"id"`
	Title        string       `json:"title"`
	Price        int          `json:"price"`
	ThumbnailURL *string      `json:"thumbnailUrl"`
	ViewsDaily   []int        `json:"viewsDaily"` // 14 日（古い順。今日が最後）
	Views7       int          `json:"views7"`
	Seekers      SeekerChange `json:"seekers"`
	Advice       Advice       `json:"advice"`
}

// Overview は GET /api/users/me/insights。
type Overview struct {
	Dates  []string       `json:"dates"` // 14 日の日付（日本時間）
	Totals Totals         `json:"totals"`
	Items  []OverviewItem `json:"items"`
}

// Day は 1 日分（グラフの 1 点）。
type Day struct {
	Date  string `json:"date"`
	Views int    `json:"views"`
	Likes int    `json:"likes"`
	Saves int    `json:"saves"`
}

// PriceCompare は価格と、予算の中心・新品の参考価格との比べ。分からないものは null。
type PriceCompare struct {
	Price           int  `json:"price"`
	BudgetCenter    *int `json:"budgetCenter"`       // 3 人以上が予算を入れていたときだけ
	VsBudgetPercent *int `json:"vsBudgetPercent"`    // (価格 - 予算の中心) / 予算の中心 の %（+ は高い）
	ReferencePrice  *int `json:"referencePrice"`     // items.reference_price
	VsReferencePct  *int `json:"vsReferencePercent"` // 価格は新品の参考価格の何 %
}

// SellTiming は売りどきアラートと同じきまりで見た「探している人が増えているか」。
type SellTiming struct {
	Rising  bool   `json:"rising"`
	Message string `json:"message"`
}

// ItemInsight は GET /api/items/{itemId}/insights。
type ItemInsight struct {
	ID           uuid.UUID           `json:"id"`
	Title        string              `json:"title"`
	Status       string              `json:"status"`
	ThumbnailURL *string             `json:"thumbnailUrl"`
	ListedAt     *time.Time          `json:"listedAt"`
	ListedDays   int                 `json:"listedDays"`
	Days         []Day               `json:"days"`
	Views        Change              `json:"views"`
	Likes        Change              `json:"likes"`
	Saves        Change              `json:"saves"`
	Seekers      SeekerChange        `json:"seekers"`
	Price        PriceCompare        `json:"price"`
	PriceInsight demand.PriceInsight `json:"priceInsight"`
	SellTiming   SellTiming          `json:"sellTiming"`
	Advice       []Advice            `json:"advice"`
}

// ---- 作り方 ----

// window は日本時間の「今日」までの 14 日の日付（古い順）と、いちばん古い日の 0 時。
func (u *Usecase) window() (dates []string, since time.Time) {
	t := u.now().In(jst)
	today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, jst)
	since = today.AddDate(0, 0, -(chartDays - 1))
	for i := 0; i < chartDays; i++ {
		dates = append(dates, since.AddDate(0, 0, i).Format(time.DateOnly))
	}
	return dates, since
}

func (u *Usecase) sellerID(ctx context.Context, uid string) (uuid.UUID, error) {
	id, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return uuid.Nil, fmt.Errorf("find user: %w", err)
	}
	if !found {
		return uuid.Nil, ErrNotRegistered
	}
	return id, nil
}

// series は 14 日分の数に並べる（いない日は 0）。
func series(dates []string, m map[string]DayCounts) []DayCounts {
	out := make([]DayCounts, len(dates))
	for i, d := range dates {
		out[i] = m[d]
	}
	return out
}

func sumRange(s []DayCounts, from, to int, pick func(DayCounts) int) int {
	n := 0
	for _, c := range s[from:to] {
		n += pick(c)
	}
	return n
}

func change(s []DayCounts, pick func(DayCounts) int) Change {
	return Change{
		Previous: sumRange(s, 0, weekDays, pick),
		Current:  sumRange(s, weekDays, chartDays, pick),
	}
}

func pickViews(c DayCounts) int { return c.Views }
func pickLikes(c DayCounts) int { return c.Likes }
func pickSaves(c DayCounts) int { return c.Saves }

// weekCounts は「増減」を言うための、商品ごとの（いま・7 日前）の人数。
// 7 日前の数字の元は 1 つにする：ホット・ホーム・ランキング API と同じ集計回（スナップショット）のジャンルの行があればそれを使い、
// 同じ条件なら画面どうしで「1 週間前は ○人」と % が同じになるようにする。
// その商品に合うジャンルの行（または 7 日前ごろの集計回）がないときだけ、その場の数え方（live の 30 日間）にもどす。
func (u *Usecase) weekCounts(ctx context.Context, ids []uuid.UUID, live map[uuid.UUID]int) (now, before map[uuid.UUID]int, err error) {
	liveBefore, err := u.seekers.CountSeekersForItemsBefore(ctx, ids, weekDays)
	if err != nil {
		return nil, nil, fmt.Errorf("seekers before: %w", err)
	}
	genre, err := u.seekers.GenreWeekCountsForItems(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("seekers genre week: %w", err)
	}
	now, before = mergeWeek(ids, live, liveBefore, genre)
	return now, before, nil
}

// mergeWeek は weekCounts の中身（DB を使わない部分）。ジャンルの行があればその（いま・7 日前）、なければ live の数。
func mergeWeek(ids []uuid.UUID, live, liveBefore map[uuid.UUID]int, genre map[uuid.UUID]demand.GenreWeek) (now, before map[uuid.UUID]int) {
	now = make(map[uuid.UUID]int, len(ids))
	before = make(map[uuid.UUID]int, len(ids))
	for _, id := range ids {
		if g, ok := genre[id]; ok {
			now[id], before[id] = g.Now, g.Before
			continue
		}
		now[id], before[id] = live[id], liveBefore[id]
	}
	return now, before
}

// seekerChange は正確な人数を k = 3 で隠した形にする。
func seekerChange(now, before int) SeekerChange {
	out := SeekerChange{Label: demand.SeekerLabel(now), PreviousLabel: demand.SeekerLabel(before)}
	if now >= 3 {
		n := now
		out.Count = &n
	}
	out.Trend = demand.WeekTrend(now, before) // 見張り・ランキング・需要チェックと同じきまり（demand/trend.go）
	return out
}

func (u *Usecase) thumb(path string) *string {
	if path == "" {
		return nil
	}
	s := u.store.PublicURL(path)
	return &s
}

func listedDays(listedAt *time.Time, now time.Time) int {
	if listedAt == nil {
		return 0
	}
	return max(int(now.Sub(*listedAt).Hours()/24), 0)
}

// Overview は出品中の商品の一覧と合計を作る。SQL は商品の数によらず 4 回（商品・日ごとの数・探している人 × 2）。
func (u *Usecase) Overview(ctx context.Context, uid string) (Overview, error) {
	seller, err := u.sellerID(ctx, uid)
	if err != nil {
		return Overview{}, err
	}
	items, err := u.repo.ListItems(ctx, seller)
	if err != nil {
		return Overview{}, fmt.Errorf("list items: %w", err)
	}
	dates, since := u.window()
	out := Overview{Dates: dates, Items: []OverviewItem{}}
	if len(items) == 0 {
		out.Totals.Seekers = seekerChange(0, 0)
		return out, nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	counts, err := u.repo.DailyCounts(ctx, ids, seller, since)
	if err != nil {
		return Overview{}, fmt.Errorf("daily counts: %w", err)
	}
	now, err := u.seekers.CountSeekersForItems(ctx, ids)
	if err != nil {
		return Overview{}, fmt.Errorf("seekers: %w", err)
	}
	// 画面の「いま」「1 週間前」「増減」は、ランキングと同じ集計回の数字にそろえる（weekCounts）
	var before map[uuid.UUID]int
	now, before, err = u.weekCounts(ctx, ids, now)
	if err != nil {
		return Overview{}, err
	}

	total := make([]DayCounts, chartDays)
	sumNow, sumBefore := 0, 0
	t := u.now()
	for _, it := range items {
		s := series(dates, counts[it.ID])
		daily := make([]int, chartDays)
		for i := range s {
			total[i].Views += s[i].Views
			total[i].Likes += s[i].Likes
			total[i].Saves += s[i].Saves
			daily[i] = s[i].Views
		}
		sumNow += now[it.ID]
		sumBefore += before[it.ID]
		v := change(s, pickViews)
		adv := Advise(AdviceInput{
			Price: it.Price, Views7: v.Current, ViewsPrev7: v.Previous,
			Likes7: change(s, pickLikes).Current, Saves7: change(s, pickSaves).Current,
			Views14: v.Current + v.Previous, Seekers: now[it.ID],
			ReferencePrice: it.ReferencePrice, ListedDays: listedDays(it.ListedAt, t),
		})
		out.Items = append(out.Items, OverviewItem{
			ID: it.ID, Title: it.Title, Price: it.Price, ThumbnailURL: u.thumb(it.ThumbnailPath),
			ViewsDaily: daily, Views7: v.Current, Seekers: seekerChange(now[it.ID], before[it.ID]),
			Advice: adv[0],
		})
	}
	out.Totals = Totals{
		Views: change(total, pickViews), Likes: change(total, pickLikes), Saves: change(total, pickSaves),
		Seekers: seekerChange(sumNow, sumBefore),
	}
	return out, nil
}

// Item は 1 つの商品の分析を作る。自分の商品でなければ ErrNotFound。
func (u *Usecase) Item(ctx context.Context, uid, itemID string) (ItemInsight, error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return ItemInsight{}, ErrNotFound
	}
	seller, err := u.sellerID(ctx, uid)
	if err != nil {
		return ItemInsight{}, err
	}
	it, err := u.repo.GetItem(ctx, id, seller)
	if err != nil {
		return ItemInsight{}, err
	}
	dates, since := u.window()
	ids := []uuid.UUID{id}
	counts, err := u.repo.DailyCounts(ctx, ids, seller, since)
	if err != nil {
		return ItemInsight{}, fmt.Errorf("daily counts: %w", err)
	}
	now, err := u.seekers.CountSeekersForItems(ctx, ids)
	if err != nil {
		return ItemInsight{}, fmt.Errorf("seekers: %w", err)
	}
	// 画面の「いま」「1 週間前」「増減」は、ランキングと同じ集計回の数字にそろえる（weekCounts）
	var before map[uuid.UUID]int
	now, before, err = u.weekCounts(ctx, ids, now)
	if err != nil {
		return ItemInsight{}, err
	}
	// 価格のグラフは demand の既存のきまりをそのまま使う（予算の中心・見通し・ライバル）。
	cond := demand.SeekerCondition{CategoryCode: it.Category, ColorCode: it.Color, GenderTarget: it.Gender,
		FitHeightMin: it.FitHeightMin, FitHeightMax: it.FitHeightMax}
	price := it.Price
	pi, err := u.insight.PriceInsight(ctx, uid, cond, &price)
	if err != nil {
		return ItemInsight{}, fmt.Errorf("price insight: %w", err)
	}

	s := series(dates, counts[id])
	days := make([]Day, chartDays)
	for i, d := range dates {
		days[i] = Day{Date: d, Views: s[i].Views, Likes: s[i].Likes, Saves: s[i].Saves}
	}
	views, likes, saves := change(s, pickViews), change(s, pickLikes), change(s, pickSaves)
	ld := listedDays(it.ListedAt, u.now())

	pc := PriceCompare{Price: it.Price, BudgetCenter: pi.Budget.Center, ReferencePrice: it.ReferencePrice}
	if c := pi.Budget.Center; c != nil && *c > 0 {
		p := int(math.Round(float64(it.Price-*c) / float64(*c) * 100))
		pc.VsBudgetPercent = &p
	}
	if r := it.ReferencePrice; r != nil && *r > 0 {
		p := int(math.Round(float64(it.Price) / float64(*r) * 100))
		pc.VsReferencePct = &p
	}
	// 売りどきの文も、上の「探している人」の増減と同じきまり（WeekTrend）で決める。画面どうしで言葉が食い違わないように
	trend := demand.WeekTrend(now[id], before[id])
	st := SellTiming{Rising: trend != nil && *trend == "up", Message: "探している人の増減は、人数が少ないためまだ言えません"}
	switch {
	case trend == nil:
	case *trend == "up":
		st.Message = "探している人が先週より増えています。売りどきかもしれません"
	case *trend == "down":
		st.Message = "探している人は、先週より減っています"
	default:
		st.Message = "探している人は、先週と同じくらいです"
	}

	adv := Advise(AdviceInput{
		Price: it.Price, Views7: views.Current, ViewsPrev7: views.Previous,
		Likes7: likes.Current, Saves7: saves.Current, Views14: views.Current + views.Previous,
		Seekers: now[id], BudgetCenter: pi.Budget.Center, ReferencePrice: it.ReferencePrice, ListedDays: ld,
	})
	if it.Status == "sold" { // 売り切れの商品にアドバイスはいらない
		adv = []Advice{}
	}
	return ItemInsight{
		ID: it.ID, Title: it.Title, Status: it.Status, ThumbnailURL: u.thumb(it.ThumbnailPath),
		ListedAt: it.ListedAt, ListedDays: ld, Days: days, Views: views, Likes: likes, Saves: saves,
		Seekers: seekerChange(now[id], before[id]), Price: pc, PriceInsight: pi, SellTiming: st, Advice: adv,
	}, nil
}
