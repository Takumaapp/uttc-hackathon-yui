package item

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
)

func (f *fakeRepository) PriceDropRecipients(context.Context, uuid.UUID, uuid.UUID) ([]PriceDropRecipient, error) {
	return f.dropRecipients, nil
}

type fakeNotifier struct{ got []notification.New }

func (n *fakeNotifier) Notify(_ context.Context, x notification.New) error {
	n.got = append(n.got, x)
	return nil
}

func TestPriceNegotiationValidation(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	p1 := e.repo.addUploadedMedia(e.alice, MediaPhoto)
	_, body := call(t, h.Create, "POST", "uid-alice", listedBody(p1), nil)
	item := body["item"].(map[string]any)
	if item["priceNegotiation"] != "ok" || item["priceNegotiationMin"] != nil {
		t.Fatalf("default negotiation: %v", item)
	}
	id := map[string]string{"itemId": item["id"].(string)}

	cases := []struct {
		body, field, want string
	}{
		{`{"priceNegotiation":"maybe"}`, "priceNegotiation", "invalid"},
		{`{"priceNegotiation":"none","priceNegotiationMin":3000}`, "priceNegotiationMin", "not_allowed"},
		{`{"priceNegotiation":"ok","priceNegotiationMin":100}`, "priceNegotiationMin", "out_of_range"},
		{`{"priceNegotiation":"ok","priceNegotiationMin":5000}`, "priceNegotiationMin", "above_price"}, // 価格は 4800
	}
	for _, c := range cases {
		status, body := call(t, h.Update, "PATCH", "uid-alice", c.body, id)
		if _, fields := errorOf(t, body); status != http.StatusBadRequest || fields[c.field] != c.want {
			t.Errorf("%s: %d %v", c.body, status, body)
		}
	}

	// 「4,000 円まで」：本人には下限が見え、ほかの人には見えない
	status, body := call(t, h.Update, "PATCH", "uid-alice", `{"priceNegotiation":"ok","priceNegotiationMin":4000}`, id)
	if status != http.StatusOK || body["item"].(map[string]any)["priceNegotiationMin"] != float64(4000) {
		t.Fatalf("set min: %d %v", status, body)
	}
	_, body = call(t, h.Get, "GET", "uid-bob", "", id)
	if body["item"].(map[string]any)["priceNegotiationMin"] != nil || body["item"].(map[string]any)["priceNegotiation"] != "ok" {
		t.Errorf("other sees min: %v", body)
	}
	// 受け付けない（下限は一緒に消える）
	status, body = call(t, h.Update, "PATCH", "uid-alice", `{"priceNegotiation":"none"}`, id)
	if it := body["item"].(map[string]any); status != http.StatusOK || it["priceNegotiation"] != "none" || it["priceNegotiationMin"] != nil {
		t.Errorf("none: %d %v", status, body)
	}
}

func TestPriceDropNotifiesLikersAndSavers(t *testing.T) {
	e := newTestEnv()
	n := &fakeNotifier{}
	e.uc.UseNotifier(n)
	e.uc.now = func() time.Time { return time.Date(2026, 10, 30, 20, 0, 0, 0, time.UTC) } // 日本時間 10/31
	h := NewHandler(e.uc)
	p1 := e.repo.addUploadedMedia(e.alice, MediaPhoto)
	_, body := call(t, h.Create, "POST", "uid-alice", listedBody(p1), nil)
	id := map[string]string{"itemId": body["item"].(map[string]any)["id"].(string)}
	saver, liker := uuid.New(), uuid.New()
	e.repo.dropRecipients = []PriceDropRecipient{{UserID: saver, Saved: true}, {UserID: liker}}

	// 値上げ・タイトルだけの変更では通知しない
	call(t, h.Update, "PATCH", "uid-alice", `{"price":5200}`, id)
	call(t, h.Update, "PATCH", "uid-alice", `{"title":"黒のジャケット（美品）"}`, id)
	if len(n.got) != 0 {
		t.Fatalf("no drop but notified: %+v", n.got)
	}
	// 値下げ → 2 人に 1 件ずつ
	if status, body := call(t, h.Update, "PATCH", "uid-alice", `{"price":4500}`, id); status != http.StatusOK {
		t.Fatalf("drop: %d %v", status, body)
	}
	if len(n.got) != 2 {
		t.Fatalf("want 2 notifications, got %+v", n.got)
	}
	s := n.got[0]
	if s.UserID != saver || s.Type != notification.TypePriceDrop || s.Title != "保存した商品が値下げされました" ||
		s.Body != "「黒のジャケット（美品）」が ¥5,200 → ¥4,500 になりました" ||
		s.DedupeKey != "price_drop:"+id["itemId"]+":2026-10-31" || s.LinkPath != "/items/"+id["itemId"] {
		t.Errorf("saver notification: %+v", s)
	}
	if n.got[1].UserID != liker || n.got[1].Title != "いいねした商品が値下げされました" {
		t.Errorf("liker notification: %+v", n.got[1])
	}
	// スタンバイの商品の価格を下げても通知しない
	call(t, h.Update, "PATCH", "uid-alice", `{"status":"standby"}`, id)
	call(t, h.Update, "PATCH", "uid-alice", `{"price":4000}`, id)
	if len(n.got) != 2 {
		t.Errorf("standby drop notified: %+v", n.got)
	}
}

func TestYen(t *testing.T) {
	for in, want := range map[int]string{300: "300", 9800: "9,800", 1234567: "1,234,567"} {
		if got := yen(in); got != want {
			t.Errorf("yen(%d) = %q", in, got)
		}
	}
}
