package transaction

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/transaction/
// 自分で作った行は最後に消す。

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
	"github.com/uttc-hackathon/backend/internal/shipping"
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

// seed はユーザー n 人と、最初の人が出品した商品 1 つを作る。
func seed(t *testing.T, pool *pgxpool.Pool, n int) (users []uuid.UUID, uids []string, itemID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < n; i++ {
		uid := "dbtest-" + uuid.NewString()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, 'テスト') RETURNING id`, uid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		users, uids = append(users, id), append(uids, uid)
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
			`DELETE FROM reviews WHERE reviewer_id = ANY($1)`,
			`DELETE FROM transactions WHERE seller_id = ANY($1)`,
			`DELETE FROM items WHERE seller_id = ANY($1)`,
			`DELETE FROM users WHERE id = ANY($1)`,
		} {
			if _, err := pool.Exec(ctx, q, users); err != nil {
				t.Errorf("cleanup %q: %v", q, err)
			}
		}
	})
	return users, uids, itemID
}

type dbUsers map[string]uuid.UUID

func (d dbUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := d[uid]
	return id, ok, nil
}

// 10 人が同時に同じ商品を買っても、成功するのは 1 人だけ。
func TestConcurrentPurchaseDB(t *testing.T) {
	pool := openTestDB(t)
	const buyers = 10
	users, uids, itemID := seed(t, pool, buyers+1)
	dir := dbUsers{}
	for i, uid := range uids {
		dir[uid] = users[i]
	}
	uc := NewUsecase(NewRepository(pool), item.NewRepository(pool), dir, notification.NewWriter(pool), fakeURLs{})

	var wg sync.WaitGroup
	results := make([]error, buyers)
	for i := 0; i < buyers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, results[i] = uc.Purchase(context.Background(), uids[i+1], itemID.String(), PurchaseInput{})
		}(i)
	}
	wg.Wait()

	ok, soldOut := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			ok++
		case conflictCode(err) == "ITEM_NOT_AVAILABLE":
			soldOut++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if ok != 1 || soldOut != buyers-1 {
		t.Errorf("success %d, sold out %d", ok, soldOut)
	}
	var txCount, notes int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM transactions WHERE item_id = $1`, itemID).Scan(&txCount)
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE user_id = $1`, users[0]).Scan(&notes)
	if txCount != 1 || notes != 1 {
		t.Errorf("transactions %d, seller notifications %d", txCount, notes)
	}
}

// 評価は取引の当事者しか付けられない（006 の外部キー）。
func TestReviewOnlyByPartiesDB(t *testing.T) {
	pool := openTestDB(t)
	users, uids, itemID := seed(t, pool, 3)
	dir := dbUsers{uids[0]: users[0], uids[1]: users[1]}
	uc := NewUsecase(NewRepository(pool), item.NewRepository(pool), dir, notification.NewWriter(pool), fakeURLs{})
	tx, err := uc.Purchase(context.Background(), uids[1], itemID.String(), PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	// 第三者（users[2]）が「買い手として」出品者を評価しようとする
	_, err = pool.Exec(context.Background(), `
		INSERT INTO reviews (transaction_id, reviewer_id, reviewee_id, reviewer_role, rating)
		VALUES ($1, $2, $3, 'buyer', 'good')`, tx.ID, users[2], users[0])
	if err == nil {
		t.Fatal("a non-party review should be rejected by the database")
	}
}

// 発送のときの追跡番号の保存と、014 の制約（発送の前は入れられない・2 つはそろえる・47 の都道府県）。
func TestTrackingAndPrefectureDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	users, uids, itemID := seed(t, pool, 2)
	dir := dbUsers{uids[0]: users[0], uids[1]: users[1]}
	uc := NewUsecase(NewRepository(pool), item.NewRepository(pool), dir, notification.NewWriter(pool), fakeURLs{})

	if _, err := pool.Exec(ctx, `UPDATE users SET prefecture = '東京都' WHERE id = $1`, users[0]); err != nil {
		t.Fatal(err)
	}
	tx, err := uc.Purchase(ctx, uids[1], itemID.String(), PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE transactions SET carrier = 'yamato', tracking_number = '123456789012' WHERE id = $1`, tx.ID); err == nil {
		t.Error("tracking before shipping should be rejected")
	}
	st, err := uc.Ship(ctx, uids[0], tx.ID.String(), ShipInput{Carrier: ptr("japanpost"), TrackingNumber: ptr("1234-5678-9012")})
	if err != nil {
		t.Fatal(err)
	}
	if *st.Shipping.TrackingNumber != "1234-5678-9012" || st.Shipping.ETA.Basis != "generic" || st.Shipping.ETA.MyPrefectureMissing {
		t.Errorf("seller view: %+v", st.Shipping)
	}
	if _, err := pool.Exec(ctx, `UPDATE transactions SET tracking_number = NULL WHERE id = $1`, tx.ID); err == nil {
		t.Error("carrier without number should be rejected")
	}
	bt, _, _ := uc.Get(ctx, uids[1], tx.ID.String())
	if bt.Shipping.TrackingNumber == nil {
		t.Error("buyer should see the tracking number")
	}
	// Go の 47 都道府県が、DB の CHECK 制約とすべて一致する
	for _, name := range shipping.Prefectures() {
		if _, err := pool.Exec(ctx, `UPDATE users SET prefecture = $2 WHERE id = $1`, users[0], name); err != nil {
			t.Errorf("%s should be accepted by the DB: %v", name, err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET prefecture = '東京' WHERE id = $1`, users[0]); err == nil {
		t.Error("unknown prefecture should be rejected")
	}
}

// fundBalance は users[seller] に、完了した売上（price 円）を直接作る（買い手は buyer）。
func fundBalance(t *testing.T, pool *pgxpool.Pool, seller, buyer uuid.UUID, price int) {
	t.Helper()
	ctx := context.Background()
	var itemID uuid.UUID
	err := pool.QueryRow(ctx, `
		INSERT INTO items (seller_id, status, title, category_code, condition, price, shipping_method, listed_at, sold_at)
		VALUES ($1, 'sold', '売れた商品', (SELECT code FROM categories LIMIT 1), 3, $2, 'postal', now(), now())
		RETURNING id`, seller, price).Scan(&itemID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO transactions (item_id, buyer_id, seller_id, price, shipping_method, status, shipped_at, received_at, seller_reviewed_at, completed_at)
		VALUES ($1, $2, $3, $4, 'postal', 'completed', now(), now(), now(), now())`, itemID, buyer, seller, price)
	if err != nil {
		t.Fatal(err)
	}
}

// 売上金 1,500 円の人が、1,000 円の商品を 5 つ同時に売上金で買おうとしても、通るのは 1 つだけ（残高は負にならない）。
func TestConcurrentBalancePurchaseDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	const rivals = 5
	users, uids, firstItem := seed(t, pool, 3) // users[0] 出品者、users[1] 買い手、users[2] 資金源の買い手
	items := []uuid.UUID{firstItem}
	for i := 1; i < rivals; i++ {
		var id uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO items (seller_id, status, title, category_code, condition, price, shipping_method, listed_at)
			VALUES ($1, 'listed', 'テストの商品', (SELECT code FROM categories LIMIT 1), 3, 1000, 'postal', now())
			RETURNING id`, users[0]).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, id)
	}
	fundBalance(t, pool, users[1], users[2], 1500)
	dir := dbUsers{}
	for i, uid := range uids {
		dir[uid] = users[i]
	}
	uc := NewUsecase(NewRepository(pool), item.NewRepository(pool), dir, notification.NewWriter(pool), fakeURLs{})

	if b, err := uc.Balance(ctx, uids[1]); err != nil || b.Balance != 1500 || len(b.History) != 1 || b.History[0].Kind != HistorySale {
		t.Fatalf("initial balance: %+v %v", b, err)
	}
	var wg sync.WaitGroup
	results := make([]error, rivals)
	for i := 0; i < rivals; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, results[i] = uc.Purchase(ctx, uids[1], items[i].String(), PurchaseInput{PaymentMethod: ptr(PaymentBalance)})
		}(i)
	}
	wg.Wait()

	ok, short := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			ok++
		case conflictCode(err) == "INSUFFICIENT_BALANCE":
			short++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if ok != 1 || short != rivals-1 {
		t.Errorf("success %d, insufficient %d", ok, short)
	}
	b, err := uc.Balance(ctx, uids[1])
	if err != nil || b.Balance != 500 || len(b.History) != 2 || b.History[0].Kind != HistoryPurchase {
		t.Errorf("balance after: %+v %v", b, err)
	}
	// 買えなかった商品は売り切れにならず、取引も作られていない
	var sold int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM items WHERE seller_id = $1 AND status = 'sold'`, users[0]).Scan(&sold)
	if sold != 1 {
		t.Errorf("sold items: %d", sold)
	}
	// 支払い方法は DB の CHECK で守られている
	if _, err := pool.Exec(ctx, `UPDATE transactions SET payment_method = 'bitcoin' WHERE buyer_id = $1`, users[1]); err == nil {
		t.Error("unknown payment method should be rejected by the database")
	}
}

// 催促のボタンを同時に何回押しても、通るのは 1 回だけ（条件つきの UPDATE）。
// 24 時間あけるごとに 1 回ずつ通り、合計 3 回で打ち止めになる。通知は通った回数だけ。
func TestConcurrentRemindReceiveDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	users, uids, itemID := seed(t, pool, 2)
	dir := dbUsers{uids[0]: users[0], uids[1]: users[1]}
	uc := NewUsecase(NewRepository(pool), item.NewRepository(pool), dir, notification.NewWriter(pool), fakeURLs{})
	tx, err := uc.Purchase(ctx, uids[1], itemID.String(), PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Ship(ctx, uids[0], tx.ID.String(), ShipInput{}); err != nil {
		t.Fatal(err)
	}
	// 発送を 10 日前にして、到着の予定日をすぎた状態にする
	if _, err := pool.Exec(ctx, `UPDATE transactions SET shipped_at = now() - interval '10 days' WHERE id = $1`, tx.ID); err != nil {
		t.Fatal(err)
	}

	fire := func(n int) (ok int, codes map[string]int) {
		codes = map[string]int{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := uc.RemindReceive(ctx, uids[0], tx.ID.String())
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					ok++
				} else {
					codes[conflictCode(err)]++
				}
			}()
		}
		wg.Wait()
		return ok, codes
	}

	for round := 1; round <= 3; round++ {
		ok, codes := fire(10)
		if ok != 1 || codes["REMINDER_COOLDOWN"]+codes["REMINDER_LIMIT_REACHED"] != 9 {
			t.Fatalf("round %d: success %d, codes %v", round, ok, codes)
		}
		// 24 時間たったことにする
		if _, err := pool.Exec(ctx, `UPDATE transactions SET last_receive_reminder_at = last_receive_reminder_at - interval '25 hours' WHERE id = $1`, tx.ID); err != nil {
			t.Fatal(err)
		}
	}
	ok, codes := fire(5)
	if ok != 0 || codes["REMINDER_LIMIT_REACHED"] != 5 {
		t.Fatalf("after 3: success %d, codes %v", ok, codes)
	}
	var count, notes int
	_ = pool.QueryRow(ctx, `SELECT receive_reminder_count FROM transactions WHERE id = $1`, tx.ID).Scan(&count)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND type = 'receive_reminder'`, users[1]).Scan(&notes)
	if count != 3 || notes != 3 {
		t.Errorf("count %d, notifications %d", count, notes)
	}
}
