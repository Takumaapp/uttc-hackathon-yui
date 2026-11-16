package demand

import (
	"context"
	"net/url"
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

// 「探している人」を数える SQL（CountSeekersForItems）と、人の ID を返す SQL（ListSeekerIDsForItem）は、同じ当てはまり方でなければならない
// （探している人にオファーを送る受け取り手を、数えた人と同じにするため）。色・対象・身長・閲覧だけ・出品者本人を混ぜて、人数と ID の数が一致するか見る。
func TestListSeekerIDsMatchesCountDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	ids := seedUsers(t, pool, 9)
	seller := ids[8]
	var itemID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO items (seller_id, status, title, category_code, color_code, gender_target, condition, price,
			shipping_method, listed_at, fit_height_min, fit_height_max, fit_height_source)
		VALUES ($1, 'listed', 'match', 'jacket', 'navy', 'mens', 3, 4200, 'postal', now(), 226, 230, 'seller') RETURNING id`, seller).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM items WHERE id = $1`, itemID) })
	ins := func(uid uuid.UUID, typ string, colors []string, gender *string, height *int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes, gender_target, height_bucket, height_source)
			VALUES ($1, $2, 'jacket', $3, $4, $5::integer, CASE WHEN $5::integer IS NULL THEN NULL ELSE 'filter' END)`, uid, typ, append([]string{}, colors...), gender, height); err != nil {
			t.Fatal(err)
		}
	}
	mens, womens := "mens", "womens"
	h230, h200 := 230, 200
	ins(ids[0], "filtered_search", []string{"navy"}, &mens, &h230)
	ins(ids[0], "filtered_search", nil, nil, nil)               // 同じ人は 1 人
	ins(ids[1], "filtered_search", nil, nil, nil)               // 何も絞らない
	ins(ids[2], "filtered_search", []string{"black"}, nil, nil) // 色が合わない
	ins(ids[3], "filtered_search", nil, &womens, nil)           // 対象が合わない
	ins(ids[4], "filtered_search", nil, nil, &h200)             // 身長が合わない
	ins(ids[5], "view", nil, nil, nil)                          // 見ただけ
	ins(ids[6], "filtered_search", []string{"navy"}, nil, &h230)
	ins(seller, "filtered_search", nil, nil, nil) // 出品者本人
	ins(ids[7], "filtered_search", nil, &mens, nil)

	repo := NewRepository(pool)
	counts, err := repo.CountSeekersForItems(ctx, []uuid.UUID{itemID})
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.SeekerIDsForItem(ctx, itemID)
	if err != nil {
		t.Fatal(err)
	}
	if counts[itemID] != len(got) {
		t.Fatalf("count = %d, ids = %d", counts[itemID], len(got))
	}
	in := map[uuid.UUID]bool{}
	for _, id := range got {
		in[id] = true
	}
	for i, want := range map[int]bool{0: true, 1: true, 2: false, 3: false, 4: false, 5: false, 6: true, 7: true, 8: false} {
		if in[ids[i]] != want {
			t.Errorf("user %d included = %v, want %v", i, in[ids[i]], want)
		}
	}
	// 需要の共有をやめた人は、候補から外れる（数えには影響しない設計：オプトアウトした人はそもそも記録されない）
	if _, err := pool.Exec(ctx, `UPDATE users SET demand_opt_out = true WHERE id = $1`, ids[1]); err != nil {
		t.Fatal(err)
	}
	got, err = repo.SeekerIDsForItem(ctx, itemID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range got {
		if id == ids[1] {
			t.Error("opted-out user must be excluded")
		}
	}
}

// fakeSeekerRepo は、数えるときに除いた人（exclude）を覚える偽物。
type fakeSeekerRepo struct{ exclude uuid.UUID }

func (f *fakeSeekerRepo) CountSeekersForCondition(_ context.Context, _ SeekerCondition, exclude uuid.UUID) (SeekerCount, error) {
	f.exclude = exclude
	return SeekerCount{People: 5}, nil
}

func (f *fakeSeekerRepo) MyGenreHints(context.Context, uuid.UUID) ([]GenreHint, error) {
	return nil, nil
}

// includeMe のときだけ自分も数える（さがす画面）。ふだんの出品フォームは自分を除く。
func TestSeekersIncludeMe(t *testing.T) {
	taro := newUser("taro", nil, "male", false)
	repo := &fakeSeekerRepo{}
	uc := NewUsecase(nil, fakeUsers{taro.ID: taro})
	uc.UseSeekers(repo)
	ctx := context.Background()

	if _, err := uc.Seekers(ctx, "uid-taro", SeekerCondition{CategoryCode: "jacket", GenderTarget: "unisex"}); err != nil {
		t.Fatal(err)
	}
	if repo.exclude != taro.ID {
		t.Errorf("ふだんは自分を除くはず: %v", repo.exclude)
	}
	if _, err := uc.Seekers(ctx, "uid-taro", SeekerCondition{CategoryCode: "jacket", GenderTarget: "unisex", IncludeMe: true}); err != nil {
		t.Fatal(err)
	}
	if repo.exclude != uuid.Nil {
		t.Errorf("includeMe は誰も除かないはず: %v", repo.exclude)
	}
}

func TestParseSeekerConditionIncludeMe(t *testing.T) {
	c, errs := parseSeekerCondition(url.Values{"category": {"jacket"}, "includeMe": {"true"}})
	if len(errs) > 0 || !c.IncludeMe {
		t.Errorf("includeMe=true: %+v %v", c, errs)
	}
	c, errs = parseSeekerCondition(url.Values{"category": {"jacket"}})
	if len(errs) > 0 || c.IncludeMe {
		t.Errorf("省略は false: %+v %v", c, errs)
	}
	if _, errs = parseSeekerCondition(url.Values{"category": {"jacket"}, "includeMe": {"yes"}}); len(errs) == 0 {
		t.Error("includeMe=yes は不正")
	}
}

// 本物の DB：色を指定しない条件（さがすで「ジャケット」だけ、など）は、どの色を探している人も数える（2026-11-16。
// 前は「色を指定せずに探した人」だけを数えていて、黒のジャケットを探している人が多くても「少数」と出ていた）。
// 身長を指定しないときと同じ扱い。色を指定したときは、今までどおりその色か色なしの人だけ。
func TestCountSeekersAnyColorOnDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	repo := NewRepository(pool)
	other := seedUsers(t, pool, 1)[0] // 除外する人（だれでもよい）
	minH, maxH := 225, 225            // 高さは 5 の倍数だけ（230 のほかのテストとは 223〜227 の幅で重ならない）
	count := func(color *string) int {
		t.Helper()
		got, err := repo.CountSeekersForCondition(ctx, SeekerCondition{CategoryCode: "jacket", ColorCode: color,
			GenderTarget: "unisex", FitHeightMin: &minH, FitHeightMax: &maxH}, other)
		if err != nil {
			t.Fatal(err)
		}
		return got.People
	}
	navy := "navy"
	beforeAny, beforeNavy := count(nil), count(&navy)

	ids := seedUsers(t, pool, 3)
	for i, colors := range [][]string{{"black"}, {"navy"}, {}} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes,
			height_bucket, height_source, gender_target) VALUES ($1, 'filtered_search', 'jacket', $2, 225, 'filter', 'mens')`,
			ids[i], colors); err != nil {
			t.Fatal(err)
		}
	}
	if d := count(nil) - beforeAny; d != 3 {
		t.Errorf("色なしの条件は 3 人とも数えるはず: +%d", d)
	}
	if d := count(&navy) - beforeNavy; d != 2 {
		t.Errorf("navy の条件は navy と色なしの 2 人のはず: +%d", d)
	}
}
