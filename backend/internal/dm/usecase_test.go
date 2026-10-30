package dm

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func fieldOf(err error) map[string]string {
	var verr *ValidationError
	if errors.As(err, &verr) {
		return verr.Fields
	}
	return nil
}

func TestStartPermissions(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	item := w.itemID.String()

	// 出品者は自分の商品で始められない（403）
	if _, _, _, err := w.uc.Start(ctx, "seller", item, StartInput{FirstMessage: ptr("こんにちは")}); !errors.Is(err, ErrSellerCannotStart) {
		t.Errorf("seller start: %v", err)
	}
	// 登録していない人
	if _, _, _, err := w.uc.Start(ctx, "nobody", item, StartInput{FirstMessage: ptr("a")}); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("not registered: %v", err)
	}
	// ない商品・形の違う ID
	if _, _, _, err := w.uc.Start(ctx, "buyer", uuid.NewString(), StartInput{FirstMessage: ptr("a")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing item: %v", err)
	}
	if _, _, _, err := w.uc.Start(ctx, "buyer", "abc", StartInput{FirstMessage: ptr("a")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad id: %v", err)
	}
	// スタンバイ・非表示・他人に売れた商品は 404（存在を見せない）
	for name, change := range map[string]func(*fakeItem){
		"standby":       func(it *fakeItem) { it.status = "standby" },
		"hidden":        func(it *fakeItem) { it.hidden = true },
		"sold to other": func(it *fakeItem) { it.status, it.soldTo = "sold", w.other },
	} {
		w2 := newWorld()
		change(w2.repo.items[w2.itemID])
		if _, _, _, err := w2.uc.Start(ctx, "buyer", w2.itemID.String(), StartInput{FirstMessage: ptr("a")}); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 自分が買った商品なら売り切れでも始められる
	w3 := newWorld()
	w3.repo.items[w3.itemID].status, w3.repo.items[w3.itemID].soldTo = "sold", w3.buyerID
	if _, _, created, err := w3.uc.Start(ctx, "buyer", w3.itemID.String(), StartInput{FirstMessage: ptr("届きました")}); err != nil || !created {
		t.Errorf("sold to me: %v %v", created, err)
	}
}

func TestStartIsIdempotent(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	th1, m1, created, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("  肩幅を教えてください \n")})
	if err != nil || !created {
		t.Fatalf("first start: %v %v", created, err)
	}
	if m1.Body != "肩幅を教えてください" {
		t.Errorf("body not trimmed: %q", m1.Body)
	}
	if th1.MyRole != RoleBuyer || th1.Partner.ID != w.sellerID || th1.UnreadCount != 0 ||
		th1.Item.ThumbnailURL == nil || th1.LastMessage == nil || !th1.LastMessage.Mine {
		t.Errorf("thread view: %+v", th1)
	}
	th2, _, created, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("もう一つ")})
	if err != nil || created || th2.ID != th1.ID {
		t.Fatalf("second start: %v %v %v", created, th2.ID, err)
	}
	if len(w.repo.threads) != 1 || len(w.repo.messages) != 2 {
		t.Errorf("threads=%d messages=%d", len(w.repo.threads), len(w.repo.messages))
	}
	// 商品が非表示になっても、すでにあるスレッドには送れる
	w.repo.items[w.itemID].hidden = true
	if _, _, created, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("まだ見られますか")}); err != nil || created {
		t.Errorf("existing thread on hidden item: %v %v", created, err)
	}
}

func TestBodyValidation(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	for name, in := range map[string]*string{
		"missing": nil, "empty": ptr(""), "spaces": ptr("  \n\t "), "too long": ptr(strings.Repeat("あ", 1001)),
	} {
		_, _, _, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: in})
		if fieldOf(err)["firstMessage"] == "" {
			t.Errorf("start %s: %v", name, err)
		}
	}
	if len(w.repo.threads) != 0 {
		t.Errorf("thread created on invalid input")
	}
	// ちょうど 1000 文字は通る
	th, _, _, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr(strings.Repeat("あ", 1000))})
	if err != nil {
		t.Fatalf("1000 chars: %v", err)
	}
	if _, err := w.uc.Send(ctx, "seller", th.ID.String(), SendInput{Body: ptr("   ")}); fieldOf(err)["body"] != "required" {
		t.Errorf("send blank: %v", err)
	}
	if _, err := w.uc.Send(ctx, "seller", th.ID.String(), SendInput{Body: ptr(strings.Repeat("a", 1001))}); fieldOf(err)["body"] != "too_long" {
		t.Errorf("send long: %v", err)
	}
}

func TestOutsiderGets404(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	th, _, _, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("こんにちは")})
	if err != nil {
		t.Fatal(err)
	}
	id := th.ID.String()
	if _, err := w.uc.Get(ctx, "other", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := w.uc.Messages(ctx, "other", id, MessageQuery{Limit: 30}); !errors.Is(err, ErrNotFound) {
		t.Errorf("messages: %v", err)
	}
	if _, err := w.uc.Send(ctx, "other", id, SendInput{Body: ptr("割り込み")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("send: %v", err)
	}
	if err := w.uc.MarkRead(ctx, "other", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("read: %v", err)
	}
	if res, err := w.uc.List(ctx, "other", ListParams{Limit: 20}); err != nil || len(res.Items) != 0 {
		t.Errorf("other list: %v %v", res, err)
	}
}

func TestUnreadCountsAndNotifications(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	th, _, _, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("1")})
	if err != nil {
		t.Fatal(err)
	}
	id := th.ID.String()
	for _, b := range []string{"2", "3"} {
		if _, err := w.uc.Send(ctx, "buyer", id, SendInput{Body: ptr(b)}); err != nil {
			t.Fatal(err)
		}
	}
	// 3 通送っても、出品者がまだ読んでいないので通知は 1 件だけ
	if len(w.notes.sent) != 1 || w.notes.sent[0].UserID != w.sellerID || w.notes.sent[0].LinkPath != "/dm/"+id {
		t.Fatalf("notifications: %+v", w.notes.sent)
	}
	unread := func(uid string) int {
		res, err := w.uc.List(ctx, uid, ListParams{Limit: 20})
		if err != nil || len(res.Items) != 1 {
			t.Fatalf("list %s: %v %v", uid, res, err)
		}
		return res.Items[0].UnreadCount
	}
	if n := unread("seller"); n != 3 {
		t.Errorf("seller unread = %d, want 3", n)
	}
	if n := unread("buyer"); n != 0 {
		t.Errorf("buyer unread = %d, want 0", n)
	}
	// 出品者のスレッド一覧では、相手は買い手
	res, _ := w.uc.List(ctx, "seller", ListParams{Limit: 20})
	if res.Items[0].MyRole != RoleSeller || res.Items[0].Partner.ID != w.buyerID || res.Items[0].LastMessage.Mine {
		t.Errorf("seller view: %+v", res.Items[0])
	}

	if err := w.uc.MarkRead(ctx, "seller", id); err != nil {
		t.Fatal(err)
	}
	if n := unread("seller"); n != 0 {
		t.Errorf("after read: %d", n)
	}
	// DM の通知と「本人にも聞く」の通知の 2 種類を既読にする（008）
	if len(w.notes.readLink) != 2 || !strings.Contains(w.notes.readLink[0], "/dm/"+id) {
		t.Errorf("notification not marked read: %v", w.notes.readLink)
	}
	// 読んだあとの次のメッセージで、また 1 件通知が入る
	if _, err := w.uc.Send(ctx, "buyer", id, SendInput{Body: ptr("4")}); err != nil {
		t.Fatal(err)
	}
	if len(w.notes.sent) != 2 {
		t.Errorf("after read, notifications = %d, want 2", len(w.notes.sent))
	}
	// 出品者の返信は買い手に通知。返信すると出品者は既読になる
	if _, err := w.uc.Send(ctx, "seller", id, SendInput{Body: ptr("返信")}); err != nil {
		t.Fatal(err)
	}
	if last := w.notes.sent[len(w.notes.sent)-1]; last.UserID != w.buyerID {
		t.Errorf("reply notified %v", last.UserID)
	}
	if unread("seller") != 0 || unread("buyer") != 1 {
		t.Errorf("after reply: seller=%d buyer=%d", unread("seller"), unread("buyer"))
	}
	// itemId で絞り込み
	other := uuid.New()
	if res, _ := w.uc.List(ctx, "seller", ListParams{Limit: 20, ItemID: &other}); len(res.Items) != 0 {
		t.Errorf("filter by other item: %d", len(res.Items))
	}
	if res, _ := w.uc.List(ctx, "seller", ListParams{Limit: 20, ItemID: &w.itemID}); len(res.Items) != 1 {
		t.Errorf("filter by item: %d", len(res.Items))
	}
}

func TestMessagesPaging(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	th, _, _, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("m1")})
	if err != nil {
		t.Fatal(err)
	}
	id := th.ID.String()
	for i := 2; i <= 5; i++ {
		if _, err := w.uc.Send(ctx, "seller", id, SendInput{Body: ptr("m" + string(rune('0'+i)))}); err != nil {
			t.Fatal(err)
		}
	}
	bodies := func(p MessagePage) string {
		var s []string
		for _, m := range p.Items {
			s = append(s, m.Body)
		}
		return strings.Join(s, ",")
	}
	// 最新の 2 件を古い順で。続きの目印はいちばん古いもの
	p, err := w.uc.Messages(ctx, "buyer", id, MessageQuery{Limit: 2})
	if err != nil || bodies(p) != "m4,m5" || p.NextCursor == nil || *p.NextCursor != p.Items[0].ID.String() {
		t.Fatalf("latest: %q %v %v", bodies(p), p.NextCursor, err)
	}
	before, _ := uuid.Parse(*p.NextCursor)
	p2, err := w.uc.Messages(ctx, "buyer", id, MessageQuery{Before: &before, Limit: 10})
	if err != nil || bodies(p2) != "m1,m2,m3" || p2.NextCursor != nil {
		t.Errorf("before: %q %v %v", bodies(p2), p2.NextCursor, err)
	}
	// after（ポーリング）：m2 より新しいものを古い順で
	after := p2.Items[1].ID
	p3, err := w.uc.Messages(ctx, "buyer", id, MessageQuery{After: &after, Limit: 2})
	if err != nil || bodies(p3) != "m3,m4" || p3.NextCursor == nil || *p3.NextCursor != p3.Items[1].ID.String() {
		t.Errorf("after: %q %v %v", bodies(p3), p3.NextCursor, err)
	}
	last := p.Items[1].ID
	p4, err := w.uc.Messages(ctx, "buyer", id, MessageQuery{After: &last, Limit: 30})
	if err != nil || len(p4.Items) != 0 || p4.Items == nil || p4.NextCursor != nil {
		t.Errorf("after newest: %+v %v", p4, err)
	}
	// ほかのスレッドのメッセージ ID は 400
	stranger := uuid.New()
	if _, err := w.uc.Messages(ctx, "buyer", id, MessageQuery{After: &stranger, Limit: 30}); fieldOf(err)["after"] != "invalid" {
		t.Errorf("unknown cursor: %v", err)
	}
}
