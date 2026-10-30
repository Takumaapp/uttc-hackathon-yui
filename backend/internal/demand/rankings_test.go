package demand

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/uttc-hackathon/backend/internal/user"
)

func genre(rank int, category, color string, height int, target string, people int) Genre {
	g := Genre{Rank: rank, CategoryCode: category, CategoryName: category, PeopleCount: people, BudgetMedian: ptr(5000)}
	if color != "" {
		g.ColorCode, g.ColorName = ptr(color), ptr(color)
	}
	if height != 0 {
		g.HeightBucket = ptr(height)
	}
	if target != "" {
		g.GenderTarget = ptr(target)
	}
	return g
}

func TestViewerMatches(t *testing.T) {
	mens170 := Viewer{HeightBucket: ptr(170), Target: ptr("mens")}
	both160 := Viewer{HeightBucket: ptr(160)} // 「どちらも」
	tests := []struct {
		name string
		v    Viewer
		g    Genre
		want bool
	}{
		{"same bucket", mens170, genre(1, "jacket", "black", 170, "mens", 5), true},
		{"+5cm is ok", mens170, genre(1, "jacket", "black", 175, "mens", 5), true},
		{"+10cm is not", mens170, genre(1, "jacket", "black", 180, "mens", 5), false},
		{"unisex genre", mens170, genre(1, "denim", "blue", 170, "unisex", 5), true},
		{"womens genre for mens", mens170, genre(1, "coat", "beige", 170, "womens", 5), false},
		{"no height / no target genre", mens170, genre(1, "coat", "", 0, "", 5), true},
		{"both: womens is ok", both160, genre(1, "coat", "beige", 160, "womens", 5), true},
		{"both: mens is ok", both160, genre(1, "jacket", "black", 165, "mens", 5), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.v.matches(tt.g); got != tt.want {
				t.Errorf("matches = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGrowthOfHidesSmallCounts(t *testing.T) {
	if g, _ := growthOf(2, 0); g != nil {
		t.Errorf("fewer than 3 people now: growth must be hidden, got %+v", g)
	}
	if g, _ := growthOf(5, 2); g == nil || !g.IsNew || g.Percent != nil {
		t.Errorf("before < 3: only isNew (the percent would reveal the small count), got %+v", g)
	}
	if g, _ := growthOf(7, 3); g == nil || g.IsNew || g.Percent == nil || *g.Percent != 133 {
		t.Errorf("3 → 7 should be +133%%, got %+v", g)
	}
}

// rankingEnv はランキングのテスト用：いまの回と 7 日前の回があり、taro（170・男性）が登録済み。
func rankingEnv() (*fakeRepository, *Usecase) {
	at := time.Date(2026, 10, 30, 3, 0, 0, 0, time.UTC)
	repo := &fakeRepository{
		latestAt: at, hasSnapshot: true,
		snapshot: []Genre{
			genre(1, "jacket", "black", 170, "mens", 8),
			genre(2, "down_jacket", "navy", 175, "mens", 7),
			genre(3, "knit", "red", 155, "womens", 5),
			genre(4, "one_piece", "black", 160, "womens", 2),
		},
		baseAt: at.Add(-7 * 24 * time.Hour),
		base: []Genre{
			genre(1, "jacket", "black", 170, "mens", 5),
			genre(2, "down_jacket", "navy", 175, "mens", 3),
		},
	}
	taro := user.User{DisplayName: "taro", HeightCm: ptr(171), Gender: user.GenderMale}
	return repo, NewUsecase(repo, fakeUsers{taro.ID: taro})
}

func TestRankingsMatchesMeAndForMe(t *testing.T) {
	_, uc := rankingEnv()

	anon, err := uc.Rankings(context.Background(), "", RankingFilter{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if anon.Items[0].MatchesMe != nil {
		t.Error("matchesMe must not be set for anonymous viewers")
	}

	mine, err := uc.Rankings(context.Background(), "uid-taro", RankingFilter{Limit: 20, ForMe: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(mine.Items) != 2 || mine.Items[0].Category.Code != "jacket" || mine.Items[1].Category.Code != "down_jacket" {
		t.Fatalf("forMe should keep only 170±5 mens/unisex genres: %+v", mine.Items)
	}
	if mine.Items[0].MatchesMe == nil || !*mine.Items[0].MatchesMe {
		t.Error("matchesMe should be true")
	}

	if _, err := uc.Rankings(context.Background(), "", RankingFilter{ForMe: true}); !errors.Is(err, ErrLoginRequired) {
		t.Errorf("forMe without login: err = %v", err)
	}
}

func TestRankingsGrowth(t *testing.T) {
	_, uc := rankingEnv()

	got, err := uc.Rankings(context.Background(), "", RankingFilter{Limit: 20, Sort: SortGrowth})
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseSnapshotAt == nil {
		t.Fatal("baseSnapshotAt should be set")
	}
	// 少数（ワンピース 2 人）は急上昇に出さない。knit は前の回になかった → isNew で伸び率がいちばん大きい
	codes := []string{}
	for _, it := range got.Items {
		codes = append(codes, it.Category.Code)
	}
	if strings.Join(codes, ",") != "knit,down_jacket,jacket" {
		t.Fatalf("growth order = %v", codes)
	}
	if !got.Items[0].Growth.IsNew || got.Items[0].Growth.Percent != nil || *got.Items[0].GrowthRank != 1 {
		t.Errorf("knit: %+v", got.Items[0].Growth)
	}
	if p := got.Items[1].Growth.Percent; p == nil || *p != 133 {
		t.Errorf("down_jacket percent = %v", p)
	}

	// 人気順でも growth は各行につく（少数の行は null）
	people, _ := uc.Rankings(context.Background(), "", RankingFilter{Limit: 20})
	if people.Items[0].Growth == nil || *people.Items[0].Growth.Percent != 60 || people.Items[3].Growth != nil {
		t.Errorf("people sort growth: %+v / %+v", people.Items[0].Growth, people.Items[3].Growth)
	}
}

func TestLikelyItems(t *testing.T) {
	repo, uc := rankingEnv()
	repo.standby = []StandbyItem{{Title: "黒のスウェードジャケット"}}

	got, err := uc.LikelyItems(context.Background(), "uid-taro")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || *got.HeightBucket != 170 || *got.GenderTarget != "mens" {
		t.Fatalf("got %+v", got)
	}
	if want := "あなたと同じ170cm前後・メンズ向けの「black／jacket」が人気1位です"; got.Items[0].Message != want {
		t.Errorf("message = %q", got.Items[0].Message)
	}
	if len(got.Items[0].MyStandbyItems) != 1 {
		t.Error("my standby items should be attached")
	}

	if _, err := uc.LikelyItems(context.Background(), "uid-nobody"); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("unregistered: err = %v", err)
	}
}

func TestLikelyItemsNeedsHeight(t *testing.T) {
	noHeight := user.User{DisplayName: "nh", Gender: user.GenderFemale}
	repo, _ := rankingEnv()
	uc := NewUsecase(repo, fakeUsers{noHeight.ID: noHeight})
	got, err := uc.LikelyItems(context.Background(), "uid-nh")
	if err != nil {
		t.Fatal(err)
	}
	if got.Reason == nil || *got.Reason != "HEIGHT_NOT_SET" || len(got.Items) != 0 || got.Items == nil {
		t.Errorf("got %+v", got)
	}
}
