package dm

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
)

// ---- 偽物の repository に AI の分を足す（aiRepository） ----

func (f *fakeRepository) ItemFacts(_ context.Context, itemID uuid.UUID) (ItemFacts, error) {
	it, ok := f.items[itemID]
	if !ok {
		return ItemFacts{}, ErrNotFound
	}
	return ItemFacts{Title: it.title, Status: it.status, PriceNegotiation: "ok"}, nil
}

func (f *fakeRepository) CreateAIMessage(_ context.Context, threadID, sellerID uuid.UUID, body string) (Message, error) {
	f.clock = f.clock.Add(time.Second)
	m := Message{ID: uuid.New(), SenderID: sellerID, Body: body, CreatedAt: f.clock, SenderKind: SenderAI}
	f.messages = append(f.messages, fakeMessage{threadID: threadID, msg: m})
	f.threads[threadID].lastMessageAt = f.clock // 既読の時刻は進めない
	return m, nil
}

func (f *fakeRepository) GetMessage(_ context.Context, threadID, messageID uuid.UUID) (Message, error) {
	for _, m := range f.messages {
		if m.threadID == threadID && m.msg.ID == messageID {
			return m.msg, nil
		}
	}
	return Message{}, ErrNotFound
}

func (f *fakeRepository) EscalateMessage(_ context.Context, threadID, messageID uuid.UUID) (Message, error) {
	for i, m := range f.messages {
		if m.threadID == threadID && m.msg.ID == messageID && m.msg.SenderKind == SenderAI {
			if m.msg.EscalatedAt == nil {
				at := f.clock
				f.messages[i].msg.EscalatedAt = &at
			}
			return f.messages[i].msg, nil
		}
	}
	return Message{}, ErrNotFound
}

// fakeAnswerer は AI の偽物。「肩幅」の質問にだけ答える。
type fakeAnswerer struct {
	got []AutoQuestion
	err error
}

func (a *fakeAnswerer) Answer(_ context.Context, q AutoQuestion) (AutoAnswer, error) {
	a.got = append(a.got, q)
	if a.err != nil {
		return AutoAnswer{}, a.err
	}
	if strings.Contains(q.Question, "肩幅") {
		return AutoAnswer{Answer: true, Body: "説明文によると、肩幅は48cmです。"}, nil
	}
	return AutoAnswer{}, nil
}

func newAIWorld() (*world, *fakeAnswerer) {
	w := newWorld()
	a := &fakeAnswerer{}
	w.uc.UseAutoAnswer(a)
	w.uc.runAsync = func(f func()) { f() } // テストではその場で
	return w, a
}

func TestAutoAnswerPostsAIMessageForBuyerOnly(t *testing.T) {
	ctx := context.Background()
	w, a := newAIWorld()
	th, _, _, err := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("肩幅は何cmですか？")})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := w.uc.Messages(ctx, "buyer", th.ID.String(), MessageQuery{Limit: 50})
	if len(page.Items) != 2 || page.Items[1].SenderKind != SenderAI || page.Items[1].SenderID != w.sellerID ||
		page.Items[1].Body != "説明文によると、肩幅は48cmです。" || page.Items[0].SenderKind != SenderUser {
		t.Fatalf("messages: %+v", page.Items)
	}
	if len(a.got) != 1 || a.got[0].BuyerID != w.buyerID || a.got[0].Item.Title != "黒のジャケット" {
		t.Errorf("question: %+v", a.got)
	}

	// 答えられない質問には何も入れない
	w.uc.Send(ctx, "buyer", th.ID.String(), SendInput{Body: ptr("いつ発送できますか？")})
	page, _ = w.uc.Messages(ctx, "buyer", th.ID.String(), MessageQuery{Limit: 50})
	if len(page.Items) != 3 {
		t.Errorf("not answerable should add nothing: %+v", page.Items)
	}

	// 出品者のメッセージには AI は答えない
	w.uc.Send(ctx, "seller", th.ID.String(), SendInput{Body: ptr("肩幅は48cmです")})
	if len(a.got) != 2 {
		t.Errorf("seller message went to AI: %d", len(a.got))
	}

	// AI が失敗しても送信は成功する
	a.err = errors.New("gemini down")
	if _, err := w.uc.Send(ctx, "buyer", th.ID.String(), SendInput{Body: ptr("肩幅は？")}); err != nil {
		t.Errorf("send with AI failure: %v", err)
	}
}

func TestAIMessagesAreNotUnreadForSellerAndDoNotNotify(t *testing.T) {
	ctx := context.Background()
	w, _ := newAIWorld()
	th, _, _, _ := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("肩幅は何cmですか？")})
	// 出品者の未読は買い手の 1 件だけ（AI の回答は数えない）。通知も買い手のメッセージの 1 件だけ
	got, _ := w.uc.Get(ctx, "seller", th.ID.String())
	if got.UnreadCount != 1 {
		t.Errorf("seller unread = %d, want 1", got.UnreadCount)
	}
	if len(w.notes.sent) != 1 || w.notes.sent[0].Type != notification.TypeDMMessage || w.notes.sent[0].UserID != w.sellerID {
		t.Errorf("notifications: %+v", w.notes.sent)
	}
	// 出品者から見て、最後のメッセージ（AI）は「自分の」ではない
	if got.LastMessage == nil || got.LastMessage.Mine {
		t.Errorf("last message: %+v", got.LastMessage)
	}
	// 買い手には AI の回答が未読として見える
	if b, _ := w.uc.Get(ctx, "buyer", th.ID.String()); b.UnreadCount != 1 {
		t.Errorf("buyer unread = %d, want 1", b.UnreadCount)
	}
}

func TestEscalatePermissionsAndNotification(t *testing.T) {
	ctx := context.Background()
	w, _ := newAIWorld()
	th, first, _, _ := w.uc.Start(ctx, "buyer", w.itemID.String(), StartInput{FirstMessage: ptr("肩幅は何cmですか？")})
	page, _ := w.uc.Messages(ctx, "buyer", th.ID.String(), MessageQuery{Limit: 50})
	aiMsg := page.Items[1]
	tid := th.ID.String()

	if _, err := w.uc.Escalate(ctx, "seller", tid, aiMsg.ID.String()); !errors.Is(err, ErrOnlyBuyerCanEscalate) {
		t.Errorf("seller: %v", err)
	}
	if _, err := w.uc.Escalate(ctx, "other", tid, aiMsg.ID.String()); !errors.Is(err, ErrNotFound) {
		t.Errorf("other: %v", err)
	}
	// 本人のメッセージ・ない ID は 404
	if _, err := w.uc.Escalate(ctx, "buyer", tid, first.ID.String()); !errors.Is(err, ErrNotFound) {
		t.Errorf("user message: %v", err)
	}
	if _, err := w.uc.Escalate(ctx, "buyer", tid, "abc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad id: %v", err)
	}

	before := len(w.notes.sent)
	m, err := w.uc.Escalate(ctx, "buyer", tid, aiMsg.ID.String())
	if err != nil || m.EscalatedAt == nil {
		t.Fatalf("escalate: %+v %v", m, err)
	}
	// 2 回押しても通知は 1 件
	w.uc.Escalate(ctx, "buyer", tid, aiMsg.ID.String())
	if len(w.notes.sent) != before+1 {
		t.Fatalf("notifications: %+v", w.notes.sent[before:])
	}
	n := w.notes.sent[before]
	if n.UserID != w.sellerID || n.Type != notification.TypeDMEscalation || n.LinkPath != LinkPath(th.ID) ||
		n.DedupeKey != "dm_escalation:"+aiMsg.ID.String() {
		t.Errorf("escalation notification: %+v", n)
	}

	// 出品者がスレッドを開くと、本人にも聞く通知も既読になる
	w.uc.MarkRead(ctx, "seller", tid)
	if !strings.Contains(strings.Join(w.notes.readLink, ","), w.sellerID.String()+" dm_escalation") {
		t.Errorf("readLink: %v", w.notes.readLink)
	}
}
