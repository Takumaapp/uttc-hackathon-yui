package demand

// 需要の見える化（2026-11-01）：
//   - 「探している人 ○人」（商品カード・商品詳細・動画フィード・マイページ。数えるのは CountSeekersForItems）
//   - 出品フォームの「この条件を探している人 ○人／予算の中心 ¥○」（GET /api/demand/seekers）
//   - ホームの「あなた向けの需要（出品のお誘い）」（GET /api/users/me/demand-highlight）
// 数え方は db/queries/demand.sql の「探している人」の説明を参照。3 人未満は「少数」（PeopleLabel）。

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand/demanddb"
)

// SeekerCondition は出品フォームの条件（まだ商品がない）。
type SeekerCondition struct {
	CategoryCode string
	ColorCode    *string
	GenderTarget string // mens / womens / unisex
	FitHeightMin *int
	FitHeightMax *int
	// IncludeMe が true なら、見ている本人の検索も数える（さがす画面。ホット・商品の札と同じく「出品者以外の全員」）。出品フォームは false（自分は数えない）
	IncludeMe bool
}

// SeekerCount は DB から読んだ正確な値（外に出す前に toSeekers を通す）。
type SeekerCount struct {
	People       int
	BudgetPeople int // 予算（価格帯）を入れていた人の数
	BudgetMedian int
}

// Seekers は GET /api/demand/seekers のレスポンス。
type Seekers struct {
	PeopleCount  *int    `json:"peopleCount"`  // 3 人未満なら null
	PeopleLabel  *string `json:"peopleLabel"`  // "12人" / "少数"。0 人なら null（「まだいません」）
	BudgetCenter *int    `json:"budgetCenter"` // 3 人以上が予算を入れていたときだけ（500 円単位）
}

// GenreHint は本人が出品した・買った商品のカテゴリと色（「あなた向けの需要」を選ぶ手がかり）。
type GenreHint struct {
	CategoryCode string
	ColorCode    *string
}

// SeekerRepository は「探している人」を数えるための DB の頼みごと（PostgresRepository が満たす）。
type SeekerRepository interface {
	CountSeekersForCondition(ctx context.Context, c SeekerCondition, exclude uuid.UUID) (SeekerCount, error)
	MyGenreHints(ctx context.Context, userID uuid.UUID) ([]GenreHint, error)
}

// Highlight は GET /api/users/me/demand-highlight のレスポンス。出せるジャンルがなければ genre は null（画面はカードを出さない）。
type Highlight struct {
	Genre   *DemandGenre `json:"genre"`
	Message string       `json:"message,omitempty"` // 「12人が『ネイビーのジャケット 170cm前後』を探しています」
	// Reason はこのジャンルを選んだ理由：history（出品・購入に近い）/ body（身長・好みに合う）/ top（いま一番多い）
	Reason string `json:"reason,omitempty"`
}

const (
	reasonHistory = "history"
	reasonBody    = "body"
	reasonTop     = "top"
)

// UseSeekers は「探している人」の部品を渡す（main.go）。nil なら seekers・highlight は使えない。
func (u *Usecase) UseSeekers(repo SeekerRepository) {
	u.seekers = repo
	u.usePriceInsight(repo)
}

// SeekerLabel は「探している人」の言葉。0 人なら nil（タグを出さない）、3 人未満は「少数」（PeopleLabel）。
func SeekerLabel(people int) *string {
	if people <= 0 {
		return nil
	}
	l := PeopleLabel(people)
	return &l
}

// toSeekers は正確な値を、外に出してよい形にする（k = 3）。
func toSeekers(c SeekerCount) Seekers {
	out := Seekers{PeopleLabel: SeekerLabel(c.People)}
	if c.People < minPeopleToShow {
		return out
	}
	n := c.People
	out.PeopleCount = &n
	if c.BudgetPeople >= minPeopleToShow {
		b := c.BudgetMedian
		out.BudgetCenter = roundBudget(&b)
	}
	return out
}

// Seekers は条件を探している人を数える（GET /api/demand/seekers）。ふつう自分の行動は数えない（出品フォーム）。
// c.IncludeMe のときだけ自分も数える（さがす画面。検索した本人も需要の 1 人で、ホット・商品の札の数え方と同じ）。
func (u *Usecase) Seekers(ctx context.Context, uid string, c SeekerCondition) (Seekers, error) {
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return Seekers{}, err
	}
	if v == nil {
		return Seekers{}, ErrNotRegistered
	}
	if u.seekers == nil {
		return Seekers{}, nil
	}
	exclude := v.UserID
	if c.IncludeMe {
		exclude = uuid.Nil // 誰も除かない（nil の UUID の人はいない）
	}
	n, err := u.seekers.CountSeekersForCondition(ctx, c, exclude)
	if err != nil {
		return Seekers{}, fmt.Errorf("count seekers: %w", err)
	}
	return toSeekers(n), nil
}

// Highlight は、ホームの「あなた向けの需要（出品のお誘い）」に出す 1 ジャンルを選ぶ（GET /api/users/me/demand-highlight）。
// 最新の集計回の、3 人以上のジャンルだけから選ぶ（3 人未満しかなければ genre = null でカードを出さない）。
//
//	点数 = 自分が出品した・買った商品と カテゴリ・色が同じ 3 ／ カテゴリだけ同じ 2
//	     ＋ 身長（±5cm）・好みに合う 1（身長のあるジャンルで、本人の身長が登録されているとき）
//
// 点数の高い順 → 順位の高い順。どれも 0 点なら、いちばん順位の高いジャンル（いま一番多い）。
func (u *Usecase) Highlight(ctx context.Context, uid string) (Highlight, error) {
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return Highlight{}, err
	}
	if v == nil {
		return Highlight{}, ErrNotRegistered
	}
	_, _, genres, err := u.loadGenres(ctx, RankingFilter{})
	if err != nil {
		return Highlight{}, err
	}
	var hints []GenreHint
	if u.seekers != nil {
		if hints, err = u.seekers.MyGenreHints(ctx, v.UserID); err != nil {
			return Highlight{}, fmt.Errorf("genre hints: %w", err)
		}
	}

	best, bestScore := -1, -1
	for i, g := range genres {
		if g.PeopleCount < minPeopleToShow {
			continue
		}
		s := highlightScore(g, hints, *v)
		if s > bestScore { // genres は順位順なので、同点なら先（順位が高い）のまま
			best, bestScore = i, s
		}
	}
	if best < 0 {
		return Highlight{}, nil
	}
	g := genres[best]
	materialNames, err := u.repo.MaterialNames(ctx)
	if err != nil {
		return Highlight{}, fmt.Errorf("material names: %w", err)
	}
	pub := toPublic(g, materialNames)
	m := v.matches(g)
	pub.MatchesMe = &m

	reason := reasonTop
	switch {
	case bestScore >= 2:
		reason = reasonHistory
	case bestScore == 1:
		reason = reasonBody
	}
	return Highlight{Genre: &pub, Message: fmt.Sprintf("%sが『%s』を探しています", pub.PeopleLabel, phrase(g)), Reason: reason}, nil
}

func highlightScore(g Genre, hints []GenreHint, v Viewer) int {
	s := 0
	for _, h := range hints {
		if h.CategoryCode != g.CategoryCode {
			continue
		}
		if g.ColorCode != nil && h.ColorCode != nil && *g.ColorCode == *h.ColorCode {
			s = max(s, 3)
		} else {
			s = max(s, 2)
		}
	}
	if v.HeightBucket != nil && g.HeightBucket != nil && v.matches(g) {
		s++
	}
	return s
}

// phrase は「ネイビーのジャケット 170cm前後・メンズ」のような、文の中で読む言い方。
func phrase(g Genre) string {
	s := g.CategoryName
	if g.ColorName != nil {
		s = *g.ColorName + "の" + s
	}
	if g.HeightBucket != nil {
		s += fmt.Sprintf(" %dcm前後", *g.HeightBucket)
	}
	if g.GenderTarget != nil && *g.GenderTarget != "unisex" {
		s += "・" + genderLabels[*g.GenderTarget]
	}
	return s
}

// ---- DB ----

func (r *PostgresRepository) CountSeekersForCondition(ctx context.Context, c SeekerCondition, exclude uuid.UUID) (SeekerCount, error) {
	row, err := r.q.CountSeekersForCondition(ctx, demanddb.CountSeekersForConditionParams{
		CategoryCode:  c.CategoryCode,
		ExcludeUserID: exclude,
		ColorCode:     c.ColorCode,
		GenderTarget:  c.GenderTarget,
		FitMin:        toInt32(c.FitHeightMin),
		FitMax:        toInt32(c.FitHeightMax),
	})
	if err != nil {
		return SeekerCount{}, err
	}
	return SeekerCount{People: int(row.People), BudgetPeople: int(row.BudgetPeople), BudgetMedian: int(row.BudgetMedian)}, nil
}

// CountSeekersForItems は商品ごとの「探している人」の正確な人数（1 回の SQL）。いない商品は map に入らないことがある。
// item モジュールが一覧・詳細・フィードで使う（言葉にするのは SeekerLabel）。
func (r *PostgresRepository) CountSeekersForItems(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	return r.CountSeekersForItemsExcluding(ctx, ids, uuid.Nil)
}

// CountSeekersForItemsExcluding は CountSeekersForItems から、見ている人（viewer）の行動も外した人数。
// viewer が uuid.Nil なら誰も外さない（CountSeekersForItems と同じ）。商品詳細・検索の札は、見ている人を外して
// 「ホット・需要チェックの人数」と揃える（見ている人が自分で探していても 1 人多く見えない）。
func (r *PostgresRepository) CountSeekersForItemsExcluding(ctx context.Context, ids []uuid.UUID, viewer uuid.UUID) (map[uuid.UUID]int, error) {
	out := make(map[uuid.UUID]int, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.CountSeekersForItems(ctx, demanddb.CountSeekersForItemsParams{ViewerID: viewer, ItemIds: ids})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ItemID] = int(row.People)
	}
	return out, nil
}

// CountSeekersForItemsBefore は CountSeekersForItems と同じ数え方で、daysAgo 日前の時点の「探している人」の正確な人数。
// 出品者の分析画面（insight モジュール）が「増えているか」を見るために使う。
func (r *PostgresRepository) CountSeekersForItemsBefore(ctx context.Context, ids []uuid.UUID, daysAgo int) (map[uuid.UUID]int, error) {
	out := make(map[uuid.UUID]int, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.CountSeekersForItemsBefore(ctx, demanddb.CountSeekersForItemsBeforeParams{
		DaysAgo: int32(daysAgo), ItemIds: ids, //nolint:gosec // 7 日
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ItemID] = int(row.People)
	}
	return out, nil
}

// SellTimingRise は売りどきアラート（通知）を出すか。画面の増減の言葉は WeekTrend（trend.go）で決める。
func SellTimingRise(now, before int) bool { return sellTimingRise(now, before) }

func (r *PostgresRepository) MyGenreHints(ctx context.Context, userID uuid.UUID) ([]GenreHint, error) {
	rows, err := r.q.ListMyGenreHints(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]GenreHint, 0, len(rows))
	for _, row := range rows {
		out = append(out, GenreHint{CategoryCode: row.CategoryCode, ColorCode: row.ColorCode})
	}
	return out, nil
}

// CountSeekersForOwnedItems は、ownerID の人が持っている（このアプリで買った）服ごとの「探している人」の正確な人数。
// CountSeekersForItems と同じ数え方で、数えないのは持ち主本人（マイページの「買った服」・売りどきアラート）。
func (r *PostgresRepository) CountSeekersForOwnedItems(ctx context.Context, ids []uuid.UUID, ownerID uuid.UUID) (map[uuid.UUID]int, error) {
	out := make(map[uuid.UUID]int, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.CountSeekersForOwnedItems(ctx, demanddb.CountSeekersForOwnedItemsParams{ItemIds: ids, OwnerID: ownerID})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ItemID] = int(row.People)
	}
	return out, nil
}

// SeekerIDsForItem はその商品の「探している人」の ID（CountSeekersForItems と同じ当てはまり方。需要の共有をやめた人は入れない）。
// 探している人にオファーを送る（offer）の受け取り手の候補。出品者には人数だけを見せ、この ID は外に出さない。
func (r *PostgresRepository) SeekerIDsForItem(ctx context.Context, itemID uuid.UUID) ([]uuid.UUID, error) {
	return r.q.ListSeekerIDsForItem(ctx, itemID)
}

// GenreWeek は、商品の条件にぴったり合うジャンル（ランキングの 1 行）の、いまと 7 日前ごろの正確な人数。
type GenreWeek struct{ Now, Before int }

// GenreWeekCountsForItems は、ホット・ホーム・ランキング API が使う「集計回（スナップショット）」から、
// 商品ごとの GenreWeek を返す。出品の分析画面の「1 週間前」を、ランキングと同じ数字にするための 1 か所。
// 集計回が足りない（まだ 1 回もない・7 日前ごろの回がない）ときや、商品に合うジャンルの行がないときは map に入らない
// （呼び出し側が、その場の数え方（CountSeekersForItems / Before）にもどす）。
func (r *PostgresRepository) GenreWeekCountsForItems(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]GenreWeek, error) {
	out := make(map[uuid.UUID]GenreWeek, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	latest, found, err := r.LatestSnapshotAt(ctx)
	if err != nil || !found {
		return out, err
	}
	b := growthBases[GrowthBaseWeek] // ランキングの「1 週間前」と同じ回の探し方
	target := latest.Add(-b.ago)
	base, found, err := r.SnapshotNear(ctx, target, target.Add(-b.tolerance), target.Add(b.tolerance))
	if err != nil || !found {
		return out, err
	}
	rows, err := r.q.ListItemGenreWeekCounts(ctx, demanddb.ListItemGenreWeekCountsParams{LatestAt: latest, BaseAt: base, ItemIds: ids})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ItemID] = GenreWeek{Now: int(row.PeopleNow), Before: int(row.PeopleBefore)}
	}
	return out, nil
}
