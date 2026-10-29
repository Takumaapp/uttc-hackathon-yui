package dm

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/dm/
// 自分で作った行は最後に消す。

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/notification"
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

// seed はユーザー n 人と、最初の人が出品した商品 1 つを作る。uid は "u0", "u1", ... で呼べる。
func seed(t *testing.T, pool *pgxpool.Pool, n int) (users []uuid.UUID, dir dbUsers, itemID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	dir = dbUsers{}
	for i := 0; i < n; i++ {
		uid := "dbtest-" + uuid.NewString()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, 'テスト') RETURNING id`, uid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		users = append(users, id)
		dir["u"+string(rune('0'+i))] = id
	}
	err := pool.QueryRow(ctx, `
		INSERT INTO items (seller_id, status, title, category_code, condition, price, shipping_method, listed_at)
		VALUES ($1, 'listed', 'テストの商品', (SELECT code FROM categories LIMIT 1), 3, 1000, 'postal', now())
		RETURNING id`, users[0]).Scan(&itemID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		for _, q := range []string{
			`DELETE FROM notifications WHERE user_id = ANY($1)`,
			`DELETE FROM dm_threads WHERE seller_id = ANY($1)`, // メッセージは CASCADE で消える
			`DELETE FROM items WHERE seller_id = ANY($1)`,
			`DELETE FROM users WHERE id = ANY($1)`,
		} {
			if _, err := pool.Exec(ctx, q, users); err != nil {
				t.Errorf("cleanup %q: %v", q, err)
			}
		}
	})
	return users, dir, itemID
}

type dbUsers map[string]uuid.UUID

func (d dbUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := d[uid]
	return id, ok, nil
}

func TestDBStartConcurrentIsOneThread(t *testing.T) {
	pool := openTestDB(t)
	users, dir, itemID := seed(t, pool, 2)
	uc := NewUsecase(NewRepository(pool), dir, notification.NewWriter(pool), fakeURLs{})
	ctx := context.Background()

	// 同じ買い手が 8 回同時に押しても、スレッドは 1 つ（作ったと答えるのは 1 回だけ）
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := map[uuid.UUID]bool{}
	createdCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			th, _, created, err := uc.Start(ctx, "u1", itemID.String(), StartInput{FirstMessage: ptr("同時")})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("start: %v", err)
				return
			}
			ids[th.ID] = true
			if created {
				createdCount++
			}
		}()
	}
	wg.Wait()
	if len(ids) != 1 || createdCount != 1 {
		t.Fatalf("threads=%d created=%d", len(ids), createdCount)
	}
	var msgs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM dm_messages m JOIN dm_threads d ON d.id = m.thread_id WHERE d.item_id = $1`, itemID).Scan(&msgs); err != nil {
		t.Fatal(err)
	}
	if msgs != 8 {
		t.Errorf("messages = %d, want 8", msgs)
	}
	// 出品者には未読の DM 通知が 1 件だけ
	var notes int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND type = 'dm_message'`, users[0]).Scan(&notes); err != nil {
		t.Fatal(err)
	}
	if notes != 1 {
		t.Errorf("notifications = %d, want 1", notes)
	}
}

func TestDBFlow(t *testing.T) {
	pool := openTestDB(t)
	users, dir, itemID := seed(t, pool, 3)
	uc := NewUsecase(NewRepository(pool), dir, notification.NewWriter(pool), fakeURLs{})
	ctx := context.Background()

	if _, _, _, err := uc.Start(ctx, "u0", itemID.String(), StartInput{FirstMessage: ptr("自分")}); !errors.Is(err, ErrSellerCannotStart) {
		t.Errorf("seller start: %v", err)
	}
	th, _, created, err := uc.Start(ctx, "u1", itemID.String(), StartInput{FirstMessage: ptr("肩幅は？")})
	if err != nil || !created {
		t.Fatalf("start: %v %v", created, err)
	}
	id := th.ID.String()
	if _, err := uc.Send(ctx, "u1", id, SendInput{Body: ptr("あと着丈も")}); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Get(ctx, "u2", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("outsider: %v", err)
	}
	seller, err := uc.Get(ctx, "u0", id)
	if err != nil || seller.UnreadCount != 2 || seller.MyRole != RoleSeller || seller.LastMessage == nil || seller.LastMessage.Body != "あと着丈も" {
		t.Fatalf("seller view: %+v %v", seller, err)
	}
	if err := uc.MarkRead(ctx, "u0", id); err != nil {
		t.Fatal(err)
	}
	var unreadNotes int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND type = 'dm_message' AND read_at IS NULL`, users[0]).Scan(&unreadNotes); err != nil {
		t.Fatal(err)
	}
	if unreadNotes != 0 {
		t.Errorf("notification still unread: %d", unreadNotes)
	}
	reply, err := uc.Send(ctx, "u0", id, SendInput{Body: ptr("46cmです")})
	if err != nil {
		t.Fatal(err)
	}
	res, err := uc.List(ctx, "u1", ListParams{Limit: 20, ItemID: &itemID})
	if err != nil || len(res.Items) != 1 || res.Items[0].UnreadCount != 1 || res.Items[0].Partner.ID != users[0] {
		t.Fatalf("buyer list: %+v %v", res, err)
	}
	if res, _ := uc.List(ctx, "u0", ListParams{Limit: 20}); len(res.Items) != 1 || res.Items[0].UnreadCount != 0 {
		t.Errorf("seller list: %+v", res)
	}

	page, err := uc.Messages(ctx, "u1", id, MessageQuery{Limit: 30})
	if err != nil || len(page.Items) != 3 || page.Items[2].ID != reply.ID {
		t.Fatalf("messages: %+v %v", page, err)
	}
	first := page.Items[0].ID
	after, err := uc.Messages(ctx, "u1", id, MessageQuery{After: &first, Limit: 30})
	if err != nil || len(after.Items) != 2 || after.Items[1].ID != reply.ID {
		t.Errorf("after: %+v %v", after, err)
	}
	last := reply.ID
	before, err := uc.Messages(ctx, "u1", id, MessageQuery{Before: &last, Limit: 1})
	if err != nil || len(before.Items) != 1 || before.NextCursor == nil {
		t.Errorf("before: %+v %v", before, err)
	}

	// スタンバイに戻した商品では新しく始められないが、すでにあるスレッドは続く
	if _, err := pool.Exec(ctx, `UPDATE items SET status = 'standby' WHERE id = $1`, itemID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := uc.Start(ctx, "u2", itemID.String(), StartInput{FirstMessage: ptr("a")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("standby start: %v", err)
	}
	if _, _, created, err := uc.Start(ctx, "u1", itemID.String(), StartInput{FirstMessage: ptr("まだ買えますか")}); err != nil || created {
		t.Errorf("existing thread on standby: %v %v", created, err)
	}
}
