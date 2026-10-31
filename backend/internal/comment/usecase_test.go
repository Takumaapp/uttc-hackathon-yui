package comment

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/notification"
)

type env struct {
	uc                    *Usecase
	repo                  *fakeRepository
	notify                *fakeNotifier
	demand                *fakeDemand
	ai                    *fakeAI
	seller, buyer, other  uuid.UUID
	itemID, noNegotiation uuid.UUID
}

// newEnv は出品者（"seller"）・買い手（"buyer"）・ほかの人（"other"）と、値下げ交渉を受け付ける商品・受け付けない商品を作る。
func newEnv() *env {
	e := &env{repo: newFakeRepository(), notify: &fakeNotifier{}, demand: &fakeDemand{}, ai: &fakeAI{},
		seller: uuid.New(), buyer: uuid.New(), other: uuid.New(), itemID: uuid.New(), noNegotiation: uuid.New()}
	e.repo.names[e.seller], e.repo.names[e.buyer], e.repo.names[e.other] = "たくま", "ゆか", "れん"
	color := "black"
	for id, neg := range map[uuid.UUID]string{e.itemID: "ok", e.noNegotiation: "none"} {
		p := 9800
		e.repo.items[id] = ItemRecord{ID: id, SellerID: e.seller, Status: "listed", CategoryCode: "jacket", ColorCode: &color,
			Facts: ItemFacts{Title: "黒のレザージャケット", Description: "肩幅48cm", Price: &p, PriceNegotiation: neg, GenderTarget: "mens"}}
	}
	users := fakeUsers{"seller": e.seller, "buyer": e.buyer, "other": e.other}
	e.uc = NewUsecase(e.repo, users, e.notify)
	e.uc.UseAI(e.ai)
	e.uc.UseDemand(e.demand)
	return e
}

func strp(s string) *string { return &s }

func (e *env) post(uid string, itemID uuid.UUID, body string, parent *uuid.UUID) (PostResult, error) {
	in := PostInput{Body: &body}
	if parent != nil {
		in.ParentID = strp(parent.String())
	}
	return e.uc.Post(context.Background(), uid, itemID.String(), in)
}

func TestPostQuestionWithAIAnswer(t *testing.T) {
	e := newEnv()
	jobID := uuid.New()
	e.ai.review = AIReview{Answer: "説明文によると、肩幅は48cmです。", JobID: &jobID}
	res, err := e.uc.Post(context.Background(), "buyer", e.itemID.String(), PostInput{Body: strp("  肩幅は何cmですか？ "), Source: strp("feed")})
	if err != nil {
		t.Fatal(err)
	}
	if *res.Comment.Body != "肩幅は何cmですか？" || res.Comment.AuthorKind != KindBuyer || res.Comment.Author.DisplayName != "ゆか" ||
		!res.Comment.Mine || !res.Comment.CanDelete {
		t.Errorf("comment: %+v", res.Comment)
	}
	if res.AIAnswer == nil || res.AIAnswer.AuthorKind != KindAI || res.AIAnswer.Author != nil || res.AIAnswer.CanDelete ||
		len(res.Comment.Replies) != 1 {
		t.Fatalf("ai answer: %+v", res.AIAnswer)
	}
	// AI の回答は質問への返信として ai_job と結び付いて入る
	ai := e.repo.comments[1]
	if ai.AuthorKind != authorAI || ai.AuthorID != nil || *ai.ParentID != res.Comment.ID {
		t.Errorf("stored ai: %+v", ai)
	}
	if len(e.ai.calls) != 1 || !e.ai.calls[0].WantAnswer || e.ai.calls[0].IsSeller {
		t.Errorf("ai calls: %+v", e.ai.calls)
	}
	// 出品者に通知は 1 件だけ（AI の回答では通知しない）
	if len(e.notify.sent) != 1 || e.notify.sent[0].UserID != e.seller || e.notify.sent[0].Type != notification.TypeItemComment ||
		e.notify.sent[0].DedupeKey != "item_comment:"+res.Comment.ID.String() || e.notify.sent[0].LinkPath != "/items/"+e.itemID.String() {
		t.Errorf("notify: %+v", e.notify.sent)
	}
	// 需要ログ：comment（フィードからでもそのまま）
	if len(e.demand.events) != 1 || e.demand.events[0].Type != demand.EventComment || e.demand.events[0].Source != "feed" ||
		e.demand.events[0].CategoryCode != "jacket" {
		t.Errorf("demand: %+v", e.demand.events)
	}
}

func TestPostQuestionNotAnswerableOrAIDown(t *testing.T) {
	for name, ai := range map[string]*fakeAI{
		"not answerable": {review: AIReview{}},
		"ai failed":      {err: errors.New("503")},
	} {
		e := newEnv()
		e.uc.UseAI(ai)
		res, err := e.post("buyer", e.itemID, "着丈は何cmですか？", nil)
		if err != nil || res.AIAnswer != nil || len(e.repo.comments) != 1 {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
	// AI なしの設定でもルールだけで投稿できる
	e := newEnv()
	e.uc.UseAI(nil)
	if _, err := e.post("buyer", e.itemID, "着丈は？", nil); err != nil {
		t.Error(err)
	}
}

func TestPostRejectedByRules(t *testing.T) {
	cases := []struct {
		item   func(e *env) uuid.UUID
		body   string
		reason string
	}{
		{func(e *env) uuid.UUID { return e.itemID }, "090-1234-5678 に連絡ください", ReasonContact},
		{func(e *env) uuid.UUID { return e.itemID }, "LINE ID 教えてください", ReasonContact},
		{func(e *env) uuid.UUID { return e.itemID }, "直接取引できますか", ReasonContact},
		{func(e *env) uuid.UUID { return e.noNegotiation }, "値下げできますか？", ReasonDiscountNG},
		{func(e *env) uuid.UUID { return e.itemID }, "8000円になりませんか", ReasonAskPrivately},
		{func(e *env) uuid.UUID { return e.itemID }, "ぼったくりですね", ReasonAbusive},
	}
	for _, c := range cases {
		e := newEnv()
		_, err := e.post("buyer", c.item(e), c.body, nil)
		var rej *RejectedError
		if !errors.As(err, &rej) || rej.Reason != c.reason || rej.By != "rule" || rej.Message == "" {
			t.Errorf("%q: %v", c.body, err)
		}
		if len(e.ai.calls) != 0 || len(e.repo.comments) != 0 || len(e.notify.sent) != 0 {
			t.Errorf("%q: should stop before AI and saving", c.body)
		}
	}
}

func TestPostRejectedByAI(t *testing.T) {
	e := newEnv()
	e.ai.review = AIReview{Violation: ViolationDiscount}
	_, err := e.post("buyer", e.noNegotiation, "もう少しお手頃だと嬉しいです", nil)
	var rej *RejectedError
	if !errors.As(err, &rej) || rej.Reason != ReasonDiscountNG || rej.By != "ai" || len(e.repo.comments) != 0 {
		t.Errorf("discount by ai: %v", err)
	}
	e.ai.review = AIReview{Violation: ViolationContact}
	_, err = e.post("buyer", e.itemID, "ぜろきゅうぜろ…にお電話を", nil)
	if !errors.As(err, &rej) || rej.Reason != ReasonContact {
		t.Errorf("contact by ai: %v", err)
	}
}

func TestSellerReply(t *testing.T) {
	e := newEnv()
	q, _ := e.post("buyer", e.itemID, "ベルトは付いていますか？", nil)
	e.ai.calls, e.notify.sent, e.demand.events = nil, nil, nil

	// ふつうの返信：AI は呼ばない。質問した人に通知
	res, err := e.post("seller", e.itemID, "はい、共布のベルトが付いています。", &q.Comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Comment.AuthorKind != KindSeller || res.AIAnswer != nil || res.Comment.Replies != nil {
		t.Errorf("reply: %+v", res)
	}
	if len(e.ai.calls) != 0 || len(e.demand.events) != 0 {
		t.Errorf("ai=%d demand=%d", len(e.ai.calls), len(e.demand.events))
	}
	if len(e.notify.sent) != 1 || e.notify.sent[0].UserID != e.buyer || e.notify.sent[0].Type != notification.TypeCommentReply {
		t.Errorf("notify: %+v", e.notify.sent)
	}

	// 英字の並びがある返信はチェックだけ AI に回す。出品者の書き込みは値下げの判定では止めない
	e.ai.review = AIReview{Violation: ViolationDiscount, Answer: "使わない"}
	res, err = e.post("seller", e.itemID, "ブランドは UNITED ARROWS です。", &q.Comment.ID)
	if err != nil || res.AIAnswer != nil {
		t.Fatalf("%+v %v", res, err)
	}
	if len(e.ai.calls) != 1 || e.ai.calls[0].WantAnswer || !e.ai.calls[0].IsSeller {
		t.Errorf("ai calls: %+v", e.ai.calls)
	}
	// 出品者の値下げの言葉はルールでも止めない
	if _, err := e.post("seller", e.itemID, "値下げはしていません。", &q.Comment.ID); err != nil {
		t.Errorf("seller discount word: %v", err)
	}
}

func TestPostChecks(t *testing.T) {
	e := newEnv()
	if _, err := e.post("nobody", e.itemID, "a", nil); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("unregistered: %v", err)
	}
	_, err := e.post("buyer", e.itemID, "   ", nil)
	var verr *ValidationError
	if !errors.As(err, &verr) || verr.Fields["body"] != "required" {
		t.Errorf("empty: %v", err)
	}
	if _, err := e.post("buyer", e.itemID, strings.Repeat("あ", 301), nil); !errors.As(err, &verr) || verr.Fields["body"] != "too_long" {
		t.Errorf("long: %v", err)
	}
	if _, err := e.uc.Post(context.Background(), "buyer", e.itemID.String(), PostInput{Body: strp("a"), Source: strp("search")}); !errors.As(err, &verr) {
		t.Errorf("source: %v", err)
	}
	// 見えない商品
	it := e.repo.items[e.itemID]
	it.Status = "standby"
	e.repo.items[e.itemID] = it
	if _, err := e.post("buyer", e.itemID, "a", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("standby: %v", err)
	}
	it.Status, it.Hidden = "listed", true
	e.repo.items[e.itemID] = it
	if _, err := e.post("buyer", e.itemID, "a", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("hidden: %v", err)
	}
	// 回数の上限
	e = newEnv()
	e.repo.recent = postsPerHour
	if _, err := e.post("buyer", e.itemID, "a", nil); !errors.Is(err, ErrRateLimited) {
		t.Errorf("rate: %v", err)
	}
	// 返信への返信・別の商品の質問への返信はできない
	e = newEnv()
	q, _ := e.post("buyer", e.itemID, "質問です", nil)
	r, _ := e.post("seller", e.itemID, "回答です", &q.Comment.ID)
	if _, err := e.post("buyer", e.itemID, "返信の返信", &r.Comment.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("nested: %v", err)
	}
	if _, err := e.post("buyer", e.noNegotiation, "別の商品", &q.Comment.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("other item: %v", err)
	}
}

func TestListAndDelete(t *testing.T) {
	e := newEnv()
	e.ai.review = AIReview{Answer: "肩幅は48cmです。"}
	q1, _ := e.post("buyer", e.itemID, "肩幅は？", nil) // AI の回答つき
	e.ai.review = AIReview{}
	q2, _ := e.post("other", e.itemID, "裏地はありますか？", nil)
	_, _ = e.post("seller", e.itemID, "あります。", &q2.Comment.ID)

	// 未ログインでも読める。新しい順・表示名だけ
	res, err := e.uc.List(context.Background(), "", e.itemID.String(), nil, 20)
	if err != nil || len(res.Items) != 2 || res.Count != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if res.Items[0].ID != q2.Comment.ID || len(res.Items[0].Replies) != 1 || res.Items[0].Replies[0].AuthorKind != KindSeller ||
		res.Items[0].Mine || res.Items[0].CanDelete {
		t.Errorf("first: %+v", res.Items[0])
	}
	// 1 件ずつ読む（keyset）
	page, _ := e.uc.List(context.Background(), "buyer", e.itemID.String(), nil, 1)
	if len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatalf("page: %+v", page)
	}
	c, _ := DecodeCursor(*page.NextCursor)
	page2, _ := e.uc.List(context.Background(), "buyer", e.itemID.String(), &c, 1)
	if len(page2.Items) != 1 || page2.Items[0].ID != q1.Comment.ID || !page2.Items[0].Mine || page2.NextCursor != nil {
		t.Errorf("page2: %+v", page2)
	}
	// 1 ページ目を開いたら、自分あての通知を既読に（買い手：comment_reply）
	if len(e.notify.read) != 1 || !strings.Contains(e.notify.read[0], notification.TypeCommentReply) {
		t.Errorf("read: %v", e.notify.read)
	}

	// ほかの人のコメントは消せない。出品者は消せる。AI の回答は出品者だけ
	if err := e.uc.Delete(context.Background(), "buyer", q2.Comment.ID.String()); !errors.Is(err, ErrForbidden) {
		t.Errorf("other's: %v", err)
	}
	if err := e.uc.Delete(context.Background(), "buyer", q1.AIAnswer.ID.String()); !errors.Is(err, ErrForbidden) {
		t.Errorf("ai by buyer: %v", err)
	}
	// 返信のある質問を消す → 「削除されたコメント」として残る
	if err := e.uc.Delete(context.Background(), "seller", q2.Comment.ID.String()); err != nil {
		t.Fatal(err)
	}
	// 自分の質問を消す → AI の回答も消え、一覧から消える
	if err := e.uc.Delete(context.Background(), "buyer", q1.Comment.ID.String()); err != nil {
		t.Fatal(err)
	}
	res, _ = e.uc.List(context.Background(), "seller", e.itemID.String(), nil, 20)
	if len(res.Items) != 1 || !res.Items[0].Deleted || res.Items[0].Body != nil || res.Items[0].Author != nil ||
		len(res.Items[0].Replies) != 1 || res.Count != 1 {
		t.Errorf("after delete: %+v", res)
	}
	// 消したものはもう消せない・通報できない
	if err := e.uc.Delete(context.Background(), "buyer", q1.Comment.ID.String()); !errors.Is(err, ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
	// 見えない商品のコメントは 404
	if _, err := e.uc.List(context.Background(), "", uuid.NewString(), nil, 20); !errors.Is(err, ErrNotFound) {
		t.Errorf("no item: %v", err)
	}
}

func TestReport(t *testing.T) {
	e := newEnv()
	q, _ := e.post("buyer", e.itemID, "質問です", nil)
	for range 2 {
		if err := e.uc.Report(context.Background(), "other", q.Comment.ID.String(), ReportInput{Reason: strp("不快です")}); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.repo.reports) != 1 {
		t.Errorf("reports: %v", e.repo.reports)
	}
	var verr *ValidationError
	if err := e.uc.Report(context.Background(), "other", q.Comment.ID.String(), ReportInput{Reason: strp(strings.Repeat("あ", 201))}); !errors.As(err, &verr) {
		t.Errorf("long reason: %v", err)
	}
	if err := e.uc.Report(context.Background(), "other", uuid.NewString(), ReportInput{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
}

func TestCommentLikes(t *testing.T) {
	e := newEnv()
	e.ai.review = AIReview{Answer: "肩幅は48cmです。"}
	q, _ := e.post("buyer", e.itemID, "肩幅は？", nil)
	ctx := context.Background()

	// ほかの人・出品者はいいねできる。何度押しても 1 回分
	for range 2 {
		res, err := e.uc.Like(ctx, "other", q.Comment.ID.String())
		if err != nil || !res.Liked || res.LikeCount != 1 {
			t.Fatalf("like: %+v %v", res, err)
		}
	}
	if res, _ := e.uc.Like(ctx, "seller", q.Comment.ID.String()); res.LikeCount != 2 {
		t.Errorf("seller like: %+v", res)
	}
	// 自分のコメント・AI の回答はできない
	if _, err := e.uc.Like(ctx, "buyer", q.Comment.ID.String()); !errors.Is(err, ErrCannotLikeOwn) {
		t.Errorf("own: %v", err)
	}
	if _, err := e.uc.Like(ctx, "other", q.AIAnswer.ID.String()); !errors.Is(err, ErrCannotLikeAI) {
		t.Errorf("ai: %v", err)
	}
	// 一覧に数と「自分がいいねしたか」が出る
	res, _ := e.uc.List(ctx, "other", e.itemID.String(), nil, 20)
	if res.Items[0].LikeCount != 2 || !res.Items[0].LikedByMe || res.Items[0].Replies[0].LikeCount != 0 {
		t.Errorf("list: %+v", res.Items[0])
	}
	// 外す（いいねしていなくても成功）。需要ログには書かない
	if r, err := e.uc.Unlike(ctx, "other", q.Comment.ID.String()); err != nil || r.Liked || r.LikeCount != 1 {
		t.Errorf("unlike: %+v %v", r, err)
	}
	if _, err := e.uc.Unlike(ctx, "other", q.Comment.ID.String()); err != nil {
		t.Errorf("unlike twice: %v", err)
	}
	if len(e.demand.events) != 1 { // 質問の分だけ
		t.Errorf("demand: %+v", e.demand.events)
	}
	// 消したコメントは 404
	_ = e.uc.Delete(ctx, "buyer", q.Comment.ID.String())
	if _, err := e.uc.Like(ctx, "other", q.Comment.ID.String()); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}
