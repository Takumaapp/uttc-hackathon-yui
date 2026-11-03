package offer

// 探している人にオファーを送る（seeker.go）の本物の DB のテスト。TEST_DATABASE_URL があるときだけ動く。

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/notification"
	"github.com/uttc-hackathon/backend/internal/transaction"
)

// wireSeekers は探している人へのオファーをつなぐ（main.go と同じ）。
func (w *world) wireSeekers() {
	w.offers.UseSeekers(demand.NewRepository(w.pool), notification.NewWriter(w.pool))
}

// addSeekers は商品を探している人を n 人作る（商品と同じカテゴリで検索した記録を残す）。firebase uid の名前は "seekerN"。
func (w *world) addSeekers(t *testing.T, n int) []uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var ids []uuid.UUID
	for i := 0; i < n; i++ {
		uid := "offertest-" + uuid.NewString()
		var id uuid.UUID
		if err := w.pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, $2) RETURNING id`, uid, "探す人").Scan(&id); err != nil {
			t.Fatal(err)
		}
		w.exec(t, `INSERT INTO search_events (user_id, event_type, category_code)
			SELECT $1, 'filtered_search', category_code FROM items WHERE id = $2`, id, w.itemID)
		w.dir[uid] = id
		w.uids["s-"+id.String()] = uid
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM notifications WHERE user_id = ANY($1)`,
			`DELETE FROM search_events WHERE user_id = ANY($1)`,
			`DELETE FROM transactions WHERE buyer_id = ANY($1)`,
			`DELETE FROM price_offers WHERE buyer_id = ANY($1)`,
			`DELETE FROM users WHERE id = ANY($1)`,
		} {
			if _, err := w.pool.Exec(context.Background(), q, ids); err != nil {
				t.Errorf("cleanup %q: %v", q, err)
			}
		}
	})
	return ids
}

func (w *world) sendSeekers(who string, price int, msg string) (SeekerOfferState, error) {
	return w.offers.SendSeekerOffer(context.Background(), w.uids[who], w.itemID.String(), SeekerSendInput{Price: &price, Message: &msg})
}

func (w *world) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := w.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeekerSendFlowDB(t *testing.T) {
	w := newWorld(t)
	w.wireSeekers()
	ctx := context.Background()
	seekers := w.addSeekers(t, 5)
	// 受け取らない人：需要の共有をやめた人・見ただけの人・出品者本人
	optOut := w.addSeekers(t, 1)[0]
	w.exec(t, `UPDATE users SET demand_opt_out = true WHERE id = $1`, optOut)
	viewer := w.addSeekers(t, 1)[0]
	w.exec(t, `UPDATE search_events SET event_type = 'view' WHERE user_id = $1`, viewer)
	w.exec(t, `INSERT INTO search_events (user_id, event_type, category_code)
		SELECT $1, 'filtered_search', category_code FROM items WHERE id = $2`, w.ids["seller"], w.itemID)

	// 送る前：人数だけ（5 人）
	st, err := w.offers.SeekerOffers(ctx, w.uids["seller"], w.itemID.String())
	if err != nil {
		t.Fatal(err)
	}
	if st.RecipientCount == nil || *st.RecipientCount != 5 || st.RecipientLabel != "5人" || !st.CanSend {
		t.Fatalf("preview = %+v", st)
	}
	if st.MinPrice != 500 || st.MaxPrice != 999 {
		t.Errorf("price range = %d..%d", st.MinPrice, st.MaxPrice)
	}

	// 出品者以外は 404（買い手・無関係の人）
	if _, err := w.sendSeekers("a", 700, ""); err != ErrNotFound {
		t.Errorf("non seller send = %v", err)
	}
	if _, err := w.offers.SeekerOffers(ctx, w.uids["a"], w.itemID.String()); err != ErrNotFound {
		t.Errorf("non seller get = %v", err)
	}
	// 値段のきまり：出品価格より安く・半額以上
	if _, err := w.sendSeekers("seller", 1000, ""); validationField(err) != "price:too_high" {
		t.Errorf("1000: %v", err)
	}
	if _, err := w.sendSeekers("seller", 499, ""); validationField(err) != "price:too_low" {
		t.Errorf("499: %v", err)
	}
	if _, err := w.sendSeekers("seller", 700, strings.Repeat("あ", 101)); validationField(err) != "message:too_long" {
		t.Errorf("long message: %v", err)
	}
	if n := w.count(t, `SELECT count(*) FROM seeker_offer_sends WHERE item_id = $1`, w.itemID); n != 0 {
		t.Fatalf("rejected sends must not leave rows: %d", n)
	}

	st, err = w.sendSeekers("seller", 700, "お早めに")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Sends) != 1 || st.Sends[0].RecipientCount != 5 || st.Sends[0].Price != 700 || st.Sends[0].PurchasedCount != 0 {
		t.Fatalf("history = %+v", st.Sends)
	}
	if st.CanSend || st.BlockedReason != BlockedCooldown || st.AvailableAt == nil {
		t.Errorf("after send: %+v", st)
	}

	// 5 人ぶんの提案（すぐ買える・48 時間）と通知（出品者の名前なし）
	if n := w.count(t, `SELECT count(*) FROM price_offers WHERE item_id = $1 AND direction = 'seller_to_seekers' AND status = 'approved'
		AND price = 700 AND expires_at > now() + interval '47 hours' AND buyer_id = ANY($2)`, w.itemID, seekers); n != 5 {
		t.Errorf("offers = %d, want 5", n)
	}
	if n := w.count(t, `SELECT count(*) FROM price_offers WHERE item_id = $1 AND buyer_id = ANY($2)`, w.itemID, []uuid.UUID{optOut, viewer, w.ids["seller"]}); n != 0 {
		t.Errorf("excluded people got %d offers", n)
	}
	var title, body string
	if err := w.pool.QueryRow(ctx, `SELECT title, body FROM notifications WHERE user_id = $1 AND type = 'seeker_offer'`, seekers[0]).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(title, "¥700") || !strings.Contains(title, "48時間") || strings.Contains(title+body, "名前-seller") {
		t.Errorf("notification = %q / %q", title, body)
	}
	if n := w.count(t, `SELECT count(*) FROM notifications WHERE type = 'seeker_offer' AND user_id = ANY($1)`, seekers); n != 5 {
		t.Errorf("notifications = %d", n)
	}

	// 出品者には、受け取った人のことが何も見えない（届いた交渉・提案の詳細）
	if list, _ := w.offers.ListReceived(ctx, w.uids["seller"]); len(list) != 0 {
		t.Errorf("seeker offers leaked into received list: %+v", list)
	}
	var offerID uuid.UUID
	_ = w.pool.QueryRow(ctx, `SELECT id FROM price_offers WHERE buyer_id = $1 AND item_id = $2`, seekers[0], w.itemID).Scan(&offerID)
	if _, err := w.offers.Get(ctx, w.uids["seller"], offerID.String()); err != ErrNotFound {
		t.Errorf("seller reads seeker offer: %v", err)
	}
	if list, _ := w.offers.ListForItem(ctx, w.uids["seller"], w.itemID.String()); len(list) != 0 {
		t.Errorf("per-item list leaked: %+v", list)
	}

	// 受け取った人には「¥700 で買えます」のカード（承認済みの提案と同じ形。出品者の名前なし）
	mine, err := w.offers.Mine(ctx, w.uids["s-"+seekers[0].String()], w.itemID.String())
	if err != nil || mine == nil {
		t.Fatalf("mine = %+v, %v", mine, err)
	}
	if mine.Status != StatusApproved || mine.Price != 700 || mine.Direction != DirectionSellerToSeekers || mine.ExpiresAt == nil || mine.Buyer != nil || mine.MyRole != "buyer" {
		t.Errorf("mine = %+v", mine)
	}

	// 先に買った人が勝ち：seeker0 が ¥700 で買う → ほかの 4 人の提案は終わり、履歴の「買われた数」が 1
	tx, err := w.tx.Purchase(ctx, w.uids["s-"+seekers[0].String()], w.itemID.String(), transaction.PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if tx.Price != 700 {
		t.Errorf("paid %d, want 700", tx.Price)
	}
	if _, err := w.tx.Purchase(ctx, w.uids["s-"+seekers[1].String()], w.itemID.String(), transaction.PurchaseInput{}); conflictCodeTx(err) != "ITEM_NOT_AVAILABLE" {
		t.Errorf("second buyer: %v", err)
	}
	if n := w.count(t, `SELECT count(*) FROM price_offers WHERE item_id = $1 AND direction = 'seller_to_seekers' AND status = 'closed'`, w.itemID); n != 4 {
		t.Errorf("closed = %d, want 4", n)
	}
	st, err = w.offers.SeekerOffers(ctx, w.uids["seller"], w.itemID.String())
	if err != nil {
		t.Fatal(err)
	}
	if st.BlockedReason != BlockedUnavailable || len(st.Sends) != 1 || st.Sends[0].PurchasedCount != 1 {
		t.Errorf("after purchase: %+v", st)
	}
	if _, err := w.sendSeekers("seller", 600, ""); conflictCode(err) != "ITEM_NOT_AVAILABLE" {
		t.Errorf("send on sold item: %v", err)
	}
}

func TestSeekerSendLimitsDB(t *testing.T) {
	w := newWorld(t)
	w.wireSeekers()
	w.addSeekers(t, 4)

	if _, err := w.sendSeekers("seller", 800, ""); err != nil {
		t.Fatal(err)
	}
	// 24 時間以内：429（次に送れる時刻つき）
	_, err := w.sendSeekers("seller", 700, "")
	var c *ConflictError
	if conflictCode(err) != "SEEKER_OFFER_COOLDOWN" {
		t.Fatalf("cooldown: %v", err)
	}
	c = err.(*ConflictError)
	if c.Status != 429 || c.Fields["availableAt"] == "" {
		t.Errorf("cooldown error = %+v", c)
	}
	// 24 時間たったら次が送れるが、前回より安くする。前回のオファーが有効な人には送らない（届く人が 3 人未満 → 送れない）
	w.exec(t, `UPDATE seeker_offer_sends SET sent_at = now() - interval '25 hours' WHERE item_id = $1`, w.itemID)
	if _, err := w.sendSeekers("seller", 800, ""); validationField(err) != "price:not_lower_than_previous" {
		t.Errorf("same price: %v", err)
	}
	if _, err := w.sendSeekers("seller", 900, ""); validationField(err) != "price:not_lower_than_previous" {
		t.Errorf("higher price: %v", err)
	}
	// 前回のオファーがまだ有効な人も外さない：数えに入り、次の（より安い）送信で同じ行が新しい金額・期限・送信に更新され、もう一度通知が届く
	st, err := w.offers.SeekerOffers(context.Background(), w.uids["seller"], w.itemID.String())
	if err != nil || st.RecipientCount == nil || *st.RecipientCount != 4 || !st.CanSend || st.MaxPrice != 799 {
		t.Errorf("state = %+v, %v", st, err)
	}
	w.exec(t, `UPDATE price_offers SET expires_at = now() + interval '1 hour' WHERE item_id = $1`, w.itemID)
	if _, err := w.sendSeekers("seller", 700, ""); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, `SELECT count(*) FROM price_offers WHERE item_id = $1 AND direction = 'seller_to_seekers'`, w.itemID); n != 4 {
		t.Errorf("rows must not be duplicated: %d", n)
	}
	if n := w.count(t, `SELECT count(*) FROM price_offers o JOIN seeker_offer_sends s ON s.id = o.send_id
		WHERE o.item_id = $1 AND o.price = 700 AND o.status = 'approved' AND o.expires_at > now() + interval '47 hours' AND s.price = 700`, w.itemID); n != 4 {
		t.Errorf("updated offers = %d, want 4", n)
	}
	if n := w.count(t, `SELECT count(*) FROM notifications WHERE type = 'seeker_offer' AND title LIKE 'さらに値下げ：%' AND title NOT LIKE '%名前-seller%' AND link_path = $1`, "/items/"+w.itemID.String()); n != 4 {
		t.Errorf("re-notifications = %d, want 4", n)
	}
	var cnt int
	_ = w.pool.QueryRow(context.Background(), `SELECT recipient_count FROM seeker_offer_sends WHERE item_id = $1 AND price = 700`, w.itemID).Scan(&cnt)
	if cnt != 4 {
		t.Errorf("recipient_count = %d", cnt)
	}
	if n := w.count(t, `SELECT count(*) FROM price_offers WHERE item_id = $1 AND direction = 'seller_to_seekers' AND price = 700 AND status = 'approved'`, w.itemID); n != 4 {
		t.Errorf("refreshed offers = %d", n)
	}
	w.exec(t, `UPDATE seeker_offer_sends SET sent_at = now() - interval '25 hours' WHERE item_id = $1`, w.itemID)
	w.exec(t, `UPDATE price_offers SET expires_at = now() - interval '1 minute' WHERE item_id = $1`, w.itemID)
	if _, err := w.sendSeekers("seller", 600, ""); err != nil {
		t.Fatal(err)
	}
	// 合計 3 回まで
	w.exec(t, `UPDATE seeker_offer_sends SET sent_at = now() - interval '25 hours' WHERE item_id = $1`, w.itemID)
	w.exec(t, `UPDATE price_offers SET expires_at = now() - interval '1 minute' WHERE item_id = $1`, w.itemID)
	if _, err := w.sendSeekers("seller", 550, ""); conflictCode(err) != "SEEKER_OFFER_LIMIT_REACHED" {
		t.Errorf("4th send: %v", err)
	}
	if n := w.count(t, `SELECT count(*) FROM seeker_offer_sends WHERE item_id = $1`, w.itemID); n != 3 {
		t.Errorf("sends = %d", n)
	}
}

func TestSeekerSendNeedsThreeDB(t *testing.T) {
	w := newWorld(t)
	w.wireSeekers()
	w.addSeekers(t, 2)
	st, err := w.offers.SeekerOffers(context.Background(), w.uids["seller"], w.itemID.String())
	if err != nil {
		t.Fatal(err)
	}
	if st.CanSend || st.BlockedReason != BlockedFewSeekers || st.RecipientCount != nil || st.RecipientLabel != "少数" {
		t.Errorf("2 seekers: %+v", st)
	}
	if _, err := w.sendSeekers("seller", 700, ""); conflictCode(err) != "NOT_ENOUGH_SEEKERS" {
		t.Errorf("send to 2: %v", err)
	}
	if n := w.count(t, `SELECT count(*) FROM price_offers WHERE item_id = $1`, w.itemID); n != 0 {
		t.Errorf("offers = %d", n)
	}
}

func TestSeekerSendUnavailableItemDB(t *testing.T) {
	w := newWorld(t)
	w.wireSeekers()
	w.addSeekers(t, 3)
	w.exec(t, `UPDATE items SET hidden_at = now(), status = 'suspended' WHERE id = $1`, w.itemID)
	if _, err := w.sendSeekers("seller", 700, ""); conflictCode(err) != "ITEM_NOT_AVAILABLE" {
		t.Errorf("hidden: %v", err)
	}
	w.exec(t, `UPDATE items SET hidden_at = NULL, status = 'standby' WHERE id = $1`, w.itemID)
	if _, err := w.sendSeekers("seller", 700, ""); conflictCode(err) != "ITEM_NOT_AVAILABLE" {
		t.Errorf("standby: %v", err)
	}
}

// 100 人までしか送らない。
func TestSeekerSendCapDB(t *testing.T) {
	w := newWorld(t)
	w.wireSeekers()
	w.addSeekers(t, 105)
	st, err := w.sendSeekers("seller", 700, "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Sends[0].RecipientCount != MaxRecipients {
		t.Errorf("recipients = %d", st.Sends[0].RecipientCount)
	}
	if n := w.count(t, `SELECT count(*) FROM notifications WHERE type = 'seeker_offer' AND link_path = $1`, "/items/"+w.itemID.String()); n != MaxRecipients {
		t.Errorf("notifications = %d", n)
	}
}

// 同時に 10 回押しても、1 回しか通らない（商品の行のロックの中で履歴を読み直すため）。
func TestConcurrentSeekerSendDB(t *testing.T) {
	pool := openTestDB(t)
	for round := 0; round < 3; round++ {
		w := newWorldOn(t, pool)
		w.wireSeekers()
		w.addSeekers(t, 5)
		var wg sync.WaitGroup
		var mu sync.Mutex
		ok, cooldown := 0, 0
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := w.sendSeekers("seller", 700, "")
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					ok++
				case conflictCode(err) == "SEEKER_OFFER_COOLDOWN":
					cooldown++
				default:
					t.Errorf("unexpected: %v", err)
				}
			}()
		}
		wg.Wait()
		if ok != 1 || cooldown != 9 {
			t.Fatalf("round %d: %d succeeded, %d blocked", round, ok, cooldown)
		}
		if n := w.count(t, `SELECT count(*) FROM seeker_offer_sends WHERE item_id = $1`, w.itemID); n != 1 {
			t.Errorf("sends = %d", n)
		}
		if n := w.count(t, `SELECT count(*) FROM price_offers WHERE item_id = $1 AND direction = 'seller_to_seekers'`, w.itemID); n < 5 || n != w.count(t, `SELECT recipient_count FROM seeker_offer_sends WHERE item_id = $1`, w.itemID) {
			t.Errorf("offers = %d", n)
		}
		if n := w.count(t, `SELECT count(*) FROM notifications WHERE type = 'seeker_offer' AND link_path = $1`, "/items/"+w.itemID.String()); n < 5 || n != w.count(t, `SELECT recipient_count FROM seeker_offer_sends WHERE item_id = $1`, w.itemID) {
			t.Errorf("notifications = %d", n)
		}
	}
}

// 値下げ交渉（買い手 → 出品者）と「探している人」のオファーが両方ある買い手は、いちばん安い値段で買える。
func TestBuyerNegotiationAndSeekerOfferTakesCheaperDB(t *testing.T) {
	w := newWorld(t)
	w.wireSeekers()
	seekers := w.addSeekers(t, 3)
	ctx := context.Background()
	if _, err := w.sendSeekers("seller", 800, ""); err != nil {
		t.Fatal(err)
	}
	o, err := w.postAs(w.uids["s-"+seekers[0].String()], 600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.offers.Approve(ctx, w.uids["seller"], o.ID.String()); err != nil {
		t.Fatal(err)
	}
	tx, err := w.tx.Purchase(ctx, w.uids["s-"+seekers[0].String()], w.itemID.String(), transaction.PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if tx.Price != 600 {
		t.Errorf("paid %d, want 600", tx.Price)
	}
}

// postAs は firebase uid で値下げ交渉を出す。
func (w *world) postAs(uid string, price int) (Offer, error) {
	return w.offers.Post(context.Background(), uid, w.itemID.String(), PostInput{Price: &price})
}
