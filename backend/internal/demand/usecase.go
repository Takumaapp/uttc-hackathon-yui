package demand

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// k-匿名性（k = 3）：3 人未満のジャンルは人数・予算・素材の内訳を出さない。
	// 少ない人数だと「誰が探しているか」を推測されうるため（requirements.md 5 章）。
	minPeopleToShow = 3
	// 予算の中心は 500 円単位に丸めて出す（db-design.md 4.5）
	budgetUnit = 500
	// 集計回は 35 日分だけ残す（db-design.md 5 章）
	snapshotRetention = 35 * 24 * time.Hour

	noMaterialCode  = "none"
	noMaterialLabel = "素材の指定なし"
)

var genderLabels = map[string]string{
	"mens":   "メンズ",
	"womens": "レディース",
	"unisex": "ユニセックス",
}

// Repository は usecase が DB に頼むこと。テストでは偽物（fake）に差し替える。
type Repository interface {
	// LatestSnapshotAt はいちばん新しい集計回の時刻。1 回も集計していなければ found = false。
	LatestSnapshotAt(ctx context.Context) (at time.Time, found bool, err error)
	SnapshotGenres(ctx context.Context, at time.Time, f RankingFilter) ([]Genre, error)
	// LiveGenres はビューからその場で計算する（重い）。
	LiveGenres(ctx context.Context, f RankingFilter) ([]Genre, error)
	// MaterialNames は素材コード → 日本語名。
	MaterialNames(ctx context.Context) (map[string]string, error)
	SaveSnapshot(ctx context.Context, at time.Time) (rows int64, err error)
	DeleteSnapshotsBefore(ctx context.Context, before time.Time) (rows int64, err error)
}

type Usecase struct {
	repo Repository
	now  func() time.Time // テストで時刻を固定できるように
}

func NewUsecase(repo Repository) *Usecase {
	return &Usecase{repo: repo, now: time.Now}
}

// Rankings は「近日ホットなジャンル」を返す（GET /api/demand/rankings）。
func (u *Usecase) Rankings(ctx context.Context, f RankingFilter) (Rankings, error) {
	at, found, err := u.repo.LatestSnapshotAt(ctx)
	if err != nil {
		return Rankings{}, fmt.Errorf("latest snapshot: %w", err)
	}

	var genres []Genre
	if found {
		genres, err = u.repo.SnapshotGenres(ctx, at, f)
	} else {
		// まだ 1 回も集計していない（立ち上げ直後など）。重いが、ビューから直接計算して空の画面を避ける
		at = u.now().UTC().Truncate(time.Second)
		genres, err = u.repo.LiveGenres(ctx, f)
	}
	if err != nil {
		return Rankings{}, fmt.Errorf("load genres: %w", err)
	}

	materialNames, err := u.repo.MaterialNames(ctx)
	if err != nil {
		return Rankings{}, fmt.Errorf("material names: %w", err)
	}

	items := make([]DemandGenre, 0, len(genres))
	for _, g := range genres {
		items = append(items, toPublic(g, materialNames))
	}
	return Rankings{SnapshotAt: at, Items: items}, nil
}

// RefreshSnapshot は今の需要に順位をつけて保存する（POST /api/internal/jobs/refresh-demand）。
// Cloud Scheduler が 15 分ごとに呼ぶ想定。
func (u *Usecase) RefreshSnapshot(ctx context.Context) (RefreshResult, error) {
	at := u.now().UTC().Truncate(time.Second)

	rows, err := u.repo.SaveSnapshot(ctx, at)
	if err != nil {
		return RefreshResult{}, fmt.Errorf("save snapshot: %w", err)
	}
	deleted, err := u.repo.DeleteSnapshotsBefore(ctx, at.Add(-snapshotRetention))
	if err != nil {
		return RefreshResult{}, fmt.Errorf("delete old snapshots: %w", err)
	}

	// TODO(通知): ランクインした人（on_rank_in）への通知、スタンバイ品への通知をここに足す（api-design.md 4.12）
	return RefreshResult{OK: true, SnapshotAt: at, Rows: rows, DeletedRows: deleted}, nil
}

// toPublic は DB の正確な値を、外に出してよい形に変える。
// 3 人未満を「少数」に置きかえるのは、アプリ全体でここ 1 か所だけ（ほかの経路から正確な人数が漏れないように）。
func toPublic(g Genre, materialNames map[string]string) DemandGenre {
	out := DemandGenre{
		Rank:         g.Rank,
		PreviousRank: g.PreviousRank,
		Label:        buildLabel(g),
		Category:     CodeName{Code: g.CategoryCode, NameJa: g.CategoryName},
		HeightBucket: g.HeightBucket,
		GenderTarget: g.GenderTarget,
		ConditionMin: g.ConditionMinMode,
	}
	if g.ColorCode != nil && g.ColorName != nil {
		out.Color = &CodeName{Code: *g.ColorCode, NameJa: *g.ColorName}
	}

	if g.PeopleCount < minPeopleToShow {
		out.PeopleLabel = "少数"
		out.MaterialBreakdown = []MaterialCount{}
		return out
	}

	people := g.PeopleCount
	out.PeopleCount = &people
	out.PeopleLabel = fmt.Sprintf("%d人", people)
	out.BudgetCenter = roundBudget(g.BudgetMedian)
	out.MaterialBreakdown = buildMaterialBreakdown(g.MaterialCounts, materialNames)
	return out
}

// buildLabel は「ブラック／ジャケット／170cm前後／メンズ」のような見出しを作る。
// 区切りが「・」だと「ニット・セーター」のようなカテゴリ名とまぎれるので「／」にする。
// 指定のない項目（色・身長・対象が null）は飛ばす。
func buildLabel(g Genre) string {
	var parts []string
	if g.ColorName != nil {
		parts = append(parts, *g.ColorName)
	}
	parts = append(parts, g.CategoryName)
	if g.HeightBucket != nil {
		parts = append(parts, fmt.Sprintf("%dcm前後", *g.HeightBucket))
	}
	if g.GenderTarget != nil {
		parts = append(parts, genderLabels[*g.GenderTarget])
	}
	return strings.Join(parts, "／")
}

// roundBudget は予算をいちばん近い 500 円単位にする（例：4,800 → 5,000）。
func roundBudget(budget *int) *int {
	if budget == nil {
		return nil
	}
	v := (*budget + budgetUnit/2) / budgetUnit * budgetUnit
	return &v
}

// buildMaterialBreakdown は素材の内訳を人数の多い順に並べ、日本語名をつける。
func buildMaterialBreakdown(counts map[string]int, names map[string]string) []MaterialCount {
	out := make([]MaterialCount, 0, len(counts))
	for code, n := range counts {
		name := names[code]
		if code == noMaterialCode {
			name = noMaterialLabel
		}
		if name == "" {
			name = code // マスタにない素材（ふつうは起きない）はコードのまま出す
		}
		out = append(out, MaterialCount{Code: code, NameJa: name, PeopleCount: n})
	}
	slices.SortFunc(out, func(a, b MaterialCount) int {
		return cmp.Or(
			cmp.Compare(b.PeopleCount, a.PeopleCount), // 人数の多い順
			cmp.Compare(noneLast(a), noneLast(b)),     // 同じ人数なら「素材の指定なし」を最後に
			cmp.Compare(a.Code, b.Code),               // それでも同じならコード順（毎回同じ順にするため）
		)
	})
	return out
}

func noneLast(m MaterialCount) int {
	if m.Code == noMaterialCode {
		return 1
	}
	return 0
}
