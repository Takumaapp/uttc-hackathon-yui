package item

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/item/
// ほかの商品とまざらないよう、タイトルにテストごとの印を入れ、キーワードでその商品だけに絞る。

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// seedSortItems は出品者 1 人・見る人 3 人と、同じ値がまざった商品 7 件を作る（同じ値でも keyset で抜け・重複がないかを見る）。
func seedSortItems(t *testing.T, pool *pgxpool.Pool) (mark string, seller uuid.UUID, viewers []uuid.UUID, items []uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	mark = "dbt" + uuid.NewString()[:8]
	newUser := func(height int) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name, height_cm, gender)
			VALUES ($1, 'テスト', $2, 'male') RETURNING id`, "dbtest-"+uuid.NewString(), height).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	seller = newUser(170)
	for i := 0; i < 3; i++ {
		viewers = append(viewers, newUser(170))
	}
	prices := []int{1000, 2000, 2000, 3000, 1000, 5000, 2000}
	for i, price := range prices {
		var id uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO items (seller_id, status, title, category_code, color_code, condition, price, shipping_method,
			                   gender_target, fit_height_min, fit_height_max, fit_height_source, listed_at)
			VALUES ($1, 'listed', $2, 'jacket', 'black', 3, $3, 'postal', 'mens', 165, 175, 'ai', now() - make_interval(days => $4))
			RETURNING id`, seller, mark+" item", price, i%3).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, id)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM items WHERE seller_id = $1`, seller)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, append(viewers, seller))
	})
	return mark, seller, viewers, items
}

func TestSearchSortsAndCursorsOnRealDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	mark, _, viewers, items := seedSortItems(t, pool)
	repo := NewRepository(pool)

	// いいね・閲覧（同じ人が何度見ても 1 回）
	for i, v := range viewers {
		for _, it := range items[:i+1] {
			if _, err := repo.AddLike(ctx, v, it); err != nil {
				t.Fatal(err)
			}
			for k := 0; k < 2; k++ {
				if _, err := repo.TouchView(ctx, it, v); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if added, err := repo.AddLike(ctx, viewers[0], items[0]); err != nil || added {
		t.Errorf("second like must be a no-op: added=%v err=%v", added, err)
	}
	if first, _ := repo.TouchView(ctx, items[0], viewers[0]); first {
		t.Error("a second view on the same day must not be 'new today'")
	}

	uc := NewUsecase(repo, fakeUsers{}, &fakeStorage{}, &fakeAIJobs{})
	h := 170
	target := "mens"
	for _, sort := range sorts {
		t.Run(sort, func(t *testing.T) {
			base := SearchParams{Keywords: []string{mark}, Sort: Sort(sort), ViewerHeight: &h, ViewerTarget: &target,
				AsOf: time.Now().UTC()}

			all := base
			all.Limit = 50
			full, _, err := repo.Search(ctx, all)
			if err != nil {
				t.Fatal(err)
			}
			if len(full) != len(items) {
				t.Fatalf("got %d items, want %d", len(full), len(items))
			}

			// 2 件ずつ読んで、1 回で読んだときと同じ並びになるか（抜け・重複がないか）
			var paged []uuid.UUID
			p := base
			p.Limit = 2
			for page := 0; page < 10; page++ {
				res, err := uc.Search(ctx, "", p)
				if err != nil {
					t.Fatal(err)
				}
				for _, it := range res.Items {
					paged = append(paged, it.ID)
				}
				if res.NextCursor == nil {
					break
				}
				c, err := DecodeCursor(*res.NextCursor)
				if err != nil {
					t.Fatal(err)
				}
				p.Cursor = &c
			}
			want := make([]uuid.UUID, 0, len(full))
			for _, it := range full {
				want = append(want, it.ID)
			}
			if !slices.Equal(paged, want) {
				t.Errorf("paged order differs:\n paged %v\n full  %v", paged, want)
			}
		})
	}

	// 閲覧数の多い順：items[0] は 3 人、items[1] は 2 人、items[2] は 1 人（同じ人の 2 回目は数えない）
	views, _, err := repo.Search(ctx, SearchParams{Keywords: []string{mark}, Sort: SortViews, Limit: 3, AsOf: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if views[0].ID != items[0] || views[0].ViewCount != 3 || views[1].ViewCount != 2 || views[2].ViewCount != 1 {
		t.Errorf("views sort: %+v", views)
	}
}

func TestVideoFeedOrderOnRealDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	repo := NewRepository(pool)
	mark := "dbt" + uuid.NewString()[:8]

	var seller, viewer uuid.UUID
	for _, p := range []*uuid.UUID{&seller, &viewer} {
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name, height_cm, gender)
			VALUES ($1, 'テスト', 172, 'female') RETURNING id`, "dbtest-"+uuid.NewString()).Scan(p); err != nil {
			t.Fatal(err)
		}
	}
	// 商品：[0] 合う（レディース・160〜170 → 172 は +5cm の中）・古い / [1] 対象だけ合う（男女兼用・身長なし）・新しい
	//       [2] 合わない（メンズ・180〜190）・いちばん新しい / [3] 動画なし（出ない） / [4] 見る人自身の出品（出ない）
	type spec struct {
		owner   uuid.UUID
		gender  string
		lo, hi  *int
		daysAgo int
		video   bool
	}
	i160, i170, i180, i190 := 160, 170, 180, 190
	specs := []spec{
		{seller, "womens", &i160, &i170, 5, true},
		{seller, "unisex", nil, nil, 2, true},
		{seller, "mens", &i180, &i190, 0, true},
		{seller, "womens", &i160, &i170, 1, false},
		{viewer, "womens", &i160, &i170, 1, true},
	}
	var ids []uuid.UUID
	for _, s := range specs {
		var id uuid.UUID
		src := any(nil)
		if s.lo != nil {
			src = "seller"
		}
		if err := pool.QueryRow(ctx, `
			INSERT INTO items (seller_id, status, title, category_code, condition, price, shipping_method,
			                   gender_target, fit_height_min, fit_height_max, fit_height_source, listed_at)
			VALUES ($1, 'listed', $2, 'jacket', 3, 3000, 'postal', $3, $4, $5, $6, now() - make_interval(days => $7))
			RETURNING id`, s.owner, mark, s.gender, s.lo, s.hi, src, s.daysAgo).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if s.video {
			if _, err := pool.Exec(ctx, `INSERT INTO item_media (owner_id, item_id, media_type, storage_path, content_type,
				size_bytes, upload_status, duration_sec, position) VALUES ($1, $2, 'video', $3, 'video/mp4', 10, 'uploaded', 20, 1)`,
				s.owner, id, "media/x/"+id.String()+".mp4"); err != nil {
				t.Fatal(err)
			}
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM items WHERE title = $1`, mark)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = ANY($1)`, []uuid.UUID{seller, viewer})
	})

	// 1 件ずつ続きを読み、自分の印の商品だけを順に集める（ほかのテストデータがあっても順番は変わらない）
	h, target := 172, "womens"
	var got []uuid.UUID
	var fits []bool
	var cursor *Cursor
	for page := 0; page < 200; page++ {
		rows, err := repo.VideoFeed(ctx, FeedParams{ViewerID: &viewer, ViewerHeight: &h, ViewerTarget: &target, Cursor: cursor, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 {
			break
		}
		r := rows[0]
		if r.Title == mark {
			got = append(got, r.ID)
			fits = append(fits, r.FitsMe)
		}
		cursor = &Cursor{Sort: sortFeed, Demand: r.matchScore, ListedAt: r.ListedAt, ID: r.ID}
	}
	want := []uuid.UUID{ids[0], ids[1], ids[2]}
	if !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	if !slices.Equal(fits, []bool{true, false, false}) {
		t.Errorf("fitsMe = %v", fits)
	}
}

// 新品参考価格（013）：作ったときに 4 列が入り、一覧と詳細に「○%お得」が出る（安いときだけ）。
func TestReferencePriceOnRealDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	mark, seller, _, items := seedSortItems(t, pool)
	repo := NewRepository(pool)

	// items[0]=1000円・items[3]=3000円。参考価格 4000（安い）と 2000（高い）を入れる
	at := time.Now().UTC()
	for id, ref := range map[uuid.UUID]int{items[0]: 4000, items[3]: 2000} {
		if _, err := pool.Exec(ctx, `UPDATE items SET reference_price = $2, reference_price_source = 'uniqlo.com',
			reference_price_url = 'https://example.com/x', reference_price_at = $3 WHERE id = $1`, id, ref, at); err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := repo.Search(ctx, SearchParams{Keywords: []string{mark}, Sort: SortNew, Limit: 50, AsOf: at})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[uuid.UUID]Summary{}
	for _, s := range got {
		byID[s.ID] = s
	}
	if p := byID[items[0]].ReferenceDiscountPercent; p == nil || *p != 75 {
		t.Errorf("cheaper item: percent = %v, want 75", p)
	}
	if p := byID[items[3]].ReferenceDiscountPercent; p != nil {
		t.Errorf("more expensive than reference: percent = %v, want nil", p)
	}
	if p := byID[items[1]].ReferenceDiscountPercent; p != nil {
		t.Errorf("no reference: percent = %v, want nil", p)
	}

	rec, err := repo.GetItem(ctx, items[0], &seller)
	if err != nil {
		t.Fatal(err)
	}
	d := rec.Detail
	if d.ReferencePrice == nil || *d.ReferencePrice != 4000 || d.ReferencePriceSource == nil || *d.ReferencePriceSource != "uniqlo.com" ||
		d.ReferencePriceURL == nil || d.ReferenceDiscountPercent == nil || *d.ReferenceDiscountPercent != 75 {
		t.Errorf("detail = %+v", d)
	}

	// 作るときに 4 列が入る
	itemID, err := repo.CreateItem(ctx, seller, ItemFields{Status: StatusStandby, Title: mark + " new", CategoryCode: "jacket",
		Condition: 3, GenderTarget: "unisex", PriceNegotiation: NegotiationNone,
		Reference: &ReferencePrice{Price: 12000, SourceTitle: "nike.com", SourceURL: "https://example.com/y", At: at}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec, err = repo.GetItem(ctx, itemID, &seller)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Detail.ReferencePrice == nil || *rec.Detail.ReferencePrice != 12000 || *rec.Detail.ReferencePriceSource != "nike.com" {
		t.Errorf("created detail = %+v", rec.Detail)
	}
}
