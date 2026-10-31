package item

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
)

// demandEnv は需要まわりの部品（偽物）を付けた testEnv。需要ログはその場で（同期で）書く。
func demandEnv() (*testEnv, *fakeRecorder, *fakeNormalizer) {
	e := newTestEnv()
	rec, norm := &fakeRecorder{}, &fakeNormalizer{}
	e.uc.UseDemand(DemandDeps{Recorder: rec, Normalizer: norm, Profiles: fakeProfiles{}})
	return e, rec, norm
}

func TestSearchRecordsDemandOnlyWhenAllowed(t *testing.T) {
	category := "jacket"
	tests := []struct {
		name string
		uid  string
		p    SearchParams
		want int
	}{
		{"logged in, first page, filter", "uid-bob", SearchParams{Category: &category}, 1},
		{"anonymous", "", SearchParams{Category: &category}, 0},
		{"not registered", "uid-nobody", SearchParams{Category: &category}, 0},
		{"no condition (plain new list)", "uid-bob", SearchParams{}, 0},
		{"second page", "uid-bob", SearchParams{Category: &category, Cursor: &Cursor{Sort: SortNew, ID: uuid.New()}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, rec, _ := demandEnv()
			e.repo.items, e.repo.total = makeItems(2), 2
			tt.p.Sort, tt.p.Limit = SortNew, 20
			if _, err := e.uc.Search(context.Background(), tt.uid, tt.p); err != nil {
				t.Fatal(err)
			}
			if len(rec.searches) != tt.want {
				t.Errorf("recorded %d searches, want %d", len(rec.searches), tt.want)
			}
		})
	}
}

func TestSearchRecordsMultiColorAndZeroResults(t *testing.T) {
	e, rec, _ := demandEnv()
	e.repo.items, e.repo.total = nil, 0
	_, err := e.uc.Search(context.Background(), "uid-bob", SearchParams{
		Colors: []string{"black", "navy"}, Materials: []string{"leather", "suede"}, Sort: SortNew, Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.searches) != 1 {
		t.Fatalf("1 search = 1 event, got %d", len(rec.searches))
	}
	ev := rec.searches[0]
	if ev.UserID != e.bob || ev.ResultCount != 0 || !reflect.DeepEqual(ev.ColorCodes, []string{"black", "navy"}) ||
		!reflect.DeepEqual(ev.MaterialCodes, []string{"leather", "suede"}) {
		t.Errorf("event = %+v", ev)
	}
}

func TestSearchAppliesNormalizedKeywordWithoutOverridingFilters(t *testing.T) {
	e, rec, norm := demandEnv()
	jacket, mens := "jacket", "mens"
	h := 170
	norm.result = Normalization{CategoryCode: &jacket, ColorCodes: []string{"black"}, MaterialCodes: []string{},
		HeightCm: &h, GenderTarget: &mens, RemainingKeyword: "schott ワンスター", From: "ai"}

	keyword := "黒 ジャケット 170 メンズ schott ワンスター"
	coat := "coat"
	got, err := e.uc.Search(context.Background(), "uid-bob", SearchParams{
		Keyword: &keyword, Category: &coat, Sort: SortNew, Limit: 20, // カテゴリは画面で選んでいる
	})
	if err != nil {
		t.Fatal(err)
	}
	p := e.repo.gotParams
	if *p.Category != "coat" || !reflect.DeepEqual(p.Colors, []string{"black"}) || *p.Height != 170 || *p.Gender != "mens" {
		t.Errorf("params = %+v", p)
	}
	if !reflect.DeepEqual(p.Keywords, []string{"schott", "ワンスター"}) {
		t.Errorf("remaining keywords = %v", p.Keywords)
	}
	if got.Normalized == nil || got.Normalized.From != "ai" || !reflect.DeepEqual(got.Normalized.Applied, []string{"color", "height", "gender"}) {
		t.Errorf("normalized = %+v", got.Normalized)
	}
	if norm.gotUID == nil || *norm.gotUID != e.bob {
		t.Error("the normalizer should know who is searching (Gemini only for logged-in users)")
	}
	// 需要ログには「画面の条件 ＋ キーワードから読み取った条件」が入る
	if ev := rec.searches[0]; *ev.CategoryCode != "coat" || *ev.HeightCm != 170 || *ev.RawKeyword != keyword {
		t.Errorf("event = %+v", ev)
	}
}

func TestSearchFallsBackToPlainKeywordWhenNormalizerFails(t *testing.T) {
	e, _, norm := demandEnv()
	norm.err = errors.New("boom")
	keyword := "ボルドー ニット"
	got, err := e.uc.Search(context.Background(), "", SearchParams{Keyword: &keyword, Sort: SortNew, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e.repo.gotParams.Keywords, []string{"ボルドー", "ニット"}) || got.Normalized.HasHints() {
		t.Errorf("keywords = %v normalized = %+v", e.repo.gotParams.Keywords, got.Normalized)
	}
}

func TestSearchRecUsesViewerBodyAndKeepsAsOfInCursor(t *testing.T) {
	e, _, _ := demandEnv()
	h := 171
	e.uc.UseDemand(DemandDeps{Profiles: fakeProfiles{e.bob: {height: &h, gender: "male"}}})
	items := makeItems(3)
	for i := range items {
		items[i].RecScore = "1.234567"
	}
	e.repo.items, e.repo.total = items, 3

	got, err := e.uc.Search(context.Background(), "uid-bob", SearchParams{Sort: SortRec, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	p := e.repo.gotParams
	if p.ViewerHeight == nil || *p.ViewerHeight != 171 || p.ViewerTarget == nil || *p.ViewerTarget != "mens" {
		t.Errorf("viewer body = %v %v", p.ViewerHeight, p.ViewerTarget)
	}
	c, err := DecodeCursor(*got.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if c.Score != "1.234567" || c.AsOf == nil || !c.AsOf.Equal(p.AsOf) {
		t.Errorf("cursor = %+v (asOf %v)", c, p.AsOf)
	}

	// 2 ページ目は、1 ページ目の時刻（asOf）を使う
	if _, err := e.uc.Search(context.Background(), "uid-bob", SearchParams{Sort: SortRec, Limit: 2, Cursor: &c}); err != nil {
		t.Fatal(err)
	}
	if !e.repo.gotParams.AsOf.Equal(*c.AsOf) {
		t.Errorf("second page asOf = %v, want %v", e.repo.gotParams.AsOf, *c.AsOf)
	}
}

func (e *testEnv) addTarget(seller uuid.UUID, status string) uuid.UUID {
	id := uuid.New()
	color := "black"
	e.repo.reactions().targets[id] = ReactionTarget{SellerID: seller, Status: status, CategoryCode: "jacket",
		ColorCode: &color, GenderTarget: "mens"}
	return id
}

func TestLikeIsIdempotentAndRecordsOnce(t *testing.T) {
	e, rec, _ := demandEnv()
	id := e.addTarget(e.alice, StatusListed)
	feed := "feed"

	for i := 0; i < 2; i++ {
		got, err := e.uc.Like(context.Background(), "uid-bob", id.String(), ReactionInput{Source: &feed})
		if err != nil {
			t.Fatal(err)
		}
		if !got.Liked || got.LikeCount != 1 {
			t.Errorf("call %d: %+v", i, got)
		}
	}
	if len(rec.items) != 1 || rec.items[0].Type != demand.EventLike || rec.items[0].Source != "feed" {
		t.Errorf("like should be recorded once with its source: %+v", rec.items)
	}

	got, err := e.uc.Unlike(context.Background(), "uid-bob", id.String())
	if err != nil || got.Liked || got.LikeCount != 0 {
		t.Errorf("unlike: %+v %v", got, err)
	}
	if _, err := e.uc.Unlike(context.Background(), "uid-bob", id.String()); err != nil {
		t.Errorf("unlike twice should succeed: %v", err)
	}
}

func TestLikeAndSaveRules(t *testing.T) {
	e, rec, _ := demandEnv()
	own := e.addTarget(e.bob, StatusListed)
	standby := e.addTarget(e.alice, StatusStandby)
	listed := e.addTarget(e.alice, StatusListed)

	var cerr *ConflictError
	if _, err := e.uc.Like(context.Background(), "uid-bob", own.String(), ReactionInput{}); !errors.As(err, &cerr) || cerr.Code != "CANNOT_LIKE_OWN_ITEM" {
		t.Errorf("own like: %v", err)
	}
	if _, err := e.uc.Save(context.Background(), "uid-bob", own.String(), ReactionInput{}); !errors.As(err, &cerr) || cerr.Code != "CANNOT_SAVE_OWN_ITEM" {
		t.Errorf("own save: %v", err)
	}
	if _, err := e.uc.Like(context.Background(), "uid-bob", standby.String(), ReactionInput{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("someone else's standby item should be 404: %v", err)
	}
	if _, err := e.uc.Like(context.Background(), "uid-nobody", listed.String(), ReactionInput{}); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("unregistered: %v", err)
	}

	for i := 0; i < 2; i++ {
		got, err := e.uc.Save(context.Background(), "uid-bob", listed.String(), ReactionInput{})
		if err != nil || !got.Saved {
			t.Fatalf("save: %+v %v", got, err)
		}
	}
	saves := 0
	for _, ev := range rec.items {
		if ev.Type == demand.EventItemSave {
			saves++
		}
	}
	if saves != 1 {
		t.Errorf("item_save should be recorded once, got %d", saves)
	}
	list, err := e.uc.ListReacted(context.Background(), "uid-bob", reactionSave, nil, 20)
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != listed {
		t.Errorf("saved items: %+v %v", list, err)
	}
}

func TestViewIsCountedOncePerDayAndNotForOwner(t *testing.T) {
	e, rec, _ := demandEnv()
	created, err := e.uc.CreateItem(context.Background(), "uid-alice", validListing(e))
	if err != nil {
		t.Fatal(err)
	}
	e.repo.reactions().targets[created.ID] = ReactionTarget{SellerID: e.alice, Status: StatusListed, CategoryCode: "jacket", GenderTarget: "mens"}

	for i := 0; i < 3; i++ {
		if _, err := e.uc.GetItem(context.Background(), "uid-bob", created.ID.String()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.uc.GetItem(context.Background(), "uid-alice", created.ID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.uc.GetItem(context.Background(), "", created.ID.String()); err != nil {
		t.Fatal(err)
	}
	if len(rec.items) != 1 || rec.items[0].Type != demand.EventView || rec.items[0].UserID != e.bob {
		t.Errorf("view events = %+v", rec.items)
	}
	if n := e.repo.reactions().views[reactionKey{e.alice, created.ID}]; n != 0 {
		t.Error("the owner's own views must not be counted")
	}
}

func TestFeedViewCountsViewsOnlyWithoutDemand(t *testing.T) {
	e, rec, _ := demandEnv()
	listed := e.addTarget(e.alice, StatusListed)
	standby := e.addTarget(e.alice, StatusStandby)

	for i := 0; i < 2; i++ {
		if err := e.uc.RecordFeedView(context.Background(), "uid-bob", listed.String()); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.repo.reactions().views[reactionKey{e.bob, listed}]; n != 1 {
		t.Errorf("views = %d, want 1", n)
	}
	if len(rec.items) != 0 {
		t.Errorf("feed views must not write demand logs: %+v", rec.items)
	}
	// フィードで見たあとでも、その日に詳細を開けば view の需要ログが書かれる
	if e.repo.reactions().viewDay[reactionKey{e.bob, listed}] {
		t.Error("a feed view must not mark 'viewed today'")
	}

	// 自分の商品は数えない（成功）。見られない商品・ない ID は 404
	if err := e.uc.RecordFeedView(context.Background(), "uid-alice", listed.String()); err != nil {
		t.Errorf("own item: %v", err)
	}
	if n := e.repo.reactions().views[reactionKey{e.alice, listed}]; n != 0 {
		t.Error("the owner's own feed views must not be counted")
	}
	for _, id := range []string{standby.String(), "abc"} {
		if err := e.uc.RecordFeedView(context.Background(), "uid-bob", id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// validListing は alice の出品の入力（写真 1 枚つき）。
func validListing(e *testEnv) ItemInput {
	var in ItemInput
	if err := json.Unmarshal([]byte(listedBody(e.repo.addUploadedMedia(e.alice, MediaPhoto))), &in); err != nil {
		panic(err)
	}
	return in
}
