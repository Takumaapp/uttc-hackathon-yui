package item

// おすすめ（一緒に見られている商品・似た商品・ゆるめた検索）を本物の PostgreSQL で確かめる。TEST_DATABASE_URL があるときだけ動く。
// 手元の DB にはほかの商品もあるので、似た商品は件数を多めに取り、テストで作った商品だけを見る。

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/demand"
)

type recFixture struct {
	mark                                        string
	seller, other, requester, optedOut          uuid.UUID
	viewers                                     []uuid.UUID
	x, a, b, c, d, sameSeller, mine, sold, hide uuid.UUID
}

func seedRecommend(t *testing.T, pool *pgxpool.Pool) recFixture {
	t.Helper()
	ctx := context.Background()
	f := recFixture{mark: "rec" + uuid.NewString()[:8]}
	var users []uuid.UUID
	newUser := func() uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name, height_cm, gender)
			VALUES ($1, 'テスト', 170, 'male') RETURNING id`, "dbtest-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		users = append(users, id)
		return id
	}
	f.seller, f.other, f.requester, f.optedOut = newUser(), newUser(), newUser(), newUser()
	for i := 0; i < 3; i++ {
		f.viewers = append(f.viewers, newUser())
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET demand_opt_out = true WHERE id = $1`, f.optedOut); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM items WHERE seller_id = ANY($1)`, users)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, users)
	})

	type spec struct {
		seller           uuid.UUID
		status, category string
		color, brand     *string
		gender           string
		hMin, hMax       *int
		price            int
		daysAgo          int
		hidden           bool
	}
	black, white := "black", "white"
	brand, otherBrand := f.mark+"Brand", "other"
	h165, h175, h180, h190 := 165, 175, 180, 190
	newItem := func(s spec) uuid.UUID {
		var id uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO items (seller_id, status, title, category_code, color_code, brand, condition, price, shipping_method,
			                   gender_target, fit_height_min, fit_height_max, fit_height_source, listed_at, sold_at, hidden_at)
			VALUES ($1, $2, $3, $4, $5, $6, 3, $7, 'postal', $8, $9, $10,
			        CASE WHEN $9::smallint IS NULL THEN NULL ELSE 'ai' END,
			        now() - make_interval(days => $11), CASE WHEN $2 = 'sold' THEN now() END,
			        CASE WHEN $12 THEN now() END)
			RETURNING id`,
			s.seller, s.status, f.mark+" item", s.category, s.color, s.brand, s.price, s.gender, s.hMin, s.hMax, s.daysAgo, s.hidden).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// X：黒・メンズ・165〜175cm・ブランドあり・1 万円のジャケット
	f.x = newItem(spec{seller: f.seller, status: "listed", category: "jacket", color: &black, brand: &brand, gender: "mens", hMin: &h165, hMax: &h175, price: 10000, daysAgo: 1})
	// A：全部同じ（ブランドは大文字・小文字が違う）→ 4+2+2+1+1+1 = 11
	upper := " " + f.mark + "BRAND "
	f.a = newItem(spec{seller: f.other, status: "listed", category: "jacket", color: &black, brand: &upper, gender: "mens", hMin: &h165, hMax: &h175, price: 9000, daysAgo: 3})
	// B：兄弟のカテゴリ（コート）・黒・レディース・身長なし・3 万円 → 2+2 = 4
	f.b = newItem(spec{seller: f.other, status: "listed", category: "coat", color: &black, gender: "womens", price: 30000, daysAgo: 2})
	// C：同じカテゴリ・白・男女兼用・180〜190cm・別のブランド・1.2 万円 → 4+1+1 = 6
	f.c = newItem(spec{seller: f.other, status: "listed", category: "jacket", color: &white, brand: &otherBrand, gender: "unisex", hMin: &h180, hMax: &h190, price: 12000, daysAgo: 4})
	// D：別の親カテゴリ（スニーカー）→ 似た商品には出ない
	f.d = newItem(spec{seller: f.other, status: "listed", category: "sneakers", color: &black, gender: "mens", price: 10000, daysAgo: 2})
	// X と同じ出品者のジャケット（似た商品には出る。一緒に見た商品には出さない）→ 4+2+1 = 7（価格は ±40% の外）
	f.sameSeller = newItem(spec{seller: f.seller, status: "listed", category: "jacket", color: &black, gender: "mens", price: 50000, daysAgo: 5})
	// 見ている本人（requester）のジャケット・売り切れ・非表示（非表示は出品中にできないので売り切れ）→ どちらの列にも出ない
	f.mine = newItem(spec{seller: f.requester, status: "listed", category: "jacket", color: &black, gender: "mens", price: 10000, daysAgo: 1})
	f.sold = newItem(spec{seller: f.other, status: "sold", category: "jacket", color: &black, gender: "mens", price: 10000, daysAgo: 1})
	f.hide = newItem(spec{seller: f.other, status: "sold", category: "jacket", color: &black, gender: "mens", price: 10000, daysAgo: 1, hidden: true})
	return f
}

func TestSimilarItemsOnRealDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	f := seedRecommend(t, pool)
	repo := NewRepository(pool)

	got, err := repo.ListSimilar(ctx, f.x, &f.requester, 1000)
	if err != nil {
		t.Fatal(err)
	}
	scores := map[uuid.UUID]int{}
	var order []uuid.UUID
	for _, it := range got {
		if slices.Contains([]uuid.UUID{f.a, f.b, f.c, f.d, f.sameSeller, f.mine, f.sold, f.hide, f.x}, it.ID) {
			scores[it.ID] = it.SimilarScore
			order = append(order, it.ID)
		}
	}
	want := map[uuid.UUID]int{f.a: 11, f.sameSeller: 7, f.c: 6, f.b: 4}
	for id, s := range want {
		if scores[id] != s {
			t.Errorf("score of %v = %d, want %d", id, scores[id], s)
		}
	}
	if !slices.Equal(order, []uuid.UUID{f.a, f.sameSeller, f.c, f.b}) {
		t.Errorf("order = %v (a=%v same=%v c=%v b=%v)", order, f.a, f.sameSeller, f.c, f.b)
	}
	// 点数の高い順 → 新しい順に並んでいる（ほかの商品も含めて）
	for i := 1; i < len(got); i++ {
		p, q := got[i-1], got[i]
		if p.SimilarScore < q.SimilarScore || (p.SimilarScore == q.SimilarScore && p.ListedAt.Before(q.ListedAt)) {
			t.Fatalf("not sorted at %d: %+v then %+v", i, p, q)
		}
	}
	// 未ログインなら、requester の商品も候補になる
	anon, err := repo.ListSimilar(ctx, f.x, nil, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(anon, func(s Summary) bool { return s.ID == f.mine }) {
		t.Error("anonymous similar should include requester's item")
	}
	// 件数の上限
	if top, _ := repo.ListSimilar(ctx, f.x, nil, 2); len(top) != 2 {
		t.Errorf("limit: got %d", len(top))
	}
}

func TestCoViewedItemsOnRealDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	f := seedRecommend(t, pool)
	repo := NewRepository(pool)
	v1, v2, v3 := f.viewers[0], f.viewers[1], f.viewers[2]

	view := func(user uuid.UUID, items ...uuid.UUID) {
		for _, it := range items {
			if _, err := repo.TouchView(ctx, it, user); err != nil {
				t.Fatal(err)
			}
		}
	}
	view(v1, f.x, f.a, f.b, f.c, f.sameSeller, f.mine, f.sold)
	view(v2, f.x, f.a, f.c, f.sameSeller, f.mine, f.sold)
	// v3 は X を動画フィードで見ただけ（'-infinity'）・C をいいね・A を保存
	if err := repo.AddFeedView(ctx, f.x, v3); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddLike(ctx, v3, f.c); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddSave(ctx, v3, f.a); err != nil {
		t.Fatal(err)
	}
	// 本人（requester）も X と A を見た。「需要に含めない」の人は X と B を見た（数えない）
	view(f.requester, f.x, f.a)
	view(f.optedOut, f.x, f.b)

	counts := func(viewer *uuid.UUID) map[uuid.UUID]int {
		t.Helper()
		rows, err := repo.ListCoViewed(ctx, f.x, viewer, 2, 10)
		if err != nil {
			t.Fatal(err)
		}
		out := map[uuid.UUID]int{}
		for _, r := range rows {
			out[r.ID] = r.CoViewers
		}
		return out
	}

	// ログイン中の requester：本人は一緒に見た人に数えない・本人の商品は出さない
	got := counts(&f.requester)
	want := map[uuid.UUID]int{f.a: 3, f.c: 3}
	if len(got) != len(want) || got[f.a] != 3 || got[f.c] != 3 {
		t.Errorf("requester: got %v, want %v (b=%v same=%v mine=%v sold=%v)", got, want, f.b, f.sameSeller, f.mine, f.sold)
	}
	// 未ログイン：requester も一緒に見た人に入る。requester の商品（2 人が見た）も出る
	got = counts(nil)
	if got[f.a] != 4 || got[f.c] != 3 || got[f.mine] != 2 || len(got) != 3 {
		t.Errorf("anonymous: got %v", got)
	}

	// usecase：2 人以上が 2 件以上あるので列が出る。探している人の札も付けられる
	users := fakeUsers{"uid-req": f.requester}
	uc := NewUsecase(repo, users, &fakeStorage{}, &fakeAIJobs{})
	uc.UseDemand(DemandDeps{Seekers: demand.NewRepository(pool)})
	res, err := uc.Recommendations(ctx, "uid-req", f.x.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.CoViewed) != 2 || res.CoViewed[0].ID != f.a || res.CoViewed[1].ID != f.c {
		t.Errorf("coViewed = %+v", res.CoViewed)
	}
	if slices.ContainsFunc(res.Similar, func(s Summary) bool { return s.ID == f.mine || s.ID == f.x }) {
		t.Error("similar must not include requester's own item or X")
	}

	// 1 件しか 2 人以上にならない商品 B から見ると、列ごと隠れる
	res, err = uc.Recommendations(ctx, "", f.b.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.CoViewed) != 0 {
		t.Errorf("co-viewed for B should be hidden, got %d items", len(res.CoViewed))
	}
}

func TestSimilarSearchOnRealDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	f := seedRecommend(t, pool)
	uc := NewUsecase(NewRepository(pool), fakeUsers{}, &fakeStorage{}, &fakeAIJobs{})

	// 赤いジャケットはない → 色を外すと、印の入った出品中のジャケットが見つかる（売り切れ・非表示は出ない）
	cat := "jacket"
	res, err := uc.SimilarSearch(ctx, "", SearchParams{Category: &cat, Colors: []string{"red"}, Keywords: []string{f.mark}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Relaxed, []string{"color"}) {
		t.Errorf("relaxed = %v", res.Relaxed)
	}
	ids := map[uuid.UUID]bool{}
	for _, it := range res.Items {
		ids[it.ID] = true
	}
	for _, id := range []uuid.UUID{f.x, f.a, f.c, f.sameSeller, f.mine} {
		if !ids[id] {
			t.Errorf("missing %v", id)
		}
	}
	if ids[f.sold] || ids[f.hide] || ids[f.b] || ids[f.d] {
		t.Errorf("unexpected items: %v", res.Items)
	}

	// 赤い・500 円以下のコートはない → 色・価格を外すと、印の入ったコートが見つかる
	res, err = uc.SimilarSearch(ctx, "", SearchParams{Category: ptr("coat"), Colors: []string{"red"}, PriceMax: ptr(500), Keywords: []string{f.mark}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Relaxed, []string{"color", "price"}) || len(res.Items) != 1 || res.Items[0].ID != f.b {
		t.Errorf("coat: relaxed=%v items=%v", res.Relaxed, res.Items)
	}
}

func TestSimilarSearchParentCategoryOnRealDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	f := seedRecommend(t, pool)
	uc := NewUsecase(NewRepository(pool), fakeUsers{}, &fakeStorage{}, &fakeAIJobs{})

	// 印の入ったダウンジャケットはない → 親カテゴリ（アウター）まで広げると、ジャケット・コートが見つかる
	res, err := uc.SimilarSearch(ctx, "", SearchParams{Category: ptr("down_jacket"), Keywords: []string{f.mark}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Relaxed, []string{"category"}) {
		t.Errorf("relaxed = %v", res.Relaxed)
	}
	if !slices.ContainsFunc(res.Items, func(s Summary) bool { return s.ID == f.b }) ||
		slices.ContainsFunc(res.Items, func(s Summary) bool { return s.ID == f.d }) {
		t.Errorf("items = %v", res.Items)
	}
}
