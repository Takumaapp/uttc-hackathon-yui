package demand

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeRepository は DB の代わりに、決めておいたジャンルを返す偽物。
type fakeRepository struct {
	latestAt    time.Time
	hasSnapshot bool
	snapshot    []Genre
	baseAt      time.Time // 急上昇で比べる前の回（ゼロなら「ない」）
	base        []Genre
	standby     []StandbyItem
	live        []Genre

	liveCalled   bool
	savedAt      time.Time
	deleteBefore time.Time
}

func (f *fakeRepository) LatestSnapshotAt(context.Context) (time.Time, bool, error) {
	return f.latestAt, f.hasSnapshot, nil
}

func (f *fakeRepository) SnapshotGenres(_ context.Context, at time.Time, _ RankingFilter) ([]Genre, error) {
	if !f.baseAt.IsZero() && at.Equal(f.baseAt) {
		return f.base, nil
	}
	return f.snapshot, nil
}

func (f *fakeRepository) LiveGenres(context.Context, RankingFilter) ([]Genre, error) {
	f.liveCalled = true
	return f.live, nil
}

func (f *fakeRepository) MaterialNames(context.Context) (map[string]string, error) {
	return map[string]string{"leather": "レザー", "suede": "スウェード"}, nil
}

func (f *fakeRepository) SaveSnapshot(_ context.Context, at time.Time) (int64, error) {
	f.savedAt = at
	return 8, nil
}

func (f *fakeRepository) DeleteSnapshotsBefore(_ context.Context, before time.Time) (int64, error) {
	f.deleteBefore = before
	return 0, nil
}

func blackJacket(people int) Genre {
	return Genre{
		Rank:         1,
		CategoryCode: "jacket", CategoryName: "ジャケット",
		ColorCode: ptr("black"), ColorName: ptr("ブラック"),
		HeightBucket:     ptr(170),
		GenderTarget:     ptr("mens"),
		PeopleCount:      people,
		BudgetMedian:     ptr(4800),
		ConditionMinMode: ptr(3),
		MaterialCounts:   map[string]int{"leather": 1, "none": 1},
	}
}

func TestToPublicHidesGroupsSmallerThanThree(t *testing.T) {
	for _, people := range []int{1, 2} {
		got := toPublic(blackJacket(people), nil)

		if got.PeopleCount != nil {
			t.Errorf("people=%d: peopleCount should be hidden, got %d", people, *got.PeopleCount)
		}
		if got.PeopleLabel != "少数" {
			t.Errorf("people=%d: peopleLabel = %q, want 少数", people, got.PeopleLabel)
		}
		if got.BudgetCenter != nil {
			t.Errorf("people=%d: budgetCenter should be hidden, got %d", people, *got.BudgetCenter)
		}
		if got.MaterialBreakdown == nil || len(got.MaterialBreakdown) != 0 {
			t.Errorf("people=%d: materialBreakdown should be an empty list, got %#v", people, got.MaterialBreakdown)
		}
	}
}

func TestToPublicShowsGroupsOfThreeOrMore(t *testing.T) {
	g := blackJacket(5)
	g.MaterialCounts = map[string]int{"suede": 1, "none": 2, "leather": 2}

	got := toPublic(g, map[string]string{"leather": "レザー", "suede": "スウェード"})

	if got.PeopleCount == nil || *got.PeopleCount != 5 || got.PeopleLabel != "5人" {
		t.Errorf("people: got %v / %q", got.PeopleCount, got.PeopleLabel)
	}
	if got.BudgetCenter == nil || *got.BudgetCenter != 5000 {
		t.Errorf("budgetCenter should be rounded to 500 yen: got %v", got.BudgetCenter)
	}
	want := []MaterialCount{
		{Code: "leather", NameJa: "レザー", PeopleCount: 2},
		{Code: "none", NameJa: "素材の指定なし", PeopleCount: 2}, // 同じ人数なら「指定なし」は後ろ
		{Code: "suede", NameJa: "スウェード", PeopleCount: 1},
	}
	if !reflect.DeepEqual(got.MaterialBreakdown, want) {
		t.Errorf("materialBreakdown:\n got  %+v\n want %+v", got.MaterialBreakdown, want)
	}
}

func TestBuildLabel(t *testing.T) {
	full := blackJacket(5)

	noHeight := blackJacket(5)
	noHeight.HeightBucket = nil

	onlyCategory := Genre{CategoryName: "コート"}

	womens := blackJacket(5)
	womens.GenderTarget = ptr("womens")

	tests := []struct {
		name string
		g    Genre
		want string
	}{
		{"all parts", full, "ブラック／ジャケット／170cm前後／メンズ"},
		{"no height", noHeight, "ブラック／ジャケット／メンズ"},
		{"only category", onlyCategory, "コート"},
		{"womens", womens, "ブラック／ジャケット／170cm前後／レディース"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildLabel(tt.g); got != tt.want {
				t.Errorf("buildLabel = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRankingsUsesLatestSnapshot(t *testing.T) {
	at := time.Date(2026, 10, 26, 3, 0, 0, 0, time.UTC)
	repo := &fakeRepository{latestAt: at, hasSnapshot: true, snapshot: []Genre{blackJacket(12)}}

	got, err := NewUsecase(repo, nil).Rankings(context.Background(), "", RankingFilter{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if repo.liveCalled {
		t.Error("should not compute live when a snapshot exists")
	}
	if !got.SnapshotAt.Equal(at) || len(got.Items) != 1 || got.Items[0].PeopleLabel != "12人" {
		t.Errorf("got %+v", got)
	}
}

func TestRankingsFallsBackToLiveWhenNoSnapshot(t *testing.T) {
	now := time.Date(2026, 10, 26, 3, 0, 0, 0, time.UTC)
	repo := &fakeRepository{live: []Genre{blackJacket(2)}}
	uc := NewUsecase(repo, nil)
	uc.now = func() time.Time { return now }

	got, err := uc.Rankings(context.Background(), "", RankingFilter{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if !repo.liveCalled {
		t.Fatal("should compute live when there is no snapshot")
	}
	// ビューから計算した場合も、少数の置きかえは同じようにかかる
	if !got.SnapshotAt.Equal(now) || got.Items[0].PeopleLabel != "少数" {
		t.Errorf("got %+v", got)
	}
}

func TestRefreshSnapshotDeletesOldSnapshots(t *testing.T) {
	now := time.Date(2026, 10, 26, 3, 0, 0, 999, time.UTC)
	repo := &fakeRepository{}
	uc := NewUsecase(repo, nil)
	uc.now = func() time.Time { return now }

	got, err := uc.RefreshSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wantAt := time.Date(2026, 10, 26, 3, 0, 0, 0, time.UTC)
	if !repo.savedAt.Equal(wantAt) || !got.OK || got.Rows != 8 {
		t.Errorf("got %+v, savedAt %v", got, repo.savedAt)
	}
	if want := wantAt.AddDate(0, 0, -35); !repo.deleteBefore.Equal(want) {
		t.Errorf("deleteBefore = %v, want %v", repo.deleteBefore, want)
	}
}

func (f *fakeRepository) SnapshotNear(_ context.Context, target, from, to time.Time) (time.Time, bool, error) {
	if f.baseAt.IsZero() || f.baseAt.Before(from) || f.baseAt.After(to) {
		return time.Time{}, false, nil
	}
	return f.baseAt, true, nil
}

func (f *fakeRepository) StandbyItemsForGenre(context.Context, uuid.UUID, string, *string) ([]StandbyItem, error) {
	return f.standby, nil
}
