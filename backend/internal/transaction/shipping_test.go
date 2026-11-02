package transaction

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/shipping"
)

func purchase(t *testing.T, w *world) uuid.UUID {
	t.Helper()
	tx, err := w.uc.Purchase(context.Background(), "buyer", w.itemID.String(), PurchaseInput{})
	if err != nil {
		t.Fatal(err)
	}
	return tx.ID
}

// 発送と同時に運送会社・追跡番号を入れる。通知に運送会社が入り、双方に見える。
func TestShipWithTracking(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	id := purchase(t, w)

	st, err := w.uc.Ship(ctx, "seller", id.String(), ShipInput{Carrier: ptr("yamato"), TrackingNumber: ptr("１２３４-5678-9012")})
	if err != nil {
		t.Fatal(err)
	}
	sh := st.Shipping
	if sh.Carrier == nil || *sh.Carrier != "yamato" || *sh.TrackingNumber != "1234-5678-9012" || *sh.CarrierName != "ヤマト運輸" {
		t.Fatalf("shipping: %+v", sh)
	}
	if sh.TrackingURL == nil || sh.TrackingPrefilled {
		t.Errorf("yamato should link to the page without a prefilled number: %+v", sh)
	}
	last := w.notes.sent[len(w.notes.sent)-1]
	if last.UserID != w.buyerID || !strings.Contains(last.Body, "ヤマト運輸") || last.Payload["carrierName"] != "ヤマト運輸" {
		t.Errorf("notification should mention the carrier: %+v", last)
	}
	// 買い手にも見える
	bt, _, err := w.uc.Get(ctx, "buyer", id.String())
	if err != nil || bt.Shipping.TrackingNumber == nil || *bt.Shipping.TrackingNumber != "1234-5678-9012" {
		t.Fatalf("buyer view: %+v %v", bt.Shipping, err)
	}
}

func TestShipWithoutTrackingThenSet(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	id := purchase(t, w)

	// 発送の前は入れられない
	_, err := w.uc.SetTracking(ctx, "seller", id.String(), TrackingInput{Carrier: ptr("sagawa"), TrackingNumber: ptr("123456789012")})
	if conflictCode(err) != "INVALID_TRANSACTION_STATE" {
		t.Fatalf("before ship: %v", err)
	}
	st, err := w.uc.Ship(ctx, "seller", id.String(), ShipInput{})
	if err != nil || st.Shipping.Carrier != nil {
		t.Fatalf("ship: %+v %v", st, err)
	}
	n := len(w.notes.sent)
	st, err = w.uc.SetTracking(ctx, "seller", id.String(), TrackingInput{Carrier: ptr("sagawa"), TrackingNumber: ptr("123456789012")})
	if err != nil || st.Shipping.TrackingURL == nil || !st.Shipping.TrackingPrefilled {
		t.Fatalf("set: %+v %v", st.Shipping, err)
	}
	if len(w.notes.sent) != n+1 || w.notes.sent[n].UserID != w.buyerID {
		t.Errorf("buyer should be notified once: %d", len(w.notes.sent)-n)
	}
	// 直せる（その他はリンクなし）
	st, err = w.uc.SetTracking(ctx, "seller", id.String(), TrackingInput{Carrier: ptr("other"), TrackingNumber: ptr("98765432")})
	if err != nil || *st.Shipping.Carrier != "other" || st.Shipping.TrackingURL != nil {
		t.Fatalf("edit: %+v %v", st.Shipping, err)
	}
}

// 追跡番号を設定・変更できるのは、その取引の出品者だけ。
func TestTrackingPermissions(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	id := purchase(t, w)
	if _, err := w.uc.Ship(ctx, "seller", id.String(), ShipInput{Carrier: ptr("yamato"), TrackingNumber: ptr("123456789012")}); err != nil {
		t.Fatal(err)
	}
	in := TrackingInput{Carrier: ptr("sagawa"), TrackingNumber: ptr("999999999999")}
	if _, err := w.uc.SetTracking(ctx, "buyer", id.String(), in); !errors.Is(err, ErrForbidden) {
		t.Errorf("buyer: %v", err)
	}
	if _, err := w.uc.SetTracking(ctx, "other", id.String(), in); !errors.Is(err, ErrNotFound) {
		t.Errorf("other: %v", err)
	}
	// 他人は取引そのものを見られない（追跡番号も）
	if _, _, err := w.uc.Get(ctx, "other", id.String()); !errors.Is(err, ErrNotFound) {
		t.Errorf("other get: %v", err)
	}
	// 発送のときに他人・買い手が追跡番号つきで発送することもできない
	if _, err := w.uc.Ship(ctx, "buyer", id.String(), ShipInput{Carrier: ptr("yamato"), TrackingNumber: ptr("123456789012")}); !errors.Is(err, ErrForbidden) {
		t.Errorf("buyer ship: %v", err)
	}
	st, _, _ := w.uc.Get(ctx, "seller", id.String())
	if *st.Shipping.Carrier != "yamato" {
		t.Error("tracking must be unchanged")
	}
}

func TestTrackingValidation(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	id := purchase(t, w)
	_, _ = w.uc.Ship(ctx, "seller", id.String(), ShipInput{})
	tests := []struct {
		name string
		in   TrackingInput
		want string
	}{
		{"no carrier", TrackingInput{TrackingNumber: ptr("123456789012")}, "carrier"},
		{"bad carrier", TrackingInput{Carrier: ptr("fedex"), TrackingNumber: ptr("123456789012")}, "carrier"},
		{"no number", TrackingInput{Carrier: ptr("yamato")}, "trackingNumber"},
		{"letters", TrackingInput{Carrier: ptr("yamato"), TrackingNumber: ptr("abcd1234efgh")}, "trackingNumber"},
		{"too short", TrackingInput{Carrier: ptr("yamato"), TrackingNumber: ptr("1234")}, "trackingNumber"},
	}
	for _, tt := range tests {
		_, err := w.uc.SetTracking(ctx, "seller", id.String(), tt.in)
		var v *ValidationError
		if !errors.As(err, &v) || v.Fields[tt.want] == "" {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
	// 発送のときは片方だけも 400
	w2 := newWorld()
	id2 := purchase(t, w2)
	_, err := w2.uc.Ship(ctx, "seller", id2.String(), ShipInput{Carrier: ptr("yamato")})
	var v *ValidationError
	if !errors.As(err, &v) || v.Fields["trackingNumber"] != "required" {
		t.Errorf("carrier only: %v", err)
	}
	if st, _, _ := w2.uc.Get(ctx, "seller", id2.String()); st.Status != StatusPurchased {
		t.Error("a rejected ship must not change the status")
	}
}

// 都道府県から到着の目安と、日付の範囲が決まる。未設定なら一般的な目安と設定のすすめ。
func TestShippingETAAndTimeline(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	w.repo.prefs[w.sellerID], w.repo.prefs[w.buyerID] = "東京都", "沖縄県"
	id := purchase(t, w)

	base := time.Now()
	w.uc.now = func() time.Time { return base }
	pre, _, _ := w.uc.Get(ctx, "buyer", id.String())
	if pre.Shipping.ETA.EarliestAt != nil || pre.Shipping.Timeline[0].State != shipping.StepUpcoming {
		t.Errorf("before ship: %+v", pre.Shipping)
	}
	st, _ := w.uc.Ship(ctx, "seller", id.String(), ShipInput{})
	eta := st.Shipping.ETA
	if eta.Basis != "prefecture" || eta.MinDays != 3 || eta.MaxDays != 4 || eta.EarliestAt == nil || eta.MyPrefectureMissing {
		t.Errorf("eta: %+v", eta)
	}
	if st.Shipping.Timeline[0].State != shipping.StepDone || st.Shipping.Timeline[1].State != shipping.StepCurrent {
		t.Errorf("timeline: %+v", st.Shipping.Timeline)
	}
	// 時間が経っても、実際に受け取られるまで「お届け予定」は done にならない
	w.uc.now = func() time.Time { return base.AddDate(0, 0, 30) }
	late, _, _ := w.uc.Get(ctx, "buyer", id.String())
	if late.Shipping.Timeline[3].State != shipping.StepCurrent {
		t.Errorf("late: %+v", late.Shipping.Timeline)
	}
	// 受け取ったら全部 done
	w.uc.now = func() time.Time { return base }
	got, _, err := w.uc.Receive(ctx, "buyer", id.String(), ReviewInput{Rating: ptr("good")})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range got.Shipping.Timeline {
		if s.State != shipping.StepDone {
			t.Errorf("received: %+v", got.Shipping.Timeline)
		}
	}

	// 買い手が未設定：一般的な目安。買い手には設定のすすめ、出品者には出ない
	w2 := newWorld()
	w2.repo.prefs[w2.sellerID] = "東京都"
	id2 := purchase(t, w2)
	_, _ = w2.uc.Ship(context.Background(), "seller", id2.String(), ShipInput{})
	bv, _, _ := w2.uc.Get(context.Background(), "buyer", id2.String())
	sv, _, _ := w2.uc.Get(context.Background(), "seller", id2.String())
	if bv.Shipping.ETA.Basis != "generic" || bv.Shipping.ETA.MinDays != 2 || bv.Shipping.ETA.MaxDays != 4 || !bv.Shipping.ETA.MyPrefectureMissing {
		t.Errorf("buyer generic: %+v", bv.Shipping.ETA)
	}
	if sv.Shipping.ETA.MyPrefectureMissing {
		t.Errorf("seller has a prefecture: %+v", sv.Shipping.ETA)
	}
}
