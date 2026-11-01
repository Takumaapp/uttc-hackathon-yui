package notification

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/notification/
// 自分で作った行は最後に消す。

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDBListWithNamesAndMarkRead(t *testing.T) {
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

	users := fakeUsers{}
	var ids []uuid.UUID
	for _, uid := range []string{"seller", "buyer"} {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, $2) RETURNING id`,
			"dbtest-"+uuid.NewString(), uid+"さん").Scan(&id); err != nil {
			t.Fatal(err)
		}
		users[uid] = id
		ids = append(ids, id)
	}
	seller, buyer := users["seller"], users["buyer"]
	var itemID, commentID, threadID, txID uuid.UUID
	steps := []struct {
		dst  *uuid.UUID
		sql  string
		args []any
	}{
		{&itemID, `INSERT INTO items (seller_id, status, title, category_code, condition, price, shipping_method, listed_at, price_negotiation)
			VALUES ($1, 'listed', '黒いジャケット', (SELECT code FROM categories WHERE parent_code IS NOT NULL LIMIT 1), 3, 1000, 'postal', now(), 'none')
			RETURNING id`, []any{seller}},
		{&commentID, `INSERT INTO item_comments (item_id, author_id, body) VALUES ($1, $2, '肩幅は？') RETURNING id`, []any{&itemID, buyer}},
		{&threadID, `INSERT INTO dm_threads (item_id, buyer_id, seller_id) VALUES ($1, $2, $3) RETURNING id`, []any{&itemID, buyer, seller}},
		{&txID, `INSERT INTO transactions (item_id, buyer_id, seller_id, price, shipping_method) VALUES ($1, $2, $3, 1000, 'postal') RETURNING id`,
			[]any{&itemID, buyer, seller}},
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM notifications WHERE user_id = ANY($1)`,
			`DELETE FROM transactions WHERE seller_id = ANY($1)`,
			`DELETE FROM dm_threads WHERE seller_id = ANY($1)`,
			`DELETE FROM items WHERE seller_id = ANY($1)`, // コメントは CASCADE で消える
			`DELETE FROM users WHERE id = ANY($1)`,
		} {
			if _, err := pool.Exec(context.Background(), q, ids); err != nil {
				t.Errorf("cleanup %q: %v", q, err)
			}
		}
	})
	for _, s := range steps {
		args := make([]any, len(s.args))
		for i, a := range s.args {
			if p, ok := a.(*uuid.UUID); ok {
				a = *p
			}
			args[i] = a
		}
		if err := pool.QueryRow(ctx, s.sql, args...).Scan(s.dst); err != nil {
			t.Fatal(err)
		}
	}

	w := NewWriter(pool)
	notify := func(n New) {
		t.Helper()
		if err := w.Notify(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	notify(New{UserID: seller, Type: TypeItemComment, Title: "質問", LinkPath: "/items/" + itemID.String(),
		Payload: map[string]any{"itemId": itemID.String(), "commentId": commentID.String()}, DedupeKey: "item_comment:" + commentID.String()})
	notify(New{UserID: seller, Type: TypeDMMessage, Title: "DM", LinkPath: "/dm/" + threadID.String(),
		Payload: map[string]any{"threadId": threadID.String(), "itemId": itemID.String()}, DedupeKey: "dm:x"})
	notify(New{UserID: seller, Type: TypeTransaction, Title: "購入", LinkPath: "/transactions/" + txID.String(),
		DedupeKey: "tx:" + txID.String() + ":purchased"})
	notify(New{UserID: seller, Type: TypePriceDrop, Title: "壊れた payload", Payload: map[string]any{"itemId": "not-a-uuid"}})
	notify(New{UserID: buyer, Type: TypeTransaction, Title: "発送", LinkPath: "/transactions/" + txID.String(),
		DedupeKey: "tx:" + txID.String() + ":shipped"})

	uc := NewUsecase(NewRepository(pool), users)
	res, err := uc.List(ctx, "seller", ListParams{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 4 {
		t.Fatalf("seller got %d items", len(res.Items))
	}
	byType := map[string]Notification{}
	for _, n := range res.Items {
		byType[n.Type] = n
	}
	for _, typ := range []string{TypeItemComment, TypeDMMessage, TypeTransaction} {
		n := byType[typ]
		if n.ActorName != "buyerさん" || n.Item == nil || n.Item.Title != "黒いジャケット" {
			t.Errorf("%s: actor=%q item=%+v", typ, n.ActorName, n.Item)
		}
	}
	if ev := byType[TypeTransaction].Event; ev != "purchased" {
		t.Errorf("event = %q", ev)
	}
	if n := byType[TypePriceDrop]; n.Item != nil || n.ActorName != "" {
		t.Errorf("broken payload: %+v", n)
	}
	got, err := uc.List(ctx, "buyer", ListParams{Limit: 10})
	if err != nil || len(got.Items) != 1 || got.Items[0].ActorName != "sellerさん" || got.Items[0].Event != "shipped" {
		t.Fatalf("buyer list: %+v %v", got, err)
	}

	// 買い手は出品者の通知を既読にできない
	if _, err := uc.MarkRead(ctx, "buyer", ReadInput{IDs: []string{byType[TypeItemComment].ID.String()}}); err != nil {
		t.Fatal(err)
	}
	if n, _ := uc.UnreadCount(ctx, "seller"); n != 4 {
		t.Errorf("seller unread after buyer's attempt = %d", n)
	}
	if left, err := uc.MarkRead(ctx, "seller", ReadInput{IDs: []string{byType[TypeItemComment].ID.String()}}); err != nil || left != 3 {
		t.Errorf("seller mark one: left=%d err=%v", left, err)
	}
	if left, err := uc.MarkRead(ctx, "seller", ReadInput{All: true}); err != nil || left != 0 {
		t.Errorf("seller mark all: left=%d err=%v", left, err)
	}
	if n, _ := uc.UnreadCount(ctx, "buyer"); n != 1 {
		t.Errorf("buyer unread = %d", n)
	}
}

// NotifyMany：1 回の SQL で人ごとの見出しで入り、同じ dedupe_key はくり返しても増えない。
func TestDBNotifyManyDedupe(t *testing.T) {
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
	var ids []uuid.UUID
	for range 2 {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, 'batch') RETURNING id`,
			"dbtest-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM notifications WHERE user_id = ANY($1)`, ids)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, ids)
	})
	w := NewWriter(pool)
	b := Batch{
		Type:       TypePriceDrop,
		Recipients: []Recipient{{UserID: ids[0], Title: "保存した商品が値下げされました"}, {UserID: ids[1], Title: "いいねした商品が値下げされました"}},
		Body:       "「黒」が ¥5,000 → ¥4,000 になりました",
		LinkPath:   "/items/x",
		Payload:    map[string]any{"oldPrice": 5000, "newPrice": 4000},
		DedupeKey:  "price_drop:x:4000",
	}
	if n, err := w.NotifyMany(ctx, b); err != nil || n != 2 {
		t.Fatalf("first batch: %d %v", n, err)
	}
	if n, err := w.NotifyMany(ctx, b); err != nil || n != 0 {
		t.Fatalf("dedupe: %d %v", n, err)
	}
	b.DedupeKey = "price_drop:x:3500"
	if n, err := w.NotifyMany(ctx, b); err != nil || n != 2 {
		t.Fatalf("new price: %d %v", n, err)
	}
	var title string
	if err := pool.QueryRow(ctx, `SELECT title FROM notifications WHERE user_id = $1 LIMIT 1`, ids[1]).Scan(&title); err != nil ||
		title != "いいねした商品が値下げされました" {
		t.Errorf("title per recipient: %q %v", title, err)
	}
}

func TestDBNotifyEach(t *testing.T) {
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
	var ids []uuid.UUID
	for range 2 {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, 'each') RETURNING id`,
			"dbtest-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM notifications WHERE user_id = ANY($1)`, ids)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, ids)
	})
	w := NewWriter(pool)
	ns := []New{
		{UserID: ids[0], Title: "A さんあて", Body: "a", LinkPath: "/sell?category=jacket", Payload: map[string]any{"itemId": "x"}, DedupeKey: "day:2026-11-01"},
		{UserID: ids[1], Title: "B さんあて", Body: "b"}, // 開く先・DedupeKey なし → NULL
	}
	if n, err := w.NotifyEach(ctx, TypeWantedOwner, ns); err != nil || n != 2 {
		t.Fatalf("first: %d %v", n, err)
	}
	// 同じ人・同じ DedupeKey はもう入らない。DedupeKey のない通知は何度でも入る
	if n, err := w.NotifyEach(ctx, TypeWantedOwner, ns); err != nil || n != 1 {
		t.Fatalf("second: %d %v", n, err)
	}
	var title string
	var link *string
	if err := pool.QueryRow(ctx, `SELECT title, link_path FROM notifications WHERE user_id = $1 LIMIT 1`, ids[1]).Scan(&title, &link); err != nil ||
		title != "B さんあて" || link != nil {
		t.Errorf("per-recipient row: %q %v %v", title, link, err)
	}
	if n, err := w.NotifyEach(ctx, TypeWantedOwner, nil); err != nil || n != 0 {
		t.Errorf("empty: %d %v", n, err)
	}
}
