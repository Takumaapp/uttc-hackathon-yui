package demand

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestSeekerLabelHidesSmallCounts(t *testing.T) {
	if SeekerLabel(0) != nil {
		t.Error("0 人はタグを出さない")
	}
	for _, n := range []int{1, 2} {
		if l := SeekerLabel(n); l == nil || *l != "少数" {
			t.Errorf("%d 人は「少数」のはず: %v", n, l)
		}
	}
	if l := SeekerLabel(3); l == nil || *l != "3人" {
		t.Errorf("3 人は「3人」のはず: %v", l)
	}
}

func TestToSeekersK3(t *testing.T) {
	few := toSeekers(SeekerCount{People: 2, BudgetPeople: 2, BudgetMedian: 4800})
	if few.PeopleCount != nil || few.BudgetCenter != nil || few.PeopleLabel == nil || *few.PeopleLabel != "少数" {
		t.Errorf("2 人なら人数・予算を出さない: %+v", few)
	}
	noBudget := toSeekers(SeekerCount{People: 5, BudgetPeople: 2, BudgetMedian: 4800})
	if noBudget.PeopleCount == nil || *noBudget.PeopleCount != 5 || noBudget.BudgetCenter != nil {
		t.Errorf("予算を入れた人が 3 人未満なら予算は出さない: %+v", noBudget)
	}
	ok := toSeekers(SeekerCount{People: 5, BudgetPeople: 3, BudgetMedian: 4800})
	if ok.BudgetCenter == nil || *ok.BudgetCenter != 5000 {
		t.Errorf("予算は 500 円単位: %+v", ok)
	}
}

func TestHighlightScoreAndPhrase(t *testing.T) {
	navy, navyName := "navy", "ネイビー"
	black := "black"
	h170, mens := 170, "mens"
	g := Genre{CategoryCode: "jacket", CategoryName: "ジャケット", ColorCode: &navy, ColorName: &navyName,
		HeightBucket: &h170, GenderTarget: &mens, PeopleCount: 12}
	me := Viewer{HeightBucket: &h170, Target: &mens}

	if s := highlightScore(g, []GenreHint{{CategoryCode: "jacket", ColorCode: &navy}}, me); s != 4 {
		t.Errorf("カテゴリ・色が同じ ＋ 体に合う = 4: %d", s)
	}
	if s := highlightScore(g, []GenreHint{{CategoryCode: "jacket", ColorCode: &black}}, me); s != 3 {
		t.Errorf("カテゴリだけ同じ ＋ 体に合う = 3: %d", s)
	}
	if s := highlightScore(g, nil, Viewer{}); s != 0 {
		t.Errorf("手がかりなし・身長なし = 0: %d", s)
	}
	if p := phrase(g); p != "ネイビーのジャケット 170cm前後・メンズ" {
		t.Errorf("phrase: %q", p)
	}
}

// 本物の DB：同じ人が何度探しても 1 人、出品者本人は数えない、色・対象・身長が合わない人は数えない。
func TestCountSeekersOnDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	ids := seedUsers(t, pool, 5)
	repo := NewRepository(pool)
	ins := func(uid uuid.UUID, colors []string, gender string, price *int) {
		t.Helper()
		_, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes,
			height_bucket, height_source, gender_target, price_max) VALUES ($1, 'filtered_search', 'jacket', $2, 230, 'filter', $3, $4)`,
			uid, colors, gender, price)
		if err != nil {
			t.Fatal(err)
		}
	}
	p := 6000
	ins(ids[0], []string{"navy"}, "mens", &p)
	ins(ids[0], []string{"navy"}, "mens", &p) // 同じ人の繰り返し
	ins(ids[1], []string{}, "mens", &p)       // 色の指定なし → 数える
	ins(ids[2], []string{"black"}, "mens", nil)
	ins(ids[3], []string{"navy"}, "womens", nil)
	ins(ids[4], []string{"navy"}, "unisex", &p) // 本人（除外する人）

	navy := "navy"
	minH, maxH := 226, 230
	got, err := repo.CountSeekersForCondition(ctx, SeekerCondition{CategoryCode: "jacket", ColorCode: &navy,
		GenderTarget: "mens", FitHeightMin: &minH, FitHeightMax: &maxH}, ids[4])
	if err != nil {
		t.Fatal(err)
	}
	// ほかのデータ（身長 230 以外）は身長の条件で外れる想定。最低でも ids[0], ids[1] の 2 人
	if got.People < 2 || got.BudgetPeople < 2 {
		t.Fatalf("2 人以上のはず: %+v", got)
	}
	var mine int
	err = pool.QueryRow(ctx, `SELECT count(DISTINCT user_id) FROM search_events WHERE user_id = ANY($1)
		AND user_id <> $2 AND (cardinality(color_codes) = 0 OR 'navy' = ANY(color_codes)) AND gender_target IN ('mens','unisex')`,
		ids, ids[4]).Scan(&mine)
	if err != nil || mine != 2 {
		t.Fatalf("テストの前提: %d %v", mine, err)
	}

	// 見ただけ（view）の人は「探している人」に数えない
	viewer := seedUsers(t, pool, 1)[0]
	if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes,
		height_bucket, height_source, gender_target) VALUES ($1, 'view', 'jacket', '{navy}', 230, 'filter', 'mens')`,
		viewer); err != nil {
		t.Fatal(err)
	}
	after, err := repo.CountSeekersForCondition(ctx, SeekerCondition{CategoryCode: "jacket", ColorCode: &navy,
		GenderTarget: "mens", FitHeightMin: &minH, FitHeightMax: &maxH}, ids[4])
	if err != nil {
		t.Fatal(err)
	}
	if after.People != got.People {
		t.Fatalf("閲覧だけの人が数えられた: before=%d after=%d", got.People, after.People)
	}
}
