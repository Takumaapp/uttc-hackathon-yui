package transaction

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
	"github.com/uttc-hackathon/backend/internal/shipping"
)

// 発送済みの取引を 1 つ作る。発送時刻は固定の base。
func shippedWorld(t *testing.T) (*world, string, time.Time) {
	t.Helper()
	ctx := context.Background()
	w := newWorld()
	tx, err := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.uc.Ship(ctx, "seller", tx.ID.String(), ShipInput{}); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	w.repo.txs[tx.ID].Transaction.ShippedAt = &base
	w.uc.now = func() time.Time { return base }
	return w, tx.ID.String(), base
}

func remindCode(t *testing.T, w *world, uid, id string) (string, error) {
	t.Helper()
	_, err := w.uc.RemindReceive(context.Background(), uid, id)
	return conflictCode(err), err
}

func TestRemindReceiveRules(t *testing.T) {
	w, id, base := shippedWorld(t)
	eligible := reminderEligibleAt(*w.repo.txs[mustUUID(id)])
	if want := base.AddDate(0, 0, shipping.EstimateDays(nil, nil).MaxDays); !eligible.Equal(want) {
		t.Fatalf("eligible %v, want %v", eligible, want)
	}

	// 到着の予定日の前は押せない（理由と、いつから押せるかが分かる）
	if code, _ := remindCode(t, w, "seller", id); code != "REMINDER_TOO_EARLY" {
		t.Fatalf("early: %q", code)
	}
	v, _, _ := w.uc.Get(context.Background(), "seller", id)
	if v.Reminder.CanSend || v.Reminder.BlockedReason != BlockedNotArrived || v.Reminder.AvailableAt == nil || !v.Reminder.AvailableAt.Equal(eligible) {
		t.Fatalf("seller view before: %+v", v.Reminder)
	}

	// 予定日になったら 1 回目
	w.uc.now = func() time.Time { return eligible }
	before := len(w.notes.sent)
	res, err := w.uc.RemindReceive(context.Background(), "seller", id)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if res.Reminder.Count != 1 || res.Reminder.CanSend || res.Reminder.BlockedReason != BlockedCooldown {
		t.Errorf("after first: %+v", res.Reminder)
	}
	assertNotified(t, w.notes, before, w.buyerID, notification.TypeReceiveReminder)
	if n := w.notes.sent[before]; n.LinkPath != "/transactions/"+id {
		t.Errorf("link: %q", n.LinkPath)
	}

	// 買い手には「届いています」
	bv, _, _ := w.uc.Get(context.Background(), "buyer", id)
	if !bv.Reminder.Pending || bv.Reminder.CanSend {
		t.Errorf("buyer view: %+v", bv.Reminder)
	}

	// 24 時間未満は 429（クールダウン）。ちょうど 24 時間なら通る
	w.uc.now = func() time.Time { return eligible.Add(24*time.Hour - time.Second) }
	code, err := remindCode(t, w, "seller", id)
	if code != "REMINDER_COOLDOWN" || err.(*ConflictError).Status != 429 {
		t.Fatalf("cooldown: %q %v", code, err)
	}
	if len(w.notes.sent) != before+1 {
		t.Error("blocked press must not notify")
	}
	w.uc.now = func() time.Time { return eligible.Add(24 * time.Hour) }
	if _, err := w.uc.RemindReceive(context.Background(), "seller", id); err != nil {
		t.Fatalf("second: %v", err)
	}
	w.uc.now = func() time.Time { return eligible.Add(48 * time.Hour) }
	if _, err := w.uc.RemindReceive(context.Background(), "seller", id); err != nil {
		t.Fatalf("third: %v", err)
	}

	// 4 回目は 3 回まで
	w.uc.now = func() time.Time { return eligible.Add(100 * time.Hour) }
	if code, _ := remindCode(t, w, "seller", id); code != "REMINDER_LIMIT_REACHED" {
		t.Fatalf("limit: %q", code)
	}
	v, _, _ = w.uc.Get(context.Background(), "seller", id)
	if v.Reminder.CanSend || v.Reminder.BlockedReason != BlockedLimit || v.Reminder.AvailableAt != nil || v.Reminder.Count != 3 {
		t.Errorf("seller view limit: %+v", v.Reminder)
	}
}

func TestRemindReceivePermissionsAndState(t *testing.T) {
	w, id, base := shippedWorld(t)
	late := base.AddDate(0, 0, 30)
	w.uc.now = func() time.Time { return late }
	if _, err := w.uc.RemindReceive(context.Background(), "buyer", id); err != ErrForbidden {
		t.Errorf("buyer: %v", err)
	}
	if _, err := w.uc.RemindReceive(context.Background(), "other", id); err != ErrNotFound {
		t.Errorf("outsider: %v", err)
	}
	// 受け取り済みなら 409
	if _, _, err := w.uc.Receive(context.Background(), "buyer", id, ReviewInput{Rating: ptr("good")}); err != nil {
		t.Fatal(err)
	}
	if code, _ := remindCode(t, w, "seller", id); code != "INVALID_TRANSACTION_STATE" {
		t.Errorf("received: %q", code)
	}
	v, _, _ := w.uc.Get(context.Background(), "buyer", id)
	if v.Reminder.Pending {
		t.Error("pending after received")
	}
}

// 発送前も 409
func TestRemindReceiveBeforeShip(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	tx, _ := w.uc.Purchase(ctx, "buyer", w.itemID.String(), PurchaseInput{})
	if code, _ := remindCode(t, w, "seller", tx.ID.String()); code != "INVALID_TRANSACTION_STATE" {
		t.Errorf("purchased: %q", code)
	}
}

func mustUUID(s string) uuid.UUID { return uuid.MustParse(s) }
