package transaction

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
)

func ptr(s string) *string { return &s }

func conflictCode(err error) string {
	var c *ConflictError
	if errors.As(err, &c) {
		return c.Code
	}
	return ""
}

// 購入 → 発送 → 受取評価 → 出品者評価 → 完了 の流れ全体。
func TestFullFlow(t *testing.T) {
	ctx := context.Background()
	w := newWorld()

	tx, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{PaymentMethod: ptr("mock")})
	if err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if tx.Status != StatusPurchased || tx.Price != 4800 || tx.MyRole != RoleBuyer || tx.NextAction != ActionWaitForShipping {
		t.Fatalf("purchase result: %+v", tx)
	}
	if tx.Item.ThumbnailURL == nil || *tx.Item.ThumbnailURL != "http://test/media/x.jpg" || tx.PaymentMethod != PaymentCard {
		t.Errorf("thumbnail/payment: %+v", tx)
	}
	if w.items.items[w.itemID].status != item.StatusSold {
		t.Error("item should be sold")
	}
	assertNotified(t, w.notes, 0, w.sellerID, notification.TypeTransaction)

	// 出品者から見ると「発送する」
	st, _, err := w.uc.Get(ctx, "seller", tx.ID.String())
	if err != nil || st.MyRole != RoleSeller || st.NextAction != ActionShip {
		t.Fatalf("seller view: %+v %v", st, err)
	}

	st, err = w.uc.Ship(ctx, "seller", tx.ID.String(), ShipInput{})
	if err != nil || st.Status != StatusShipped || st.NextAction != ActionWaitForReceive {
		t.Fatalf("ship: %+v %v", st, err)
	}
	assertNotified(t, w.notes, 1, w.buyerID, notification.TypeTransaction)

	st, rv, err := w.uc.Receive(ctx, "buyer", tx.ID.String(), ReviewInput{Rating: ptr("normal"), Comment: ptr("  ふつうでした  ")})
	if err != nil || st.Status != StatusReceived || st.NextAction != ActionWaitForSellerReview {
		t.Fatalf("receive: %+v %v", st, err)
	}
	if rv.Rating != "normal" || rv.Comment != "ふつうでした" || rv.ReviewerRole != RoleBuyer {
		t.Errorf("buyer review: %+v", rv)
	}
	assertNotified(t, w.notes, 2, w.sellerID, notification.TypeReview)

	st, rv, err = w.uc.SellerReview(ctx, "seller", tx.ID.String(), ReviewInput{Rating: ptr("good")})
	if err != nil || st.Status != StatusCompleted || st.NextAction != ActionNone || st.CompletedAt == nil {
		t.Fatalf("seller review: %+v %v", st, err)
	}
	if rv.ReviewerRole != RoleSeller || rv.Comment != "" {
		t.Errorf("seller review: %+v", rv)
	}
	assertNotified(t, w.notes, 3, w.buyerID, notification.TypeReview)

	_, reviews, _ := w.uc.Get(ctx, "buyer", tx.ID.String())
	if len(reviews) != 2 {
		t.Errorf("reviews: %d", len(reviews))
	}
}

func assertNotified(t *testing.T, n *fakeNotifier, i int, to uuid.UUID, typ string) {
	t.Helper()
	if len(n.sent) <= i {
		t.Fatalf("notification %d was not sent (sent %d)", i, len(n.sent))
	}
	got := n.sent[i]
	if got.UserID != to || got.Type != typ || !strings.HasPrefix(got.LinkPath, "/transactions/") || got.DedupeKey == "" {
		t.Errorf("notification %d: %+v", i, got)
	}
}

func TestPurchaseErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("own item", func(t *testing.T) {
		w := newWorld()
		_, err := w.uc.Purchase(ctx, "seller", w.itemID.String(), PurchaseInput{})
		if conflictCode(err) != "CANNOT_BUY_OWN_ITEM" {
			t.Errorf("got %v", err)
		}
	})
	t.Run("already sold (second buyer)", func(t *testing.T) {
		w := newWorld()
		if _, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{}); err != nil {
			t.Fatal(err)
		}
		_, err := w.uc.Purchase(ctx, "other", w.itemID.String(), PurchaseInput{})
		if conflictCode(err) != "ITEM_NOT_AVAILABLE" {
			t.Errorf("got %v", err)
		}
		if len(w.repo.txs) != 1 {
			t.Errorf("transactions: %d", len(w.repo.txs))
		}
	})
	t.Run("standby item is hidden", func(t *testing.T) {
		w := newWorld()
		w.items.items[w.itemID].status = item.StatusStandby
		if _, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("hidden item", func(t *testing.T) {
		w := newWorld()
		w.items.items[w.itemID].hidden = true
		if _, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("bad item id", func(t *testing.T) {
		w := newWorld()
		if _, err := w.uc.Purchase(ctx, "buyer", "nope", PurchaseInput{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("not registered", func(t *testing.T) {
		w := newWorld()
		if _, err := w.uc.Purchase(ctx, "stranger", w.itemID.String(), PurchaseInput{}); !errors.Is(err, ErrNotRegistered) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("unknown payment method", func(t *testing.T) {
		w := newWorld()
		_, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{PaymentMethod: ptr("bitcoin")})
		var v *ValidationError
		if !errors.As(err, &v) || v.Fields["paymentMethod"] != "invalid" {
			t.Errorf("got %v", err)
		}
	})
}

// 立場と状態のチェック：違う人・違う順番では進められない。
func TestRoleAndStateChecks(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	tx, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	id := tx.ID.String()
	good := ReviewInput{Rating: ptr("good")}

	// 当事者でない人には存在を見せない
	if _, _, err := w.uc.Get(ctx, "other", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("other get: %v", err)
	}
	if _, err := w.uc.Ship(ctx, "other", id, ShipInput{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("other ship: %v", err)
	}
	// 買い手は発送できない
	if _, err := w.uc.Ship(ctx, "buyer", id, ShipInput{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("buyer ship: %v", err)
	}
	// 発送前に受け取れない
	if _, _, err := w.uc.Receive(ctx, "buyer", id, good); conflictCode(err) != "INVALID_TRANSACTION_STATE" {
		t.Errorf("receive before ship: %v", err)
	}
	// 出品者は受取評価できない
	if _, _, err := w.uc.Receive(ctx, "seller", id, good); !errors.Is(err, ErrForbidden) {
		t.Errorf("seller receive: %v", err)
	}
	if _, err := w.uc.Ship(ctx, "seller", id, ShipInput{}); err != nil {
		t.Fatal(err)
	}
	// 二重発送
	if _, err := w.uc.Ship(ctx, "seller", id, ShipInput{}); conflictCode(err) != "INVALID_TRANSACTION_STATE" {
		t.Errorf("double ship: %v", err)
	}
	// 受取前に出品者は評価できない
	if _, _, err := w.uc.SellerReview(ctx, "seller", id, good); conflictCode(err) != "INVALID_TRANSACTION_STATE" {
		t.Errorf("seller review before receive: %v", err)
	}
	// 評価の入力チェック
	for _, in := range []ReviewInput{{}, {Rating: ptr("great")}, {Rating: ptr("good"), Comment: ptr(strings.Repeat("あ", 301))}} {
		var v *ValidationError
		if _, _, err := w.uc.Receive(ctx, "buyer", id, in); !errors.As(err, &v) {
			t.Errorf("invalid review %+v: %v", in, err)
		}
	}
	if _, _, err := w.uc.Receive(ctx, "buyer", id, good); err != nil {
		t.Fatal(err)
	}
	// 2 回目の受取評価
	if _, _, err := w.uc.Receive(ctx, "buyer", id, good); conflictCode(err) != "INVALID_TRANSACTION_STATE" {
		t.Errorf("double receive: %v", err)
	}
	// 買い手は出品者評価（買い手の評価）をできない
	if _, _, err := w.uc.SellerReview(ctx, "buyer", id, good); !errors.Is(err, ErrForbidden) {
		t.Errorf("buyer seller-review: %v", err)
	}
}

// 評価がすでにあれば（DB の UNIQUE 制約）状態の更新も取り消され、409 になる。
func TestReviewConflictRollsBack(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	tx, _ := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{})
	_, _ = w.uc.Ship(ctx, "seller", tx.ID.String(), ShipInput{})
	w.repo.revRole[tx.ID.String()+"/buyer"] = true // ほかのリクエストが先に評価を入れた

	_, _, err := w.uc.Receive(ctx, "buyer", tx.ID.String(), ReviewInput{Rating: ptr("good")})
	if conflictCode(err) != "INVALID_TRANSACTION_STATE" {
		t.Fatalf("got %v", err)
	}
	if got := w.repo.txs[tx.ID].Transaction.Status; got != StatusShipped {
		t.Errorf("status should be rolled back to shipped, got %s", got)
	}
}

func TestListMine(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	if _, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{}); err != nil {
		t.Fatal(err)
	}
	active := false
	res, err := w.uc.List(ctx, "buyer", ListParams{Role: RoleBuyer, Completed: &active, Limit: 20})
	if err != nil || len(res.Items) != 1 || res.Items[0].MyRole != RoleBuyer || res.NextCursor != nil {
		t.Fatalf("buyer list: %+v %v", res, err)
	}
	res, _ = w.uc.List(ctx, "buyer", ListParams{Role: RoleSeller, Limit: 20})
	if len(res.Items) != 0 {
		t.Errorf("buyer as seller: %+v", res)
	}
	res, _ = w.uc.List(ctx, "seller", ListParams{Role: RoleSeller, Limit: 20})
	if len(res.Items) != 1 || res.Items[0].NextAction != ActionShip {
		t.Errorf("seller list: %+v", res)
	}
}

func TestNextAction(t *testing.T) {
	tests := []struct{ status, role, want string }{
		{StatusPurchased, RoleSeller, ActionShip},
		{StatusPurchased, RoleBuyer, ActionWaitForShipping},
		{StatusShipped, RoleBuyer, ActionReceiveAndReview},
		{StatusShipped, RoleSeller, ActionWaitForReceive},
		{StatusReceived, RoleSeller, ActionSellerReview},
		{StatusReceived, RoleBuyer, ActionWaitForSellerReview},
		{StatusCompleted, RoleBuyer, ActionNone},
	}
	for _, tt := range tests {
		if got := NextAction(tt.status, tt.role); got != tt.want {
			t.Errorf("%s/%s: got %s want %s", tt.status, tt.role, got, tt.want)
		}
	}
}

func TestPaymentMethods(t *testing.T) {
	ctx := context.Background()
	for _, m := range []string{PaymentCard, PaymentKonbini} {
		w := newWorld()
		tx, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{PaymentMethod: ptr(m)})
		if err != nil || tx.PaymentMethod != m {
			t.Errorf("%s: %+v %v", m, tx, err)
		}
	}
	// 売上金が足りなければ買えない（商品が売り切れのままにならないのは DB のテストで見る）
	w := newWorld()
	_, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{PaymentMethod: ptr(PaymentBalance)})
	if conflictCode(err) != "INSUFFICIENT_BALANCE" {
		t.Errorf("got %v", err)
	}
}

func TestSaleCompletionNotifiesBalance(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	tx, _ := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{})
	if _, err := w.uc.Ship(ctx, "seller", tx.ID.String(), ShipInput{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.uc.Receive(ctx, "buyer", tx.ID.String(), ReviewInput{Rating: ptr("good")}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.uc.SellerReview(ctx, "seller", tx.ID.String(), ReviewInput{Rating: ptr("good")}); err != nil {
		t.Fatal(err)
	}
	b, err := w.uc.Balance(ctx, "seller")
	if err != nil || b.Balance != 4800 {
		t.Errorf("balance: %+v %v", b, err)
	}
	last := w.notes.sent[len(w.notes.sent)-1]
	if last.UserID != w.sellerID || last.Title != "売上金が入りました" || !strings.Contains(last.Body, "¥4,800") {
		t.Errorf("last notification: %+v", last)
	}
}
