package item

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// countingSeekers は「探している人」を数えた回数と、渡された ID を記録する偽物（N+1 になっていないかを見る）。
type countingSeekers struct {
	calls int
	ids   []uuid.UUID
}

func (c *countingSeekers) CountSeekersForItems(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	c.calls++
	c.ids = append(c.ids, ids...)
	out := map[uuid.UUID]int{}
	for _, id := range ids {
		out[id] = 5
	}
	return out, nil
}

func summaries(coViewers ...int) []Summary {
	out := make([]Summary, len(coViewers))
	for i, n := range coViewers {
		out[i] = Summary{ID: uuid.New(), Title: "t", CoViewers: n}
	}
	return out
}

func TestCoViewPrivacy(t *testing.T) {
	tests := []struct {
		name      string
		coViewers []int
		want      int // 出る件数（0 なら列ごと隠す）
	}{
		{"何もない", nil, 0},
		{"2 人以上が 1 件だけなら隠す", []int{5}, 0},
		{"2 人以上が 2 件なら出す", []int{3, 2}, 2},
		{"1 人だけの商品は外す", []int{4, 2, 1}, 2},
		{"1 人だけの商品を外すと 1 件しか残らないなら隠す", []int{2, 1, 1}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := coViewPrivacy(summaries(tt.coViewers...))
			if len(got) != tt.want {
				t.Fatalf("got %d items, want %d", len(got), tt.want)
			}
			for _, it := range got {
				if it.CoViewers < coViewMinViewers {
					t.Errorf("item with %d co-viewers leaked", it.CoViewers)
				}
			}
		})
	}
}

func TestRelaxStepsOrder(t *testing.T) {
	parentOf := func(code string) (string, bool) {
		if code == "jacket" {
			return "outerwear", true
		}
		return "", false
	}
	p := SearchParams{
		Category: ptr("jacket"), Colors: []string{"black"}, Materials: []string{"leather"},
		Size: ptr("M"), Height: ptr(170), Gender: ptr("mens"),
		PriceMin: ptr(1000), PriceMax: ptr(3000), ConditionMin: ptr(2), Keywords: []string{"ヴィンテージ"},
	}
	steps := relaxSteps(p, parentOf)
	want := [][]string{
		{"size", "height"},
		{"size", "height", "color", "material"},
		{"size", "height", "color", "material", "price", "condition"},
		{"size", "height", "color", "material", "price", "condition", "category"},
		{"size", "height", "color", "material", "price", "condition", "category", "keyword"},
	}
	if len(steps) != len(want) {
		t.Fatalf("got %d steps, want %d", len(steps), len(want))
	}
	for i, s := range steps {
		if !slices.Equal(s.relaxed, want[i]) {
			t.Errorf("step %d relaxed = %v, want %v", i, s.relaxed, want[i])
		}
		// どちら向けの服はどの段でも外さない
		if s.params.Gender == nil || *s.params.Gender != "mens" {
			t.Errorf("step %d dropped gender", i)
		}
	}
	// 段ごとの中身：前の段で外した条件は外したまま
	if s := steps[0].params; s.Size != nil || s.Height != nil || len(s.Colors) == 0 {
		t.Errorf("step 0 params wrong: %+v", s)
	}
	if s := steps[1].params; len(s.Colors) != 0 || len(s.Materials) != 0 || s.PriceMax == nil {
		t.Errorf("step 1 params wrong: %+v", s)
	}
	if s := steps[2].params; s.PriceMin != nil || s.PriceMax != nil || s.ConditionMin != nil || *s.Category != "jacket" {
		t.Errorf("step 2 params wrong: %+v", s)
	}
	if s := steps[3].params; *s.Category != "outerwear" || len(s.Keywords) == 0 {
		t.Errorf("step 3 params wrong: %+v", s)
	}
	if s := steps[4].params; len(s.Keywords) != 0 {
		t.Errorf("step 4 params wrong: %+v", s)
	}
	// 元の条件は変えない
	if p.Size == nil || len(p.Colors) != 1 || *p.Category != "jacket" {
		t.Errorf("input params were modified: %+v", p)
	}
}

func TestRelaxStepsSkipsUnsetConditions(t *testing.T) {
	// 色と親カテゴリだけ：サイズ・価格の段は飛ばす。親カテゴリはそれ以上広げない
	parentOf := func(string) (string, bool) { return "", false }
	steps := relaxSteps(SearchParams{Category: ptr("outerwear"), Colors: []string{"red"}}, parentOf)
	if len(steps) != 1 || !slices.Equal(steps[0].relaxed, []string{"color"}) {
		t.Fatalf("steps = %+v", steps)
	}
	if got := relaxSteps(SearchParams{}, parentOf); len(got) != 0 {
		t.Fatalf("no condition should give no steps, got %+v", got)
	}
}

func TestSimilarSearchStopsAtFirstHit(t *testing.T) {
	e := newTestEnv()
	hit := Summary{ID: uuid.New(), Title: "黒くないジャケット", ThumbnailPath: "p/1.jpg"}
	// 色の条件があるあいだは 0 件、外すと見つかる
	e.repo.searchFn = func(p SearchParams) []Summary {
		if len(p.Colors) > 0 {
			return nil
		}
		return []Summary{hit}
	}
	seekers := &countingSeekers{}
	e.uc.UseDemand(DemandDeps{Seekers: seekers})

	res, err := e.uc.SimilarSearch(context.Background(), "", SearchParams{
		Category: ptr("jacket"), Colors: []string{"black"}, Size: ptr("M"), PriceMax: ptr(3000),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Relaxed, []string{"size", "color"}) {
		t.Errorf("relaxed = %v", res.Relaxed)
	}
	if len(res.Items) != 1 || res.Items[0].ID != hit.ID || res.Items[0].ThumbnailURL == nil {
		t.Errorf("items = %+v", res.Items)
	}
	if res.Items[0].DemandPeopleLabel == nil {
		t.Error("demand label missing")
	}
	// サイズだけ外した段 → 色も外した段、の 2 回で止まる（価格はゆるめない）
	if len(e.repo.searchCalls) != 2 {
		t.Fatalf("search called %d times", len(e.repo.searchCalls))
	}
	last := e.repo.searchCalls[1]
	if last.PriceMax == nil || last.Limit != recommendLimit || last.Sort != SortNew {
		t.Errorf("last search params = %+v", last)
	}
}

func TestSimilarSearchNothingFound(t *testing.T) {
	e := newTestEnv()
	e.repo.searchFn = func(SearchParams) []Summary { return nil }
	res, err := e.uc.SimilarSearch(context.Background(), "", SearchParams{Category: ptr("jacket"), Colors: []string{"black"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Items == nil || len(res.Items) != 0 || res.Relaxed == nil || len(res.Relaxed) != 0 {
		t.Errorf("want empty arrays, got %+v", res)
	}
	// 色を外す → ジャケットをアウターに広げる、の 2 段
	if len(e.repo.searchCalls) != 2 || *e.repo.searchCalls[1].Category != "outerwear" {
		t.Errorf("calls = %+v", e.repo.searchCalls)
	}
}

func TestRecommendations(t *testing.T) {
	e := newTestEnv()
	x := uuid.New()
	e.repo.reactions().targets[x] = ReactionTarget{SellerID: e.alice, Status: StatusListed}
	seekers := &countingSeekers{}
	e.uc.UseDemand(DemandDeps{Seekers: seekers})

	t.Run("一緒に見た人が足りないと列を隠す・探している人は 1 回で数える", func(t *testing.T) {
		e.repo.coViewed = summaries(3)
		e.repo.similar = summaries(0, 0, 0)
		seekers.calls, seekers.ids = 0, nil
		res, err := e.uc.Recommendations(context.Background(), "uid-bob", x.String())
		if err != nil {
			t.Fatal(err)
		}
		if res.CoViewed == nil || len(res.CoViewed) != 0 {
			t.Errorf("coViewed should be an empty array, got %+v", res.CoViewed)
		}
		if len(res.Similar) != 3 || res.Similar[0].DemandPeopleLabel == nil {
			t.Errorf("similar = %+v", res.Similar)
		}
		if seekers.calls != 1 {
			t.Errorf("seekers counted %d times, want 1", seekers.calls)
		}
	})

	t.Run("2 件以上あれば両方の列を出す（探している人は 2 つの列をまとめて 1 回）", func(t *testing.T) {
		e.repo.coViewed = summaries(4, 2)
		e.repo.similar = summaries(0)
		seekers.calls, seekers.ids = 0, nil
		res, err := e.uc.Recommendations(context.Background(), "", x.String())
		if err != nil {
			t.Fatal(err)
		}
		if len(res.CoViewed) != 2 || len(res.Similar) != 1 {
			t.Fatalf("got %d / %d", len(res.CoViewed), len(res.Similar))
		}
		if seekers.calls != 1 || len(seekers.ids) != 3 {
			t.Errorf("seekers calls=%d ids=%d", seekers.calls, len(seekers.ids))
		}
	})

	t.Run("非表示・他人のスタンバイ品・ない商品は 404", func(t *testing.T) {
		hidden, standby := uuid.New(), uuid.New()
		e.repo.reactions().targets[hidden] = ReactionTarget{SellerID: e.alice, Status: StatusListed, Hidden: true}
		e.repo.reactions().targets[standby] = ReactionTarget{SellerID: e.alice, Status: StatusStandby}
		for _, id := range []string{hidden.String(), standby.String(), uuid.NewString(), "not-a-uuid"} {
			if _, err := e.uc.Recommendations(context.Background(), "uid-bob", id); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s: err = %v, want ErrNotFound", id, err)
			}
		}
		// 本人のスタンバイ品なら出す
		if _, err := e.uc.Recommendations(context.Background(), "uid-alice", standby.String()); err != nil {
			t.Errorf("owner standby: %v", err)
		}
	})
}

// カテゴリが読めず、色とキーワードしかない検索：全部外した段（＝何でも出る段）は作らない
func TestRelaxStepsNeverDropEverything(t *testing.T) {
	parentOf := func(string) (string, bool) { return "", false }
	steps := relaxSteps(SearchParams{Colors: []string{"purple"}, Keywords: []string{"ヴィンテージ", "ポンチョ"}}, parentOf)
	if len(steps) != 1 || !slices.Equal(steps[0].relaxed, []string{"color"}) || len(steps[0].params.Keywords) == 0 {
		t.Fatalf("色だけ外してキーワードは残すはず: %+v", steps)
	}
	// 色だけの検索：色を外すと何でも出るので、段を作らない
	if got := relaxSteps(SearchParams{Colors: []string{"purple"}}, parentOf); len(got) != 0 {
		t.Fatalf("色だけの検索は段なし: %+v", got)
	}
	// カテゴリが読めているときは、キーワードを外してもカテゴリが残る
	steps = relaxSteps(SearchParams{Category: ptr("poncho"), Keywords: []string{"ヴィンテージ"}}, parentOf)
	if len(steps) != 1 || steps[0].params.Category == nil {
		t.Fatalf("カテゴリは残るはず: %+v", steps)
	}
}
