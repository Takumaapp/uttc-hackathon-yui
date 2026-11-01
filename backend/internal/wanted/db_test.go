package wanted

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/wanted/
// 自分で作った行は最後に消す。

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
	"github.com/uttc-hackathon/backend/internal/user"
)

func TestDBWantedFlow(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	// 書く人・前にジャケットを買った人・その出品者・お知らせオフの買った人
	uids := map[string]string{}
	ids := map[string]uuid.UUID{}
	var all []uuid.UUID
	for _, name := range []string{"author", "buyer", "seller", "quiet"} {
		uid := "dbtest-" + uuid.NewString()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name, gender, height_cm) VALUES ($1, $2, 'male', 172) RETURNING id`,
			uid, name+"さん").Scan(&id); err != nil {
			t.Fatal(err)
		}
		uids[name], ids[name] = uid, id
		all = append(all, id)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET notification_frequency = 'off' WHERE id = $1`, ids["quiet"]); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM notifications WHERE user_id = ANY($1)`,
			`DELETE FROM search_events WHERE user_id = ANY($1)`,
			`DELETE FROM wanted_posts WHERE author_id = ANY($1)`,
			`DELETE FROM transactions WHERE buyer_id = ANY($1)`,
			`DELETE FROM items WHERE seller_id = ANY($1)`,
			`DELETE FROM users WHERE id = ANY($1)`,
		} {
			if _, err := pool.Exec(context.Background(), q, all); err != nil {
				t.Errorf("cleanup %q: %v", q, err)
			}
		}
	})

	// 出品者の黒いメンズのジャケットを buyer と quiet が買って、取引が完了している
	for _, buyer := range []string{"buyer", "quiet"} {
		var itemID uuid.UUID
		if err := pool.QueryRow(ctx, `
			INSERT INTO items (seller_id, status, title, category_code, color_code, gender_target, condition, price, shipping_method,
			                   listed_at, sold_at, fit_height_min, fit_height_max, fit_height_source)
			VALUES ($1, 'sold', '黒のテーラードジャケット', 'jacket', 'black', 'mens', 3, 6000, 'postal', now(), now(), 165, 175, 'seller')
			RETURNING id`, ids["seller"]).Scan(&itemID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO transactions (item_id, buyer_id, seller_id, price, shipping_method, status, shipped_at, received_at, completed_at)
			VALUES ($1, $2, $3, 6000, 'postal', 'completed', now(), now(), now())`, itemID, ids[buyer], ids["seller"]); err != nil {
			t.Fatal(err)
		}
	}

	users := user.NewUsecase(user.NewRepository(pool))
	notifier := notification.NewWriter(pool)
	demandRepo := demand.NewRepository(pool)
	uc := NewUsecase(NewRepository(pool), users, notifier, demand.NewRecorder(demandRepo, users))

	// アウター（親カテゴリ）・黒・メンズで投稿 → 子カテゴリのジャケットを買った buyer に届く（quiet はお知らせオフ）
	in := CreateInput{CategoryCode: ptr("outerwear"), ColorCodes: []string{"black"}, GenderTarget: ptr("mens"),
		HeightCm: ptr(170), BudgetMax: ptr(9000), Note: ptr("冬に着られるもの")}
	res, err := uc.Create(ctx, uids["author"], in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Post.Label != "ブラック／アウター／170cm前後／メンズ" || res.Post.SeekersLabel == nil {
		t.Errorf("post = %+v", res.Post)
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search_events WHERE user_id = $1 AND event_type = 'wanted_post' AND price_max = 9000`,
		ids["author"]).Scan(&events); err != nil || events != 1 {
		t.Errorf("wanted_post events = %d (%v), want 1", events, err)
	}
	notices := func(user string, typ string) int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND type = $2`, ids[user], typ).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if notices("buyer", "wanted_owner") != 1 || notices("quiet", "wanted_owner") != 0 || notices("author", "wanted_owner") != 0 {
		t.Errorf("owner notices: buyer %d quiet %d author %d", notices("buyer", "wanted_owner"), notices("quiet", "wanted_owner"), notices("author", "wanted_owner"))
	}
	if res.NotifiedLabel == nil || *res.NotifiedLabel != "少数" {
		t.Errorf("notified label = %v", res.NotifiedLabel)
	}
	var title, link string
	if err := pool.QueryRow(ctx, `SELECT title, link_path FROM notifications WHERE user_id = $1 AND type = 'wanted_owner'`, ids["buyer"]).Scan(&title, &link); err != nil {
		t.Fatal(err)
	}
	if title != "あなたが前に買った『黒のテーラードジャケット』に似た服を探している人がいます（予算 ¥9,000）" {
		t.Errorf("title = %q", title)
	}

	// 同じ日の 2 件目の投稿では、buyer にもう届かない（1 人 1 日 1 件）
	if _, err := uc.Create(ctx, uids["author"], in); err != nil {
		t.Fatal(err)
	}
	if n := notices("buyer", "wanted_owner"); n != 1 {
		t.Errorf("buyer got %d owner notices, want 1", n)
	}

	// 一覧：ほかの人からは Mine = false。カテゴリ「ジャケット」で絞っても親カテゴリの投稿が出る
	list, err := uc.List(ctx, uids["buyer"], ptr("jacket"), nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Mine || list.NextCursor == nil {
		t.Fatalf("list = %+v", list)
	}
	c, _ := DecodeCursor(*list.NextCursor)
	next, err := uc.List(ctx, "", ptr("jacket"), &c, 20)
	if err != nil || len(next.Items) < 1 || next.Items[0].ID == list.Items[0].ID {
		t.Errorf("next page = %+v (%v)", next, err)
	}

	// 合う商品が出品されたら、書いた人に 1 回だけ届く（予算を超える商品では届かない）
	listed := item.ListedItem{ID: uuid.New(), SellerID: ids["seller"], Title: "黒のジャケット", CategoryCode: "jacket",
		ColorCode: ptr("black"), GenderTarget: "mens", FitHeightMin: ptr(168), FitHeightMax: ptr(176), Price: 8500}
	if _, err := pool.Exec(ctx, `
		INSERT INTO items (id, seller_id, status, title, category_code, color_code, gender_target, condition, price, shipping_method, listed_at)
		VALUES ($1, $2, 'listed', '黒のジャケット', 'jacket', 'black', 'mens', 2, 8500, 'postal', now())`, listed.ID, ids["seller"]); err != nil {
		t.Fatal(err)
	}
	if n, err := uc.NotifyWantedMatches(ctx, listed); err != nil || n != 1 {
		t.Errorf("matches notified %d (%v), want 1", n, err)
	}
	if n, _ := uc.NotifyWantedMatches(ctx, listed); n != 0 {
		t.Errorf("second notify = %d, want 0", n)
	}
	tooExpensive := listed
	tooExpensive.ID, tooExpensive.Price = uuid.New(), 12000
	if n, _ := uc.NotifyWantedMatches(ctx, tooExpensive); n != 0 {
		t.Errorf("over-budget item notified %d, want 0", n)
	}

	// 閉じたら一覧から消え、自分の投稿には「閉じた」で残る
	if _, err := uc.Close(ctx, uids["buyer"], res.Post.ID.String()); err == nil {
		t.Error("buyer could close the author's post")
	}
	if p, err := uc.Close(ctx, uids["author"], res.Post.ID.String()); err != nil || p.Status != StatusClosed {
		t.Fatalf("close = %+v (%v)", p, err)
	}
	mine, err := uc.ListMine(ctx, uids["author"], nil, 20)
	if err != nil || len(mine.Items) != 2 {
		t.Fatalf("mine = %+v (%v)", mine, err)
	}
}
