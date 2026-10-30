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
