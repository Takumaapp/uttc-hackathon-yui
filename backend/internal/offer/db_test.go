package offer

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/offer/
// 自分で作った行は最後に消す。

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
	"github.com/uttc-hackathon/backend/internal/transaction"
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

type dbUsers map[string]uuid.UUID

func (d dbUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := d[uid]
	return id, ok, nil
}

type fakeURLs struct{}

func (fakeURLs) PublicURL(key string) string { return "https://example.test/" + key }

// world はテスト 1 つ分の登場人物：出品者 seller、買い手 a・b、無関係の人 other と、seller の商品（1000 円）。
type world struct {
	pool   *pgxpool.Pool
	dir    dbUsers
	uids   map[string]string // seller / a / b / other → firebase uid
	ids    map[string]uuid.UUID
	itemID uuid.UUID
	offers *Usecase
	tx     *transaction.Usecase
}

func newWorld(t *testing.T) *world { return newWorldOn(t, openTestDB(t)) }

// newWorldOn は同じ DB の接続（pool）を使い回す（くり返すテストで接続を使い切らないように）。
func newWorldOn(t *testing.T, pool *pgxpool.Pool) *world {
	t.Helper()
	ctx := context.Background()
	w := &world{pool: pool, dir: dbUsers{}, uids: map[string]string{}, ids: map[string]uuid.UUID{}}
	var all []uuid.UUID
	for _, name := range []string{"seller", "a", "b", "other"} {
		uid := "offertest-" + uuid.NewString()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, $2) RETURNING id`, uid, "名前-"+name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		w.dir[uid], w.uids[name], w.ids[name] = id, uid, id
		all = append(all, id)
	}
	w.itemID = w.newItem(t, "seller", 1000)
	t.Cleanup(func() {
		ctx := context.Background()
		for _, q := range []string{
			`DELETE FROM notifications WHERE user_id = ANY($1)`,
			`DELETE FROM search_events WHERE user_id = ANY($1)`,
			`DELETE FROM transactions WHERE seller_id = ANY($1)`,
			`DELETE FROM price_offers WHERE seller_id = ANY($1)`,
			`DELETE FROM items WHERE seller_id = ANY($1)`,
			`DELETE FROM users WHERE id = ANY($1)`,
		} {
			if _, err := pool.Exec(ctx, q, all); err != nil {
				t.Errorf("cleanup %q: %v", q, err)
			}
		}
	})
	repo := NewRepository(pool)
	notifier := notification.NewWriter(pool)
	w.offers = NewUsecase(repo, w.dir, notifier, fakeURLs{})
	w.tx = transaction.NewUsecase(transaction.NewRepository(pool), item.NewRepository(pool), w.dir, notifier, fakeURLs{})
	w.tx.UseOffers(repo)
	return w
}

func (w *world) newItem(t *testing.T, owner string, price int) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := w.pool.QueryRow(context.Background(), `
		INSERT INTO items (seller_id, status, title, category_code, condition, price, shipping_method, listed_at)
		VALUES ($1, 'listed', 'テストの商品', (SELECT code FROM categories LIMIT 1), 3, $2, 'postal', now())
		RETURNING id`, w.ids[owner], price).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (w *world) post(who string, price int, msg string) (Offer, error) {
	return w.offers.Post(context.Background(), w.uids[who], w.itemID.String(), PostInput{Price: &price, Message: &msg})
}

func (w *world) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := w.pool.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func conflictCode(err error) string {
	var c *ConflictError
	if errors.As(err, &c) {
		return c.Code
	}
	return ""
}

func validationField(err error) string {
	var v *ValidationError
	if errors.As(err, &v) {
		for k, r := range v.Fields {
			return k + ":" + r
		}
	}
	return ""
}

func TestPostRulesDB(t *testing.T) {
	w := newWorld(t)

	// 半額ちょうどは通る。半額未満・出品価格以上は 400
	if _, err := w.post("a", 499, ""); validationField(err) != "price:too_low" {
		t.Errorf("49.9%%: %v", err)
	}
	if _, err := w.post("a", 1000, ""); validationField(err) != "price:too_high" {
		t.Errorf("same price: %v", err)
	}
	if _, err := w.post("a", 1200, ""); validationField(err) != "price:too_high" {
		t.Errorf("above: %v", err)
	}
	if _, err := w.offers.Post(context.Background(), w.uids["a"], w.itemID.String(), PostInput{}); validationField(err) != "price:required" {
		t.Errorf("missing price: %v", err)
	}
	long := strings.Repeat("あ", MaxMessageLen+1)
	if _, err := w.post("a", 700, long); validationField(err) != "message:too_long" {
		t.Errorf("long message: %v", err)
	}
	o, err := w.post("a", 500, "  お願いします  ")
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != StatusPending || o.Price != 500 || o.Message != "お願いします" || o.MyRole != "buyer" || o.Buyer != nil {
		t.Errorf("offer = %+v", o)
	}

	// 出し直すと同じ行が置きかわる（1 人 1 商品 1 つ）。返事待ちに戻る
	o2, err := w.post("a", 800, "")
	if err != nil {
		t.Fatal(err)
	}
	var n int
	_ = w.pool.QueryRow(context.Background(), `SELECT count(*) FROM price_offers WHERE item_id = $1`, w.itemID).Scan(&n)
	if n != 1 || o2.ID != o.ID || o2.Price != 800 {
		t.Errorf("rows %d, same id %v, price %d", n, o2.ID == o.ID, o2.Price)
	}

	// 自分の商品・売り切れ・非表示・スタンバイは 409、値下げ交渉なしの設定も 409
	if _, err := w.offers.Post(context.Background(), w.uids["seller"], w.itemID.String(), PostInput{Price: ptr(800)}); conflictCode(err) != "CANNOT_OFFER_ON_OWN_ITEM" {
		t.Errorf("own item: %v", err)
	}
	w.exec(t, `UPDATE items SET price_negotiation = 'none' WHERE id = $1`, w.itemID)
	if _, err := w.post("b", 800, ""); conflictCode(err) != "NEGOTIATION_NOT_ACCEPTED" {
		t.Errorf("none: %v", err)
	}
	w.exec(t, `UPDATE items SET price_negotiation = 'ok', status = 'suspended', hidden_at = now() WHERE id = $1`, w.itemID)
	if _, err := w.post("b", 800, ""); conflictCode(err) != "ITEM_NOT_AVAILABLE" {
		t.Errorf("hidden: %v", err)
	}
	w.exec(t, `UPDATE items SET hidden_at = NULL, status = 'standby' WHERE id = $1`, w.itemID)
	if _, err := w.post("b", 800, ""); conflictCode(err) != "ITEM_NOT_AVAILABLE" {
		t.Errorf("standby: %v", err)
	}
	w.exec(t, `UPDATE items SET status = 'sold', sold_at = now() WHERE id = $1`, w.itemID)
	if _, err := w.post("b", 800, ""); conflictCode(err) != "ITEM_NOT_AVAILABLE" {
		t.Errorf("sold: %v", err)
	}
	if _, err := w.offers.Post(context.Background(), w.uids["b"], uuid.NewString(), PostInput{Price: ptr(800)}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing item: %v", err)
	}

	// 300 円の商品は、半額を下げると下限（300 円）を割るので交渉できない
	cheap := w.newItem(t, "seller", 300)
	if _, err := w.offers.Post(context.Background(), w.uids["a"], cheap.String(), PostInput{Price: ptr(299)}); conflictCode(err) != "PRICE_TOO_LOW_TO_NEGOTIATE" {
		t.Errorf("cheap: %v", err)
	}
	// 500 円の商品の下限は 300 円（半額 250 円は取引の下限を割る）
	mid := w.newItem(t, "seller", 500)
	if _, err := w.offers.Post(context.Background(), w.uids["a"], mid.String(), PostInput{Price: ptr(299)}); validationField(err) != "price:too_low" {
		t.Errorf("mid low: %v", err)
	}
	if _, err := w.offers.Post(context.Background(), w.uids["a"], mid.String(), PostInput{Price: ptr(300)}); err != nil {
		t.Errorf("mid ok: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

// 見える人・操作できる人のきまり。通知には買い手の名前を入れない。
func TestVisibilityAndNotificationsDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	o, err := w.post("a", 700, "")
	if err != nil {
		t.Fatal(err)
	}
	id := o.ID.String()

	// 出品者への通知：金額は入るが、買い手の名前は入らない
	var title, body string
	if err := w.pool.QueryRow(ctx, `SELECT title, body FROM notifications WHERE user_id = $1 AND type = 'offer_received'`, w.ids["seller"]).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(title, "¥700で買いたい人がいます") || strings.Contains(title+body, "名前-a") {
		t.Errorf("notification = %q / %q", title, body)
	}

	// 当事者以外は 404（買い手の提案の確認・一覧・1 件・承認・お断り）
	if _, err := w.offers.Get(ctx, w.uids["other"], id); !errors.Is(err, ErrNotFound) {
		t.Errorf("other get: %v", err)
	}
	if _, err := w.offers.Approve(ctx, w.uids["other"], id); !errors.Is(err, ErrNotFound) {
		t.Errorf("other approve: %v", err)
	}
	if _, err := w.offers.Decline(ctx, w.uids["other"], id); !errors.Is(err, ErrNotFound) {
		t.Errorf("other decline: %v", err)
	}
	if _, err := w.offers.ListForItem(ctx, w.uids["other"], w.itemID.String()); !errors.Is(err, ErrNotFound) {
		t.Errorf("other list for item: %v", err)
	}
	if _, err := w.offers.ListForItem(ctx, w.uids["a"], w.itemID.String()); !errors.Is(err, ErrNotFound) {
		t.Errorf("buyer list for item: %v", err)
	}
	if got, err := w.offers.Mine(ctx, w.uids["other"], w.itemID.String()); err != nil || got != nil {
		t.Errorf("other mine: %v %v", got, err)
	}
	if got, err := w.offers.Mine(ctx, w.uids["b"], w.itemID.String()); err != nil || got != nil {
		t.Errorf("b mine should not see a's offer: %v %v", got, err)
	}
	// 買い手が自分で承認はできない（403）
	if _, err := w.offers.Approve(ctx, w.uids["a"], id); !errors.Is(err, ErrForbidden) {
		t.Errorf("buyer approve: %v", err)
	}

	// 出品者には買い手の名前が見える。買い手には見えない
	list, err := w.offers.ListForItem(ctx, w.uids["seller"], w.itemID.String())
	if err != nil || len(list) != 1 || list[0].Buyer == nil || list[0].Buyer.DisplayName != "名前-a" || list[0].MyRole != "seller" {
		t.Errorf("seller list = %+v, %v", list, err)
	}
	mine, err := w.offers.Mine(ctx, w.uids["a"], w.itemID.String())
	if err != nil || mine == nil || mine.Buyer != nil {
		t.Errorf("buyer mine = %+v, %v", mine, err)
	}

	// 承認 → 買い手に通知（48 時間）。2 回目は 409
	ap, err := w.offers.Approve(ctx, w.uids["seller"], id)
	if err != nil || ap.Status != StatusApproved || ap.ExpiresAt == nil {
		t.Fatalf("approve = %+v, %v", ap, err)
	}
	if d := ap.ExpiresAt.Sub(*ap.RespondedAt); d < 47*time.Hour+59*time.Minute || d > 48*time.Hour+time.Minute {
		t.Errorf("valid for %v", d)
	}
	if _, err := w.offers.Approve(ctx, w.uids["seller"], id); conflictCode(err) != "OFFER_NOT_PENDING" {
		t.Errorf("approve twice: %v", err)
	}
	if err := w.pool.QueryRow(ctx, `SELECT title FROM notifications WHERE user_id = $1 AND type = 'offer_answered'`, w.ids["a"]).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "¥700で買えるようになりました（48時間）" {
		t.Errorf("approved title = %q", title)
	}

	// お断りは丁寧な通知
	ob, err := w.post("b", 600, "")
	if err != nil {
		t.Fatal(err)
	}
	dec, err := w.offers.Decline(ctx, w.uids["seller"], ob.ID.String())
	if err != nil || dec.Status != StatusDeclined {
		t.Fatalf("decline = %+v, %v", dec, err)
	}
	if err := w.pool.QueryRow(ctx, `SELECT body FROM notifications WHERE user_id = $1 AND type = 'offer_answered'`, w.ids["b"]).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "ありがとうございました") {
		t.Errorf("declined body = %q", body)
	}
	// 出し直すと、お断り済みでも新しい提案（返事待ち）になる
	again, err := w.post("b", 650, "")
	if err != nil || again.Status != StatusPending {
		t.Errorf("repost after decline = %+v, %v", again, err)
	}

	// 需要ログの行動 price_offer が記録できる（重みの行がある）
	w.exec(t, `INSERT INTO search_events (user_id, event_type, category_code, item_id)
		VALUES ($1, 'price_offer', (SELECT code FROM categories LIMIT 1), $2)`, w.ids["a"], w.itemID)
}

// 承認された提案の値段で買える。期限が切れたら出品価格に戻る（読むときと購入のときに now() と比べる）。
func TestPurchaseAtOfferPriceAndExpiryDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	o, err := w.post("a", 700, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.offers.Approve(ctx, w.uids["seller"], o.ID.String()); err != nil {
		t.Fatal(err)
	}

	// 期限が切れた承認済みは expired と読める。購入は出品価格
	w.exec(t, `UPDATE price_offers SET expires_at = now() - interval '1 minute' WHERE id = $1`, o.ID)
	mine, _ := w.offers.Mine(ctx, w.uids["a"], w.itemID.String())
	if mine == nil || mine.Status != StatusExpired {
		t.Errorf("expired offer = %+v", mine)
	}
	if list, _ := w.offers.ListReceived(ctx, w.uids["seller"]); len(list) != 0 {
		t.Errorf("expired offers must leave the received list: %+v", list)
	}
	tx, err := w.tx.Purchase(ctx, w.uids["a"], w.itemID.String(), transaction.PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if tx.Price != 1000 {
		t.Errorf("expired offer: paid %d, want 1000", tx.Price)
	}

	// 期限内なら提案の値段（別の商品で確かめる）
	w.itemID = w.newItem(t, "seller", 2000)
	o, err = w.post("a", 1500, "")
	if err != nil {
		t.Fatal(err)
	}
	// 承認前（返事待ち）は出品価格
	if _, err := w.offers.Approve(ctx, w.uids["seller"], o.ID.String()); err != nil {
		t.Fatal(err)
	}
	tx, err = w.tx.Purchase(ctx, w.uids["a"], w.itemID.String(), transaction.PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if tx.Price != 1500 || tx.Item.Price != 1500 {
		t.Errorf("paid %d (item %d), want 1500", tx.Price, tx.Item.Price)
	}
	var st string
	_ = w.pool.QueryRow(ctx, `SELECT status FROM price_offers WHERE id = $1`, o.ID).Scan(&st)
	if st != StatusPurchased {
		t.Errorf("offer status = %s", st)
	}
}

// 返事待ち（まだ承認されていない）の提案では、安くは買えない。
func TestPendingOfferDoesNotLowerPriceDB(t *testing.T) {
	w := newWorld(t)
	if _, err := w.post("a", 700, ""); err != nil {
		t.Fatal(err)
	}
	tx, err := w.tx.Purchase(context.Background(), w.uids["a"], w.itemID.String(), transaction.PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if tx.Price != 1000 {
		t.Errorf("paid %d, want 1000", tx.Price)
	}
}

// 売上金払いも提案の値段で計算する（残高 700 円でも、700 円の提案なら買える。出品価格 1000 円なら足りない）。
func TestBalancePaymentUsesOfferPriceDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	// a は別の取引で 700 円を売り上げた（完了済み）→ 売上金 700 円
	other := w.newItem(t, "a", 700)
	w.exec(t, `UPDATE items SET status = 'sold', sold_at = now() WHERE id = $1`, other)
	w.exec(t, `INSERT INTO transactions (item_id, buyer_id, seller_id, price, shipping_method, status, shipped_at, received_at, completed_at)
		VALUES ($1, $2, $3, 700, 'postal', 'completed', now(), now(), now())`, other, w.ids["other"], w.ids["a"])

	bal := transaction.PurchaseInput{PaymentMethod: ptr("balance")}
	if _, err := w.tx.Purchase(ctx, w.uids["a"], w.itemID.String(), bal); conflictCodeTx(err) != "INSUFFICIENT_BALANCE" {
		t.Fatalf("without an offer: %v", err)
	}
	o, err := w.post("a", 700, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.offers.Approve(ctx, w.uids["seller"], o.ID.String()); err != nil {
		t.Fatal(err)
	}
	tx, err := w.tx.Purchase(ctx, w.uids["a"], w.itemID.String(), bal)
	if err != nil {
		t.Fatal(err)
	}
	if tx.Price != 700 {
		t.Errorf("paid %d", tx.Price)
	}
	b, err := w.tx.Balance(ctx, w.uids["a"])
	if err != nil || b.Balance != 0 {
		t.Errorf("balance after = %+v, %v", b, err)
	}
}

func conflictCodeTx(err error) string {
	var c *transaction.ConflictError
	if errors.As(err, &c) {
		return c.Code
	}
	return ""
}

// 承認された提案を持つ買い手 a と、持たない買い手 b が同時に同じ商品を買う。勝つのは必ず 1 人で、
// 値段は勝った人の値段（a なら提案の 700 円、b なら出品価格 1000 円）。負けた人は売り切れ、残りの提案は closed になる。
func TestRaceApprovedBuyerVsRegularBuyerDB(t *testing.T) {
	pool := openTestDB(t)
	const rounds = 30
	aWon, bWon := 0, 0
	for i := 0; i < rounds; i++ {
		w := newWorldOn(t, pool)
		ctx := context.Background()
		o, err := w.post("a", 700, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.offers.Approve(ctx, w.uids["seller"], o.ID.String()); err != nil {
			t.Fatal(err)
		}
		// b も返事待ちの提案を持っている（商品が売れたら closed になる）
		if _, err := w.post("b", 600, ""); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		var start = make(chan struct{})
		res := map[string]transaction.Transaction{}
		errs := map[string]error{}
		var mu sync.Mutex
		for _, who := range []string{"a", "b"} {
			wg.Add(1)
			go func(who string) {
				defer wg.Done()
				<-start
				tx, err := w.tx.Purchase(ctx, w.uids[who], w.itemID.String(), transaction.PurchaseInput{})
				mu.Lock()
				res[who], errs[who] = tx, err
				mu.Unlock()
			}(who)
		}
		close(start)
		wg.Wait()

		winners := 0
		for _, who := range []string{"a", "b"} {
			switch {
			case errs[who] == nil:
				winners++
				want := 1000
				if who == "a" {
					want, aWon = 700, aWon+1
				} else {
					bWon++
				}
				if res[who].Price != want {
					t.Fatalf("round %d: %s paid %d, want %d", i, who, res[who].Price, want)
				}
			case conflictCodeTx(errs[who]) != "ITEM_NOT_AVAILABLE":
				t.Fatalf("round %d: %s: %v", i, who, errs[who])
			}
		}
		if winners != 1 {
			t.Fatalf("round %d: %d winners", i, winners)
		}
		var txCount, paid int
		_ = w.pool.QueryRow(ctx, `SELECT count(*), COALESCE(max(price), 0) FROM transactions WHERE item_id = $1`, w.itemID).Scan(&txCount, &paid)
		if txCount != 1 {
			t.Fatalf("round %d: %d transactions", i, txCount)
		}
		var open int
		_ = w.pool.QueryRow(ctx, `SELECT count(*) FROM price_offers WHERE item_id = $1 AND status IN ('pending', 'approved')`, w.itemID).Scan(&open)
		if open != 0 {
			t.Fatalf("round %d: %d offers still open after the sale", i, open)
		}
		var aSt string
		_ = w.pool.QueryRow(ctx, `SELECT status FROM price_offers WHERE id = $1`, o.ID).Scan(&aSt)
		if wantSt := map[bool]string{true: StatusPurchased, false: StatusClosed}[errs["a"] == nil]; aSt != wantSt {
			t.Fatalf("round %d: a's offer status %s, want %s", i, aSt, wantSt)
		}
	}
	t.Logf("a (offer) won %d, b (listing price) won %d of %d", aWon, bWon, rounds)
}

// 承認済みの提案を 2 人が持っていて同時に買うときも、勝つのは 1 人（それぞれの提案の値段で買う）。
func TestRaceTwoApprovedBuyersDB(t *testing.T) {
	pool := openTestDB(t)
	for i := 0; i < 10; i++ {
		w := newWorldOn(t, pool)
		ctx := context.Background()
		want := map[string]int{"a": 700, "b": 800}
		for who, price := range want {
			o, err := w.post(who, price, "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.offers.Approve(ctx, w.uids["seller"], o.ID.String()); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		ok := 0
		for who := range want {
			wg.Add(1)
			go func(who string) {
				defer wg.Done()
				tx, err := w.tx.Purchase(ctx, w.uids[who], w.itemID.String(), transaction.PurchaseInput{})
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					ok++
					if tx.Price != want[who] {
						t.Errorf("%s paid %d, want %d", who, tx.Price, want[who])
					}
				} else if conflictCodeTx(err) != "ITEM_NOT_AVAILABLE" {
					t.Errorf("%s: %v", who, err)
				}
			}(who)
		}
		wg.Wait()
		if ok != 1 {
			t.Fatalf("round %d: %d winners", i, ok)
		}
	}
}
