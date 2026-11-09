package pickup

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/pickup/

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPickupDB(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close) // 後始末（下の t.Cleanup）より後に閉じる（先に登録したものは後に動く）

	mkUser := func(name string) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, 'test') RETURNING id`,
			"pickup-"+name+"-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	seller, viewer := mkUser("seller"), mkUser("viewer")
	mark := "pk-" + uuid.NewString()[:8]
	mkItem := func(n int, status, category string, gender, color *string) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO items (seller_id, status, title, category_code, color_code, gender_target, brand, condition, price, shipping_method, listed_at, sold_at)
			VALUES ($1, $2, $3, $4, $5, COALESCE($6, 'unisex'), 'BR', 3, 4000 + $7::int, 'postal', now() - make_interval(mins => $7::int), CASE WHEN $2 = 'sold' THEN now() END) RETURNING id`,
			seller, status, mark, category, color, gender, n).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	black, white, mens := "black", "white", "mens"
	var ids []uuid.UUID
	for i := 0; i < 4; i++ {
		ids = append(ids, mkItem(i, "listed", "jacket", &mens, &black))
	}
	whiteJacket := mkItem(9, "listed", "jacket", nil, &white)
	sold := mkItem(10, "sold", "jacket", nil, &black)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM items WHERE title = $1`, mark)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = ANY($1)`, []uuid.UUID{seller, viewer})
	})
	if _, err := pool.Exec(ctx, `INSERT INTO item_media (owner_id, item_id, media_type, storage_path, content_type, size_bytes, position, upload_status)
		VALUES ($1, $2, 'photo', $3, 'image/jpeg', 10, 0, 'uploaded')`, seller, ids[0], "pk/"+mark+".jpg"); err != nil {
		t.Fatal(err)
	}

	repo := NewRepository(pool)
	mine := func(rows []ItemRow) int { return countTitle(rows, mark) }

	// 色・対象で絞る：黒のメンズ → 4 件。売り切れは出ない。自分（出品者）の商品は viewer = seller のとき出ない
	rows, err := repo.ThemeItems(ctx, ThemeQuery{Category: "jacket", Color: &black, Gender: &mens, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if n := mine(rows); n != 4 {
		t.Errorf("black mens jackets = %d, want 4", n)
	}
	for _, r := range rows {
		if r.ID == ids[0] && (r.ThumbnailPath != "pk/"+mark+".jpg" || r.CategoryName == "" || r.Brand == nil || r.Price != 4000) {
			t.Errorf("row fields = %+v", r)
		}
	}
	rows, _ = repo.ThemeItems(ctx, ThemeQuery{Category: "jacket", Limit: 100})
	if n := mine(rows); n != 5 {
		t.Errorf("all listed jackets = %d, want 5 (sold excluded)", n)
	}
	rows, _ = repo.ThemeItems(ctx, ThemeQuery{Category: "jacket", Limit: 100, ViewerID: &seller})
	if n := mine(rows); n != 0 {
		t.Errorf("own items must be excluded, got %d", n)
	}
	rows, _ = repo.ThemeItems(ctx, ThemeQuery{Category: "jacket", Limit: 100, ViewerID: &viewer})
	if n := mine(rows); n != 5 {
		t.Errorf("viewer sees %d, want 5", n)
	}
	rows, _ = repo.ThemeItems(ctx, ThemeQuery{Category: "jacket", Gender: &mens, Limit: 100, PriceMin: ptr(4000), PriceMax: ptr(4001)})
	if n := mine(rows); n != 2 { // 価格 4000〜4001 のメンズ 2 件（男女兼用の白は 4009 円で範囲外）
		t.Errorf("price range = %d, want 2", n)
	}

	// ---- 掲載 ----
	users := fakeUsers{"seller": seller, "viewer": viewer}
	uc := NewUsecase(repo, fakeRankings{}, fakeSeekers{}, users, fakeMedia{})
	iid := func(id uuid.UUID) string { return id.String() }

	if _, err := uc.StartPromotion(ctx, "viewer", iid(ids[0])); !errors.Is(err, ErrNotFound) {
		t.Errorf("not the owner: %v", err)
	}
	if _, err := uc.StartPromotion(ctx, "seller", iid(sold)); !errors.Is(err, ErrNotListed) {
		t.Errorf("sold item: %v", err)
	}
	for i := 0; i < MaxActivePromotions; i++ {
		st, err := uc.StartPromotion(ctx, "seller", iid(ids[i]))
		if err != nil || !st.Active || *st.DaysLeft < PromotionDays-1 {
			t.Fatalf("start %d: %+v %v", i, st, err)
		}
	}
	if _, err := uc.StartPromotion(ctx, "seller", iid(ids[3])); !errors.Is(err, ErrLimitReached) {
		t.Errorf("4th promotion must hit the limit: %v", err)
	}
	if st, _ := uc.Promotion(ctx, "seller", iid(ids[3])); st.CanStart || st.ActiveCount != 3 {
		t.Errorf("status at limit = %+v", st)
	}
	// 掲載中の商品の一覧：自分の商品は viewer のとき見える・出品者本人には出ない
	got, err := repo.ActivePromoted(ctx, &viewer, 100)
	if err != nil {
		t.Fatal(err)
	}
	if n := countTitle(got, mark); n != 3 {
		t.Errorf("promoted for viewer = %d, want 3", n)
	}
	got, _ = repo.ActivePromoted(ctx, &seller, 100)
	if n := countTitle(got, mark); n != 0 {
		t.Errorf("seller must not see own promotions in rows, got %d", n)
	}
	// 売れたら外れる
	if _, err := pool.Exec(ctx, `UPDATE items SET status = 'sold', sold_at = now() WHERE id = $1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.ActivePromoted(ctx, &viewer, 100)
	if n := countTitle(got, mark); n != 2 {
		t.Errorf("sold item must leave the promoted list, got %d", n)
	}
	if st, _ := uc.Promotion(ctx, "seller", iid(ids[0])); st.Active || st.Reason == nil || *st.Reason != "not_listed" {
		t.Errorf("sold status = %+v", st)
	}
	// やめる → 枠があく
	if st, err := uc.StopPromotion(ctx, "seller", iid(ids[1])); err != nil || st.Active {
		t.Fatalf("stop: %+v %v", st, err)
	}
	if st, err := uc.StartPromotion(ctx, "seller", iid(whiteJacket)); err != nil || !st.Active {
		t.Errorf("after stop, a slot is free: %+v %v", st, err)
	}
	// 期限が切れたら、もう一度載せられる
	if _, err := pool.Exec(ctx, `UPDATE item_promotions SET started_at = now() - interval '31 days', ends_at = now() - interval '1 day' WHERE item_id = $1`, whiteJacket); err != nil {
		t.Fatal(err)
	}
	if st, _ := uc.Promotion(ctx, "seller", iid(whiteJacket)); st.Active {
		t.Errorf("expired must not be active: %+v", st)
	}
	if st, err := uc.StartPromotion(ctx, "seller", iid(whiteJacket)); err != nil || !st.Active || *st.DaysLeft < PromotionDays-1 {
		t.Errorf("restart after expiry: %+v %v", st, err)
	}

	// 個人の行：保存した商品に似た商品（同じカテゴリ・色・対象 → 点数が高い）
	if _, err := pool.Exec(ctx, `INSERT INTO item_saves (user_id, item_id) VALUES ($1, $2)`, viewer, ids[2]); err != nil {
		t.Fatal(err)
	}
	picks, err := repo.PersonalPicks(ctx, viewer, personalMinScore, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range picks {
		if p.ID == ids[2] {
			t.Errorf("the saved item itself must not be recommended")
		}
	}
	if countTitle(picks, mark) == 0 {
		t.Errorf("similar items of a saved jacket expected")
	}
	own, _ := repo.PersonalPicks(ctx, seller, personalMinScore, 100)
	if countTitle(own, mark) != 0 {
		t.Errorf("own items must not be recommended")
	}
}

func ptr(n int) *int { return &n }

func countTitle(rows []ItemRow, title string) int {
	n := 0
	for _, r := range rows {
		if r.Title == title {
			n++
		}
	}
	return n
}
