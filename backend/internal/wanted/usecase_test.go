package wanted

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
)

func ptr[T any](v T) *T { return &v }

type env struct {
	uc    *Usecase
	repo  *fakeRepo
	note  *fakeNotifier
	rec   *fakeRecorder
	users fakeUsers
}

func newEnv() env {
	repo := &fakeRepo{}
	note := &fakeNotifier{}
	rec := &fakeRecorder{}
	users := fakeUsers{"author": uuid.New(), "other": uuid.New()}
	return env{uc: NewUsecase(repo, users, note, rec), repo: repo, note: note, rec: rec, users: users}
}

func validInput() CreateInput {
	return CreateInput{
		CategoryCode: ptr("jacket"), ColorCodes: []string{"black", "navy"}, GenderTarget: ptr("mens"),
		HeightCm: ptr(170), BudgetMax: ptr(8000), Note: ptr("  通学用の黒いジャケットを探しています  "),
	}
}

func TestCreateRecordsDemandAndHidesAuthor(t *testing.T) {
	e := newEnv()
	res, err := e.uc.Create(context.Background(), "author", validInput())
	if err != nil {
		t.Fatal(err)
	}
	p := res.Post
	if p.Label != "ブラック・ネイビー／ジャケット／170cm前後／メンズ" {
		t.Errorf("label = %q", p.Label)
	}
	if p.Note != "通学用の黒いジャケットを探しています" || !p.Mine || p.Status != StatusOpen {
		t.Errorf("post = %+v", p)
	}
	if got := p.ExpiresAt.Sub(p.CreatedAt); got < 29*24*time.Hour || got > 31*24*time.Hour {
		t.Errorf("expires after %v, want 30 days", got)
	}
	if *p.SeekersLabel != "少数" || p.SeekersCount != nil { // 1 人（本人）は k = 3 で「少数」
		t.Errorf("seekers = %v / %v", *p.SeekersLabel, p.SeekersCount)
	}
	if len(e.rec.events) != 1 || e.rec.events[0].CategoryCode != "jacket" || *e.rec.events[0].BudgetMax != 8000 {
		t.Errorf("demand events = %+v", e.rec.events)
	}
	if e.repo.locked != 1 {
		t.Errorf("author lock = %d, want 1", e.repo.locked)
	}

	// ほかの人が読むと Mine は false、JSON に書いた人の ID は入らない（Post に項目がない）
	list, err := e.uc.List(context.Background(), "other", nil, nil, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Mine {
		t.Errorf("list = %+v", list.Items)
	}
}

func TestCreateValidation(t *testing.T) {
	e := newEnv()
	cases := map[string]struct {
		mutate func(*CreateInput)
		field  string
	}{
		"no category":    {func(in *CreateInput) { in.CategoryCode = nil }, "categoryCode"},
		"bad category":   {func(in *CreateInput) { in.CategoryCode = ptr("hat") }, "categoryCode"},
		"bad color":      {func(in *CreateInput) { in.ColorCodes = []string{"black", "rainbow"} }, "colorCodes"},
		"dup color":      {func(in *CreateInput) { in.ColorCodes = []string{"black", "black"} }, "colorCodes"},
		"bad gender":     {func(in *CreateInput) { in.GenderTarget = ptr("kids") }, "genderTarget"},
		"height too low": {func(in *CreateInput) { in.HeightCm = ptr(90) }, "heightCm"},
		"budget too low": {func(in *CreateInput) { in.BudgetMax = ptr(100) }, "budgetMax"},
		"note too long":  {func(in *CreateInput) { in.Note = ptr(strings.Repeat("あ", 101)) }, "note"},
	}
	for name, c := range cases {
		in := validInput()
		c.mutate(&in)
		_, err := e.uc.Create(context.Background(), "author", in)
		var verr *ValidationError
		if !errors.As(err, &verr) || verr.Fields[c.field] == "" {
			t.Errorf("%s: err = %v, want validation error on %s", name, err, c.field)
		}
	}
	if len(e.repo.posts) != 0 {
		t.Errorf("posts were created: %d", len(e.repo.posts))
	}
}

func TestCreateRejectsContactInfo(t *testing.T) {
	e := newEnv()
	for _, note := range []string{"LINEで連絡ください", "詳しくは https://example.com", "090-1234-5678まで"} {
		in := validInput()
		in.Note = ptr(note)
		_, err := e.uc.Create(context.Background(), "author", in)
		var rej *RejectedError
		if !errors.As(err, &rej) || rej.Field != "note" {
			t.Errorf("note %q: err = %v, want rejected", note, err)
		}
	}
	if len(e.rec.events) != 0 {
		t.Errorf("rejected posts were recorded as demand")
	}
}

func TestCreateLimits(t *testing.T) {
	e := newEnv()
	for i := range maxOpenPerUser {
		if _, err := e.uc.Create(context.Background(), "author", validInput()); err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
	}
	if _, err := e.uc.Create(context.Background(), "author", validInput()); !errors.Is(err, ErrTooManyOpen) {
		t.Fatalf("6th open post: err = %v, want ErrTooManyOpen", err)
	}
	// 閉じれば書けるが、1 日 10 件を超えたら書けない
	for range maxNewPerDay {
		mine, _ := e.uc.ListMine(context.Background(), "author", nil, 50)
		for _, p := range mine.Items {
			if p.Status == StatusOpen {
				if _, err := e.uc.Close(context.Background(), "author", p.ID.String()); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		_, err := e.uc.Create(context.Background(), "author", validInput())
		if errors.Is(err, ErrDailyLimit) {
			if len(e.repo.posts) != maxNewPerDay {
				t.Errorf("daily limit hit after %d posts, want %d", len(e.repo.posts), maxNewPerDay)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Errorf("daily limit was never hit (%d posts)", len(e.repo.posts))
}

func TestCreateNotifiesLikelyOwners(t *testing.T) {
	e := newEnv()
	owner1, owner2 := uuid.New(), uuid.New()
	e.repo.owners = []Owner{
		{UserID: owner1, ItemID: uuid.New(), Title: "黒のテーラードジャケット", CategoryCode: "jacket", ColorCode: ptr("black"),
			GenderTarget: "mens", FitHeightMin: ptr(165), FitHeightMax: ptr(175)},
		{UserID: owner2, ItemID: uuid.New(), Title: "ネイビーのジャケット", CategoryCode: "jacket", GenderTarget: "unisex"},
		{UserID: e.users["author"], ItemID: uuid.New(), Title: "自分の", CategoryCode: "jacket", GenderTarget: "mens"},
	}
	res, err := e.uc.Create(context.Background(), "author", validInput())
	if err != nil {
		t.Fatal(err)
	}
	q := e.repo.ownerQ
	if q == nil || q.AuthorID != e.users["author"] || q.Limit != maxOwnerNotices || q.CategoryCode != "jacket" {
		t.Fatalf("owner query = %+v", q)
	}
	if len(e.note.sent) != 2 {
		t.Fatalf("sent %d notifications, want 2 (author excluded)", len(e.note.sent))
	}
	n := e.note.sent[0]
	if n.Type != notification.TypeWantedOwner || n.UserID != owner1 {
		t.Errorf("notification = %+v", n)
	}
	if n.Title != "あなたが前に買った『黒のテーラードジャケット』に似た服を探している人がいます（予算 ¥8,000）" {
		t.Errorf("title = %q", n.Title)
	}
	if !strings.HasPrefix(n.LinkPath, "/sell?") || !strings.Contains(n.LinkPath, "category=jacket") ||
		!strings.Contains(n.LinkPath, "height=170") {
		t.Errorf("link = %q", n.LinkPath)
	}
	if !strings.HasPrefix(n.DedupeKey, "day:") {
		t.Errorf("dedupe key = %q, want day:…", n.DedupeKey)
	}
	if res.NotifiedLabel == nil || *res.NotifiedLabel != "少数" {
		t.Errorf("notified label = %v, want 少数 (2 people, k = 3)", res.NotifiedLabel)
	}

	// 同じ日の 2 件目の投稿では、同じ人にはもう届かない（1 人 1 日 1 件）
	res2, err := e.uc.Create(context.Background(), "author", validInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(e.note.sent) != 2 || res2.NotifiedLabel != nil {
		t.Errorf("second post sent more notices: %d, label %v", len(e.note.sent), res2.NotifiedLabel)
	}
}

func TestNotifyWantedMatches(t *testing.T) {
	e := newEnv()
	seller, a1, a2 := uuid.New(), uuid.New(), uuid.New()
	e.repo.matches = []Match{{PostID: uuid.New(), AuthorID: a1}, {PostID: uuid.New(), AuthorID: a2}, {PostID: uuid.New(), AuthorID: seller}}
	it := item.ListedItem{ID: uuid.New(), SellerID: seller, Title: "黒のジャケット", CategoryCode: "jacket",
		ColorCode: ptr("black"), GenderTarget: "mens", Price: 7800}
	n, err := e.uc.NotifyWantedMatches(context.Background(), it)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("notified %d, want 2 (seller excluded)", n)
	}
	if q := e.repo.matchQ; q.Price != 7800 || q.Limit != maxMatchNotices || q.SellerID != seller {
		t.Errorf("match query = %+v", q)
	}
	got := e.note.sent[0]
	if got.Type != notification.TypeWantedMatch || got.Title != "探していた条件の服が出品されました" ||
		got.LinkPath != "/items/"+it.ID.String() || got.Body != "『黒のジャケット』 ¥7,800" {
		t.Errorf("notification = %+v", got)
	}
	// 同じ商品でもう一度呼んでも、同じ人には 2 回届かない
	if n, _ := e.uc.NotifyWantedMatches(context.Background(), it); n != 0 {
		t.Errorf("second call notified %d, want 0", n)
	}
}

func TestCloseOnlyByAuthor(t *testing.T) {
	e := newEnv()
	res, err := e.uc.Create(context.Background(), "author", validInput())
	if err != nil {
		t.Fatal(err)
	}
	id := res.Post.ID.String()
	if _, err := e.uc.Close(context.Background(), "other", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("other closed: err = %v, want ErrNotFound", err)
	}
	p, err := e.uc.Close(context.Background(), "author", id)
	if err != nil || p.Status != StatusClosed {
		t.Fatalf("close: %v / %+v", err, p)
	}
	if p, err = e.uc.Close(context.Background(), "author", id); err != nil || p.Status != StatusClosed {
		t.Errorf("close twice: %v / %+v", err, p)
	}
	list, _ := e.uc.List(context.Background(), "", nil, nil, 20)
	if len(list.Items) != 0 {
		t.Errorf("closed post still listed: %+v", list.Items)
	}
}

func TestToPostExpiredAndPeople(t *testing.T) {
	now := time.Now()
	r := Record{ID: uuid.New(), CategoryName: "コート", Status: StatusOpen, ExpiresAt: now.Add(-time.Minute), Seekers: 12}
	p := toPost(r, nil, now)
	if p.Status != StatusExpired || *p.SeekersLabel != "12人" || *p.SeekersCount != 12 || p.Mine {
		t.Errorf("post = %+v", p)
	}
	r.Seekers = 0
	if p := toPost(r, nil, now); p.SeekersLabel != nil {
		t.Errorf("0 seekers label = %v, want nil", *p.SeekersLabel)
	}
}

func TestNotRegistered(t *testing.T) {
	e := newEnv()
	if _, err := e.uc.Create(context.Background(), "nobody", validInput()); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("err = %v", err)
	}
}
