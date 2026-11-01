package item

import (
	"context"
	"net/http"
	"testing"
)

// fakeWanted は探してますへの知らせの偽物（呼ばれた商品を覚える）。
type fakeWanted struct{ got []ListedItem }

func (f *fakeWanted) NotifyWantedMatches(_ context.Context, it ListedItem) (int, error) {
	f.got = append(f.got, it)
	return 1, nil
}

func TestNewListingNotifiesWantedAuthors(t *testing.T) {
	e := newTestEnv()
	w := &fakeWanted{}
	e.uc.UseWanted(w)
	h := NewHandler(e.uc)
	p1 := e.repo.addUploadedMedia(e.alice, MediaPhoto)

	status, body := call(t, h.Create, "POST", "uid-alice", listedBody(p1), nil)
	if status != http.StatusCreated || len(w.got) != 1 {
		t.Fatalf("create: %d, wanted calls %d", status, len(w.got))
	}
	it := w.got[0]
	if it.SellerID != e.alice || it.CategoryCode != "jacket" || *it.ColorCode != "black" || it.Price != 4800 ||
		*it.FitHeightMin != 165 || *it.FitHeightMax != 175 || it.GenderTarget != "mens" {
		t.Errorf("listed item = %+v", it)
	}
	id := map[string]string{"itemId": body["item"].(map[string]any)["id"].(string)}

	// 出品中のままの編集では知らせない。取り下げ → もう一度出品（standby → listed）では知らせる
	call(t, h.Update, "PATCH", "uid-alice", `{"price":4500}`, id)
	call(t, h.Update, "PATCH", "uid-alice", `{"status":"standby"}`, id)
	if len(w.got) != 1 {
		t.Fatalf("edits notified: %d calls", len(w.got))
	}
	if status, _ := call(t, h.Update, "PATCH", "uid-alice", `{"status":"listed"}`, id); status != http.StatusOK || len(w.got) != 2 {
		t.Errorf("relist: %d, wanted calls %d", status, len(w.got))
	}
	if w.got[1].Price != 4500 {
		t.Errorf("relisted price = %d", w.got[1].Price)
	}
}
