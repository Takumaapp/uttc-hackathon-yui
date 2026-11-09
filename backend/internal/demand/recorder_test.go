package demand

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/user"
)

// fakeRecorderRepo は search_events の偽物。入れた行を覚える。
type fakeRecorderRepo struct {
	rows     []EventRow
	affinity bool
	asked    int
}

func (f *fakeRecorderRepo) InsertEvent(_ context.Context, row EventRow) error {
	f.rows = append(f.rows, row)
	return nil
}

func (f *fakeRecorderRepo) HasGenreAffinity(context.Context, uuid.UUID, uuid.UUID, string, *string, time.Time) (bool, error) {
	f.asked++
	return f.affinity, nil
}

// fakeUsers は「ユーザー ID・uid → プロフィール」の偽物。
type fakeUsers map[uuid.UUID]user.User

func (f fakeUsers) UserByID(_ context.Context, id uuid.UUID) (user.User, bool, error) {
	u, ok := f[id]
	return u, ok, nil
}

func (f fakeUsers) UserByFirebaseUID(_ context.Context, uid string) (user.User, bool, error) {
	for _, u := range f {
		if "uid-"+u.DisplayName == uid {
			return u, true, nil
		}
	}
	return user.User{}, false, nil
}

func newUser(name string, height *int, gender string, optOut bool) user.User {
	return user.User{ID: uuid.New(), DisplayName: name, HeightCm: height, Gender: gender, DemandOptOut: optOut}
}

func TestRecordSearchFillsHeightAndGenderFromProfile(t *testing.T) {
	taro := newUser("taro", ptr(172), user.GenderMale, false)
	repo := &fakeRecorderRepo{}
	r := NewRecorder(repo, fakeUsers{taro.ID: taro})

	ok, err := r.RecordSearch(context.Background(), SearchEvent{
		UserID: taro.ID, ResultCount: 3, CategoryCode: ptr("jacket"), ColorCodes: []string{"black", "navy"},
		MaterialCodes: []string{"leather"},
	})
	if err != nil || !ok || len(repo.rows) != 1 {
		t.Fatalf("ok=%v err=%v rows=%d", ok, err, len(repo.rows))
	}
	row := repo.rows[0]
	if row.EventType != EventFilteredSearch {
		t.Errorf("event type = %s", row.EventType)
	}
	// 1 回の検索 = 1 行。色は 2 つとも配列で持つ（重みを色の数で割るのはビュー）
	if len(row.ColorCodes) != 2 || len(row.MaterialCodes) != 1 {
		t.Errorf("codes = %v / %v", row.ColorCodes, row.MaterialCodes)
	}
	if row.HeightBucket == nil || *row.HeightBucket != 170 || *row.HeightSource != "profile" {
		t.Errorf("height = %v %v (172cm should become the 170 bucket from the profile)", row.HeightBucket, row.HeightSource)
	}
	if row.GenderTarget == nil || *row.GenderTarget != "mens" {
		t.Errorf("gender = %v (male → mens)", row.GenderTarget)
	}
}

func TestRecordSearchPrefersFilterValues(t *testing.T) {
	hanako := newUser("hanako", ptr(158), user.GenderUnspecified, false)
	repo := &fakeRecorderRepo{}
	r := NewRecorder(repo, fakeUsers{hanako.ID: hanako})

	if _, err := r.RecordSearch(context.Background(), SearchEvent{
		UserID: hanako.ID, ResultCount: 0, CategoryCode: ptr("coat"), HeightCm: ptr(173), GenderTarget: ptr("unisex"),
	}); err != nil {
		t.Fatal(err)
	}
	row := repo.rows[0]
	if row.EventType != EventZeroResult {
		t.Errorf("0 hits should be zero_result, got %s", row.EventType)
	}
	if *row.HeightBucket != 175 || *row.HeightSource != "filter" || *row.GenderTarget != "unisex" {
		t.Errorf("filter values should win: %v %v %v", *row.HeightBucket, *row.HeightSource, *row.GenderTarget)
	}
	if row.ColorCodes == nil || row.MaterialCodes == nil {
		t.Error("no colors/materials must be stored as empty arrays, not NULL")
	}
}

func TestRecordSearchWithoutGenderPreferenceLeavesTargetEmpty(t *testing.T) {
	yui := newUser("yui", nil, user.GenderOther, false)
	repo := &fakeRecorderRepo{}
	if _, err := NewRecorder(repo, fakeUsers{yui.ID: yui}).RecordSearch(context.Background(), SearchEvent{UserID: yui.ID, ResultCount: 1, CategoryCode: ptr("jacket")}); err != nil {
		t.Fatal(err)
	}
	if row := repo.rows[0]; row.GenderTarget != nil || row.HeightBucket != nil || row.HeightSource != nil {
		t.Errorf("unknown height/gender must stay null: %+v", row)
	}
}

func TestRecorderSkipsOptedOutAndUnknownUsers(t *testing.T) {
	out := newUser("out", ptr(170), user.GenderMale, true)
	repo := &fakeRecorderRepo{}
	r := NewRecorder(repo, fakeUsers{out.ID: out})

	for _, id := range []uuid.UUID{out.ID, uuid.New()} {
		ok, err := r.RecordSearch(context.Background(), SearchEvent{UserID: id, CategoryCode: ptr("jacket")})
		if err != nil || ok {
			t.Errorf("search: ok=%v err=%v", ok, err)
		}
		ok, err = r.RecordItemEvent(context.Background(), ItemEvent{UserID: id, Type: EventLike, CategoryCode: "jacket"})
		if err != nil || ok {
			t.Errorf("like: ok=%v err=%v", ok, err)
		}
	}
	if len(repo.rows) != 0 {
		t.Errorf("nothing should be recorded, got %d rows", len(repo.rows))
	}
}

func TestFeedLikeCountsOnlyWithGenreAffinity(t *testing.T) {
	taro := newUser("taro", ptr(170), user.GenderMale, false)
	repo := &fakeRecorderRepo{}
	r := NewRecorder(repo, fakeUsers{taro.ID: taro})
	ev := ItemEvent{UserID: taro.ID, Type: EventLike, Source: SourceFeed, ItemID: uuid.New(),
		CategoryCode: "jacket", ColorCode: ptr("black"), GenderTarget: "mens"}

	ok, err := r.RecordItemEvent(context.Background(), ev)
	if err != nil || ok || len(repo.rows) != 0 {
		t.Fatalf("a one-off feed like must not count: ok=%v err=%v rows=%d", ok, err, len(repo.rows))
	}

	repo.affinity = true // 同じ人が 30 日以内に、同じカテゴリ・色の別の商品にもいいね・保存・閲覧をしていた
	ok, err = r.RecordItemEvent(context.Background(), ev)
	if err != nil || !ok || len(repo.rows) != 1 || *repo.rows[0].Source != SourceFeed {
		t.Fatalf("a repeated feed like should count: ok=%v err=%v rows=%+v", ok, err, repo.rows)
	}

	// 検索結果からのいいねは、繰り返しを確かめずにそのまま数える
	repo.asked = 0
	ev.Source = SourceSearch
	if ok, _ := r.RecordItemEvent(context.Background(), ev); !ok || repo.asked != 0 {
		t.Errorf("search likes should be recorded without the affinity check (asked=%d)", repo.asked)
	}
}

func TestItemEventHeight(t *testing.T) {
	tests := []struct {
		name       string
		my         *int
		min, max   *int
		wantBucket *int
		wantSource *string
	}{
		{"fits me", ptr(171), ptr(165), ptr(175), ptr(170), ptr("profile")},
		{"item has no range", ptr(158), nil, nil, ptr(160), ptr("profile")},
		{"does not fit me → item middle", ptr(158), ptr(170), ptr(180), ptr(175), ptr("item")},
		{"no profile height → item middle", nil, ptr(150), ptr(160), ptr(155), ptr("item")},
		{"nothing", nil, nil, nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, s := itemEventHeight(tt.my, tt.min, tt.max)
			if !eqPtr(b, tt.wantBucket) || !eqPtr(s, tt.wantSource) {
				t.Errorf("got %v %v", deref(b), deref(s))
			}
		})
	}
}

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestRecordWantedPost(t *testing.T) {
	taro := newUser("taro", ptr(172), user.GenderMale, false)
	hana := newUser("hana", nil, user.GenderFemale, true) // 需要に含めない
	repo := &fakeRecorderRepo{}
	r := NewRecorder(repo, fakeUsers{taro.ID: taro, hana.ID: hana})

	ok, err := r.RecordWantedPost(context.Background(), WantedEvent{
		UserID: taro.ID, CategoryCode: "jacket", ColorCodes: []string{"black"}, BudgetMax: ptr(8000),
	})
	if err != nil || !ok || len(repo.rows) != 1 {
		t.Fatalf("ok=%v err=%v rows=%d", ok, err, len(repo.rows))
	}
	row := repo.rows[0]
	if row.EventType != EventWantedPost || *row.CategoryCode != "jacket" || *row.PriceMax != 8000 || row.PriceMin != nil {
		t.Errorf("row = %+v", row)
	}
	// 身長・対象は検索と同じくプロフィールから補う
	if *row.HeightBucket != 170 || *row.HeightSource != heightFromProfile || *row.GenderTarget != "mens" {
		t.Errorf("height/gender = %v %v %v", *row.HeightBucket, *row.HeightSource, *row.GenderTarget)
	}
	if ok, _ := r.RecordWantedPost(context.Background(), WantedEvent{UserID: hana.ID, CategoryCode: "skirt"}); ok || len(repo.rows) != 1 {
		t.Errorf("opt-out user was recorded")
	}
}

// 「zzzqqq」のような、カテゴリ・色・素材のどれにも読み取れない検索は、需要として記録しない
func TestRecordSearchSkipsMeaninglessSearch(t *testing.T) {
	taro := newUser("taro", ptr(170), user.GenderMale, false)
	repo := &fakeRecorderRepo{}
	r := NewRecorder(repo, fakeUsers{taro.ID: taro})
	for _, ev := range []SearchEvent{
		{UserID: taro.ID, ResultCount: 0, RawKeyword: ptr("zzzqqq")},
		{UserID: taro.ID, ResultCount: 0, HeightCm: ptr(170), GenderTarget: ptr("mens"), PriceMax: ptr(5000)},
	} {
		ok, err := r.RecordSearch(context.Background(), ev)
		if err != nil || ok {
			t.Errorf("ok=%v err=%v for %+v", ok, err, ev)
		}
	}
	if len(repo.rows) != 0 {
		t.Errorf("nothing should be recorded, got %d rows", len(repo.rows))
	}
	// 色だけ・素材だけでも意味はある
	for _, ev := range []SearchEvent{
		{UserID: taro.ID, ColorCodes: []string{"black"}},
		{UserID: taro.ID, MaterialCodes: []string{"wool"}},
	} {
		if ok, err := r.RecordSearch(context.Background(), ev); err != nil || !ok {
			t.Errorf("ok=%v err=%v for %+v", ok, err, ev)
		}
	}
}
