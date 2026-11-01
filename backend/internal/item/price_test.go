package item

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
)

func (f *fakeRepository) PriceDropRecipients(_ context.Context, _, _ uuid.UUID, limit int) ([]PriceDropRecipient, error) {
	f.dropLimit = limit
	return f.dropRecipients, nil
}

func (f *fakeRepository) PriceDropAudience(context.Context, uuid.UUID, uuid.UUID) (int, error) {
	return len(f.dropRecipients), nil
}

// fakeNotifier は NotifyMany を覚える。DB の重複よけ（同じ人・種類・dedupe_key は 1 件）もまねる。
type fakeNotifier struct {
	got  []notification.New // 実際に「入った」通知（1 人 1 件に開いたもの）
	seen map[string]bool
	sqls int // NotifyMany が呼ばれた回数（＝ SQL の回数）
}

func (n *fakeNotifier) NotifyMany(_ context.Context, b notification.Batch) (int, error) {
	n.sqls++
	if n.seen == nil {
		n.seen = map[string]bool{}
	}
	added := 0
	for _, r := range b.Recipients {
		k := r.UserID.String() + "|" + b.Type + "|" + b.DedupeKey
		if n.seen[k] {
			continue
		}
		n.seen[k] = true
		n.got = append(n.got, notification.New{UserID: r.UserID, Type: b.Type, Title: r.Title, Body: b.Body,
			LinkPath: b.LinkPath, Payload: b.Payload, DedupeKey: b.DedupeKey})
		added++
	}
	return added, nil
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
	h := NewHandler(e.uc)
	p1 := e.repo.addUploadedMedia(e.alice, MediaPhoto)
	_, body := call(t, h.Create, "POST", "uid-alice", listedBody(p1), nil)
	id := map[string]string{"itemId": body["item"].(map[string]any)["id"].(string)}
	saver, liker := uuid.New(), uuid.New()
	// 出品者本人が混ざっていても（SQL で除いているが）通知しない
	e.repo.dropRecipients = []PriceDropRecipient{{UserID: saver, Saved: true}, {UserID: liker}, {UserID: e.alice}}

	// 値上げ・同じ価格・タイトルだけの変更では通知しない
	call(t, h.Update, "PATCH", "uid-alice", `{"price":5200}`, id)
	call(t, h.Update, "PATCH", "uid-alice", `{"price":5200}`, id)
	call(t, h.Update, "PATCH", "uid-alice", `{"title":"黒のジャケット（美品）"}`, id)
	if len(n.got) != 0 || n.sqls != 0 {
		t.Fatalf("no drop but notified: %+v", n.got)
	}
	// 値下げ → 2 人に 1 件ずつ（1 回の SQL。出品者には送らない）
	if status, body := call(t, h.Update, "PATCH", "uid-alice", `{"price":4500}`, id); status != http.StatusOK {
		t.Fatalf("drop: %d %v", status, body)
	}
	if len(n.got) != 2 || n.sqls != 1 || e.repo.dropLimit != maxPriceDropRecipients {
		t.Fatalf("want 2 notifications in 1 batch, got %d batches %+v (limit %d)", n.sqls, n.got, e.repo.dropLimit)
	}
	s := n.got[0]
	if s.UserID != saver || s.Type != notification.TypePriceDrop || s.Title != "保存した商品が値下げされました" ||
		s.Body != "「黒のジャケット（美品）」が ¥5,200 → ¥4,500 になりました" ||
		s.DedupeKey != "price_drop:"+id["itemId"]+":4500" || s.LinkPath != "/items/"+id["itemId"] ||
		s.Payload["oldPrice"] != 5200 || s.Payload["newPrice"] != 4500 {
		t.Errorf("saver notification: %+v", s)
	}
	if n.got[1].UserID != liker || n.got[1].Title != "いいねした商品が値下げされました" {
		t.Errorf("liker notification: %+v", n.got[1])
	}
	// 戻して、また同じ価格に下げても、同じ人には 2 回届かない（商品＋新しい価格で重複よけ）
	call(t, h.Update, "PATCH", "uid-alice", `{"price":5200}`, id)
	call(t, h.Update, "PATCH", "uid-alice", `{"price":4500}`, id)
	if len(n.got) != 2 {
		t.Errorf("same new price notified twice: %+v", n.got)
	}
	// もっと下げたら、また届く
	call(t, h.Update, "PATCH", "uid-alice", `{"price":4000}`, id)
	if len(n.got) != 4 {
		t.Errorf("further drop: want 4, got %+v", n.got)
	}
	// 出品者本人の詳細には「値下げすると届く人」（3 人 → 「3人」）。ほかの人には出さない
	_, body = call(t, h.Get, "GET", "uid-alice", "", id)
	if l := body["item"].(map[string]any)["priceDropAudienceLabel"]; l != "3人" {
		t.Errorf("seller audience label: %v", l)
	}
	_, body = call(t, h.Get, "GET", "uid-bob", "", id)
	if l := body["item"].(map[string]any)["priceDropAudienceLabel"]; l != nil {
		t.Errorf("other sees audience: %v", l)
	}
	// スタンバイの商品の価格を下げても通知しない
	call(t, h.Update, "PATCH", "uid-alice", `{"status":"standby"}`, id)
	call(t, h.Update, "PATCH", "uid-alice", `{"price":3000}`, id)
	if len(n.got) != 4 {
		t.Errorf("standby drop notified: %+v", n.got)
	}
}

func TestShouldNotifyPriceDrop(t *testing.T) {
	p := func(v int) *int { return &v }
	cases := []struct {
		name               string
		oldStatus, newStat string
		old, new           *int
		want               bool
	}{
		{"drop", StatusListed, StatusListed, p(5000), p(4000), true},
		{"raise", StatusListed, StatusListed, p(4000), p(5000), false},
		{"same", StatusListed, StatusListed, p(4000), p(4000), false},
		{"standby", StatusStandby, StatusStandby, p(5000), p(4000), false},
		{"to standby", StatusListed, StatusStandby, p(5000), p(4000), false},
		{"listing now", StatusStandby, StatusListed, p(5000), p(4000), false},
		{"no old price", StatusListed, StatusListed, nil, p(4000), false},
	}
	for _, c := range cases {
		if got := shouldNotifyPriceDrop(c.oldStatus, c.newStat, c.old, c.new); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	if k := priceDropDedupeKey(id, 4500); k != "price_drop:11111111-1111-1111-1111-111111111111:4500" {
		t.Errorf("dedupe key: %s", k)
	}
}

func TestYen(t *testing.T) {
	for in, want := range map[int]string{300: "300", 9800: "9,800", 1234567: "1,234,567"} {
		if got := yen(in); got != want {
			t.Errorf("yen(%d) = %q", in, got)
		}
	}
}
