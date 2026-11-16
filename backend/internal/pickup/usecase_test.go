package pickup

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
)

func ip(n int) *int       { return &n }
func sp(s string) *string { return &s }

func genre(cat, catName string, color, colorName *string, height *int, gender *string, people *int) demand.DemandGenre {
	g := demand.DemandGenre{Category: demand.CodeName{Code: cat, NameJa: catName}, HeightBucket: height, GenderTarget: gender, PeopleCount: people}
	if color != nil {
		g.Color = &demand.CodeName{Code: *color, NameJa: *colorName}
	}
	return g
}

func TestBuildThemesTitlesAndMix(t *testing.T) {
	byPeople := []demand.DemandGenre{
		genre("jacket", "ジャケット", nil, nil, ip(170), sp("mens"), ip(12)),
		genre("knit", "ニット・セーター", sp("black"), sp("ブラック"), nil, nil, ip(9)),
		genre("sneakers", "スニーカー", nil, nil, nil, nil, nil), // 3 人未満（PeopleCount が null）は使わない
		genre("coat", "コート", sp("navy"), sp("ネイビー"), nil, sp("unisex"), ip(5)),
	}
	byPeople[1].BudgetCenter = ip(5000)
	byGrowth := []demand.DemandGenre{genre("knit", "ニット・セーター", sp("black"), sp("ブラック"), nil, nil, ip(9))}
	up := "up"
	byGrowth[0].Growth = &demand.Growth{Percent: ip(71), Trend: &up}

	got := BuildThemes(byPeople, byGrowth)
	// hot[0]=jacket, growth[0]=knit, budget[0]=knit（同じカテゴリなので捨てる）, hot[1]=knit（捨てる）, hot[2]=coat
	var titles []string
	for _, th := range got {
		titles = append(titles, th.Kind+"|"+th.Eyebrow+"|"+th.Title)
	}
	want := []string{
		"hot|いま探されている|170cm前後のメンズが探しているジャケット",
		"growth|探す人が増えています ▲71%|ブラックのニット・セーター",
		"hot|いま探されている|ネイビーのコート",
	}
	if strings.Join(titles, "\n") != strings.Join(want, "\n") {
		t.Fatalf("themes:\n%s\nwant:\n%s", strings.Join(titles, "\n"), strings.Join(want, "\n"))
	}
	if got[0].Gender == nil || *got[0].Gender != "mens" || got[0].Height == nil || *got[0].Height != 170 {
		t.Errorf("filters not carried: %+v", got[0])
	}
	if got[2].Gender != nil {
		t.Errorf("unisex must not filter by gender: %+v", got[2])
	}
	if l := got[0].MoreLink(); l != "/search?category=jacket&gender=mens&height=170" {
		t.Errorf("more link = %s", l)
	}
}

func TestBuildThemesBudgetAndNew(t *testing.T) {
	g := genre("bag", "バッグ", nil, nil, nil, sp("womens"), ip(4))
	g.BudgetCenter = ip(12500)
	n := genre("pants", "パンツ", nil, nil, nil, nil, ip(3))
	n.Growth = &demand.Growth{IsNew: true}
	got := BuildThemes([]demand.DemandGenre{g}, []demand.DemandGenre{n})
	// bag の budget は hot と同じカテゴリなので捨てられる
	if len(got) != 2 {
		t.Fatalf("themes = %+v", got)
	}
	if got[0].Title != "レディースが探しているバッグ" {
		t.Errorf("hot title = %s", got[0].Title)
	}
	if got[1].Eyebrow != "新しく探され始めています" || got[1].Title != "パンツ" {
		t.Errorf("new theme = %+v", got[1])
	}
	g2 := genre("shirt", "シャツ", nil, nil, nil, nil, ip(4))
	g2.BudgetCenter = ip(12500)
	for _, th := range BuildThemes([]demand.DemandGenre{genre("a", "A", nil, nil, nil, nil, ip(9)), g2}, nil) {
		if th.Kind == KindBudget {
			if th.Eyebrow != "予算 ¥12,500 前後で探されています" || *th.PriceMin != 6250 || *th.PriceMax != 18750 {
				t.Errorf("budget theme = %+v", th)
			}
			return
		}
	}
	t.Error("no budget theme")
}

func TestRelaxedOrder(t *testing.T) {
	th := Theme{Category: "jacket", Color: sp("black"), Gender: sp("mens"), Height: ip(170), PriceMin: ip(1), PriceMax: ip(2)}
	steps := th.relaxed()
	if len(steps) != 5 {
		t.Fatalf("steps = %d", len(steps))
	}
	last := steps[len(steps)-1]
	if last.Color != nil || last.Gender != nil || last.Height != nil || last.PriceMax != nil {
		t.Errorf("last step must be category only: %+v", last)
	}
	if steps[1].Height != nil || steps[1].Color == nil {
		t.Errorf("height must go first: %+v", steps[1])
	}
	if len((Theme{Category: "x"}).relaxed()) != 1 {
		t.Errorf("a category-only theme has nothing to relax")
	}
}

// ---- usecase（fake）----

type fakeRepo struct {
	theme    map[string][]ItemRow // カテゴリ → 候補
	promoted []ItemRow
	personal []ItemRow
	queries  []ThemeQuery

	target   PromotionTarget
	promo    *Promotion
	active   int
	startErr bool
}

func (f *fakeRepo) ThemeItems(_ context.Context, q ThemeQuery) ([]ItemRow, error) {
	f.queries = append(f.queries, q)
	return append([]ItemRow(nil), f.theme[q.Category]...), nil // 呼ぶ側が並べ替えても元を変えない
}
func (f *fakeRepo) ActivePromoted(context.Context, *uuid.UUID, int) ([]ItemRow, error) {
	return f.promoted, nil
}
func (f *fakeRepo) PersonalPicks(context.Context, uuid.UUID, int, int) ([]ItemRow, error) {
	return f.personal, nil
}
func (f *fakeRepo) PromotionTarget(context.Context, uuid.UUID) (PromotionTarget, bool, error) {
	return f.target, true, nil
}
func (f *fakeRepo) Promotion(context.Context, uuid.UUID) (Promotion, bool, error) {
	if f.promo == nil {
		return Promotion{}, false, nil
	}
	return *f.promo, true, nil
}
func (f *fakeRepo) CountActivePromotions(context.Context, uuid.UUID) (int, error) {
	return f.active, nil
}
func (f *fakeRepo) StartPromotion(_ context.Context, id, seller uuid.UUID, days, _ int) (Promotion, bool, error) {
	if f.startErr {
		return Promotion{}, false, nil
	}
	p := Promotion{ItemID: id, SellerID: seller, StartedAt: time.Unix(1000, 0), EndsAt: time.Unix(1000, 0).Add(time.Duration(days) * 24 * time.Hour)}
	f.promo = &p
	f.active++
	return p, true, nil
}
func (f *fakeRepo) StopPromotion(context.Context, uuid.UUID, uuid.UUID) error {
	f.promo = nil
	f.active--
	return nil
}

type fakeRankings struct{ people, growth []demand.DemandGenre }

func (f fakeRankings) Rankings(_ context.Context, _ string, r demand.RankingFilter) (demand.Rankings, error) {
	if r.Sort == demand.SortGrowth {
		return demand.Rankings{Items: f.growth}, nil
	}
	return demand.Rankings{Items: f.people}, nil
}

type fakeSeekers map[uuid.UUID]int

func (f fakeSeekers) CountSeekersForItemsExcluding(_ context.Context, ids []uuid.UUID, _ uuid.UUID) (map[uuid.UUID]int, error) {
	m := map[uuid.UUID]int{}
	for _, id := range ids {
		m[id] = f[id]
	}
	return m, nil
}

type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}

type fakeMedia struct{}

func (fakeMedia) PublicURL(k string) string { return "https://cdn.example/" + k }

func rows(cat string, n int) []ItemRow {
	out := make([]ItemRow, n)
	for i := range out {
		out[i] = ItemRow{ID: uuid.New(), Title: cat, Price: 1000 * (i + 1), CategoryCode: cat, CategoryName: cat, ThumbnailPath: "p/" + cat}
	}
	return out
}

func newEnv(repo *fakeRepo, seekers fakeSeekers, people ...demand.DemandGenre) *Usecase {
	uc := NewUsecase(repo, fakeRankings{people: people}, seekers, fakeUsers{"u1": uuid.New()}, fakeMedia{})
	uc.now = func() time.Time { return time.Unix(60*10, 0) } // bucket = 10（偶数 → PR は 1 番目）
	return uc
}

func TestPickupsHidesSmallRowsAndSortsByDemand(t *testing.T) {
	jacket := rows("jacket", 5)
	repo := &fakeRepo{theme: map[string][]ItemRow{"jacket": jacket, "coat": rows("coat", 2)}}
	// 5 件のうち 4 番目が 12 人・2 番目が 2 人（少数）
	seekers := fakeSeekers{jacket[3].ID: 12, jacket[1].ID: 2}
	uc := newEnv(repo, seekers,
		genre("jacket", "ジャケット", nil, nil, nil, nil, ip(9)),
		genre("coat", "コート", nil, nil, nil, nil, ip(8)))
	res, err := uc.Pickups(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.Rows[0].Kind != KindHot {
		t.Fatalf("rows = %+v (coat has only 2 items and must be hidden)", res.Rows)
	}
	items := res.Rows[0].Items
	if items[0].ID != jacket[3].ID || items[0].DemandPeopleLabel == nil || *items[0].DemandPeopleLabel != "12人" {
		t.Errorf("most wanted must come first with a label: %+v", items[0])
	}
	for _, c := range items {
		if c.ID == jacket[1].ID && c.DemandPeopleLabel != nil {
			t.Errorf("fewer than 3 people must hide the line, got %q", *c.DemandPeopleLabel)
		}
		if c.Promoted {
			t.Errorf("no promotion expected")
		}
	}
	if res.Rows[0].MoreLink == nil {
		t.Errorf("theme rows need a more link")
	}
}

// 写真のない商品は、人数が多くても行の後ろに回る（写真ありの中では人数の多い順のまま）
func TestPickupsPhotoItemsFirst(t *testing.T) {
	jacket := rows("jacket", 6)
	jacket[0].ThumbnailPath = "" // 先頭（新しい順で最初）に写真なし
	jacket[1].ThumbnailPath = ""
	seekers := fakeSeekers{jacket[1].ID: 20, jacket[4].ID: 5}
	repo := &fakeRepo{theme: map[string][]ItemRow{"jacket": jacket}}
	uc := newEnv(repo, seekers, genre("jacket", "ジャケット", nil, nil, nil, nil, ip(9)))
	res, err := uc.Pickups(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	items := res.Rows[0].Items
	if len(items) != 6 {
		t.Fatalf("items = %d", len(items))
	}
	for i, c := range items {
		if noPhoto := c.ThumbnailURL == nil; noPhoto != (i >= 4) {
			t.Errorf("item %d: photo-less cards must come last, got thumbnail=%v", i, c.ThumbnailURL)
		}
	}
	if items[0].ID != jacket[4].ID {
		t.Errorf("most wanted photo item must lead")
	}
}

func TestPickupsRelaxesWhenFewItems(t *testing.T) {
	repo := &fakeRepo{theme: map[string][]ItemRow{"jacket": rows("jacket", 3)}}
	uc := newEnv(repo, nil, genre("jacket", "ジャケット", sp("black"), sp("ブラック"), ip(170), sp("mens"), ip(9)))
	if _, err := uc.Pickups(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	// 3 件（< 4）なので、身長 → 色 → 対象の順に外して探し直し、最後はカテゴリだけ
	if len(repo.queries) != 4 {
		t.Fatalf("queries = %d", len(repo.queries))
	}
	l := repo.queries[len(repo.queries)-1]
	if l.Color != nil || l.Gender != nil || l.Height != nil || l.Category != "jacket" {
		t.Errorf("last query = %+v", l)
	}
}

func TestPickupsPRRules(t *testing.T) {
	jacket := rows("jacket", 5)
	pr := rows("jacket", 1)[0]
	prOther := rows("jacket", 1)[0] // 同じカテゴリの 2 つ目の PR（1 行に 1 つだけ）
	wrong := rows("bag", 1)[0]      // 別カテゴリの PR は出ない
	child := ItemRow{ID: uuid.New(), Title: "child", Price: 1, CategoryCode: "blazer", ParentCode: sp("jacket"), CategoryName: "blazer"}
	repo := &fakeRepo{
		theme:    map[string][]ItemRow{"jacket": append(append([]ItemRow{}, jacket...), pr), "coat": rows("coat", 4)},
		promoted: []ItemRow{pr, wrong},
	}
	seekers := fakeSeekers{pr.ID: 20}
	uc := newEnv(repo, seekers,
		genre("jacket", "ジャケット", nil, nil, nil, nil, ip(9)),
		genre("coat", "コート", nil, nil, nil, nil, ip(8)))
	res, err := uc.Pickups(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("rows = %d", len(res.Rows))
	}
	n := 0
	for i, c := range res.Rows[0].Items {
		if c.Promoted {
			n++
			if c.ID != pr.ID || i > 1 {
				t.Errorf("PR must be the promoted jacket in position 1 or 2, got index %d id %v", i, c.ID)
			}
		}
	}
	if n != 1 {
		t.Errorf("exactly one PR in the jacket row, got %d", n)
	}
	for _, c := range res.Rows[1].Items {
		if c.Promoted || c.ID == wrong.ID {
			t.Errorf("PR of another category must not show in the coat row")
		}
	}
	// 同じ商品がもとの並びにもあったので、行の中で重ならない
	seen := map[uuid.UUID]bool{}
	for _, c := range res.Rows[0].Items {
		if seen[c.ID] {
			t.Errorf("duplicate card %v", c.ID)
		}
		seen[c.ID] = true
	}

	// 親カテゴリのテーマには、子カテゴリの掲載が合う。1 行に 1 つ
	repo.promoted = []ItemRow{child, pr, prOther}
	res, err = uc.Pickups(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	n = 0
	for _, c := range res.Rows[0].Items {
		if c.Promoted {
			n++
		}
	}
	if n != 1 {
		t.Errorf("at most one PR per row, got %d", n)
	}

	// odd な bucket では 2 番目に入る
	uc.now = func() time.Time { return time.Unix(60*11, 0) }
	res, _ = uc.Pickups(context.Background(), "")
	for i, c := range res.Rows[0].Items {
		if c.Promoted && i != 1 {
			t.Errorf("odd bucket: PR at %d, want 1", i)
		}
	}
}

func TestPickupsPRNeedsOrganicRow(t *testing.T) {
	pr := rows("jacket", 1)[0]
	repo := &fakeRepo{theme: map[string][]ItemRow{"jacket": rows("jacket", 2)}, promoted: []ItemRow{pr}}
	uc := newEnv(repo, nil, genre("jacket", "ジャケット", nil, nil, nil, nil, ip(9)))
	res, _ := uc.Pickups(context.Background(), "")
	if len(res.Rows) != 0 {
		t.Errorf("a row of 2 organic items + PR must stay hidden, got %+v", res.Rows)
	}
}

func TestPickupsPersonalRow(t *testing.T) {
	repo := &fakeRepo{
		theme:    map[string][]ItemRow{"jacket": rows("jacket", 4), "coat": rows("coat", 4), "bag": rows("bag", 4)},
		personal: rows("shoes", 3),
	}
	uc := newEnv(repo, nil,
		genre("jacket", "ジャケット", nil, nil, nil, nil, ip(9)),
		genre("coat", "コート", nil, nil, nil, nil, ip(8)),
		genre("bag", "バッグ", nil, nil, nil, nil, ip(7)))

	guest, _ := uc.Pickups(context.Background(), "")
	for _, r := range guest.Rows {
		if r.Kind == KindPersonal {
			t.Fatalf("guests must not get the personal row")
		}
	}
	me, err := uc.Pickups(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(me.Rows) != 4 || me.Rows[2].Kind != KindPersonal {
		t.Fatalf("personal row must be 3rd of 4: %+v", kinds(me.Rows))
	}
	if me.Rows[2].Eyebrow != "見逃していませんか？" || me.Rows[2].MoreLink != nil {
		t.Errorf("personal row = %+v", me.Rows[2])
	}
	repo.personal = rows("shoes", 2) // 3 件未満なら隠す
	me, _ = uc.Pickups(context.Background(), "u1")
	for _, r := range me.Rows {
		if r.Kind == KindPersonal {
			t.Errorf("personal row with 2 items must be hidden")
		}
	}
}

func kinds(rs []Row) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Kind)
	}
	return out
}

func TestPickupsMaxRows(t *testing.T) {
	repo := &fakeRepo{theme: map[string][]ItemRow{}}
	var gs []demand.DemandGenre
	for _, c := range []string{"a", "b", "c", "d", "e", "f"} {
		repo.theme[c] = rows(c, 4)
		gs = append(gs, genre(c, c, nil, nil, nil, nil, ip(9)))
	}
	res, _ := newEnv(repo, nil, gs...).Pickups(context.Background(), "")
	if len(res.Rows) != maxRows {
		t.Errorf("rows = %d, want %d", len(res.Rows), maxRows)
	}
}

// ---- 掲載 ----

func promoEnv(status string, hidden bool) (*Usecase, *fakeRepo, uuid.UUID) {
	seller := uuid.New()
	repo := &fakeRepo{target: PromotionTarget{SellerID: seller, Status: status, Hidden: hidden}}
	uc := NewUsecase(repo, fakeRankings{}, nil, fakeUsers{"me": seller, "other": uuid.New()}, fakeMedia{})
	uc.now = func() time.Time { return time.Unix(1000, 0).Add(time.Hour) }
	return uc, repo, seller
}

func TestPromotionStartAndStatus(t *testing.T) {
	uc, repo, _ := promoEnv("listed", false)
	ctx := context.Background()
	id := uuid.NewString()

	st, err := uc.Promotion(ctx, "me", id)
	if err != nil || st.Active || !st.CanStart {
		t.Fatalf("before: %+v %v", st, err)
	}
	st, err = uc.StartPromotion(ctx, "me", id)
	if err != nil || !st.Active || st.DaysLeft == nil || *st.DaysLeft != 29 {
		t.Fatalf("start: %+v %v (29 days left right after starting)", st, err)
	}
	// もう一度押しても掲載は 1 つのまま
	if _, err := uc.StartPromotion(ctx, "me", id); err != nil || repo.active != 1 {
		t.Errorf("idempotent start: active=%d err=%v", repo.active, err)
	}
	st, err = uc.StopPromotion(ctx, "me", id)
	if err != nil || st.Active || !st.CanStart {
		t.Fatalf("stop: %+v %v", st, err)
	}
}

func TestPromotionRules(t *testing.T) {
	ctx := context.Background()
	id := uuid.NewString()

	uc, _, _ := promoEnv("listed", false)
	if _, err := uc.StartPromotion(ctx, "other", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("someone else's item: %v", err)
	}
	if _, err := uc.StartPromotion(ctx, "nobody", id); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("unregistered: %v", err)
	}
	if _, err := uc.StartPromotion(ctx, "me", "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad id: %v", err)
	}

	for _, st := range []string{"standby", "sold", "suspended"} {
		uc, _, _ := promoEnv(st, false)
		if _, err := uc.StartPromotion(ctx, "me", id); !errors.Is(err, ErrNotListed) {
			t.Errorf("%s: %v", st, err)
		}
		s, _ := uc.Promotion(ctx, "me", id)
		if s.CanStart || s.Reason == nil || *s.Reason != "not_listed" {
			t.Errorf("%s status = %+v", st, s)
		}
	}
	uc, _, _ = promoEnv("listed", true)
	if _, err := uc.StartPromotion(ctx, "me", id); !errors.Is(err, ErrNotListed) {
		t.Errorf("hidden: %v", err)
	}

	// 上限
	uc, repo, _ := promoEnv("listed", false)
	repo.startErr = true
	repo.active = MaxActivePromotions
	if _, err := uc.StartPromotion(ctx, "me", id); !errors.Is(err, ErrLimitReached) {
		t.Errorf("limit: %v", err)
	}
	s, _ := uc.Promotion(ctx, "me", id)
	if s.CanStart || s.Reason == nil || *s.Reason != "limit_reached" {
		t.Errorf("limit status = %+v", s)
	}
}

func TestBuildStatusExpiredAndSold(t *testing.T) {
	now := time.Unix(100000, 0)
	p := Promotion{StartedAt: now.Add(-31 * 24 * time.Hour), EndsAt: now.Add(-time.Hour)}
	if st := buildStatus(now, PromotionTarget{Status: "listed"}, p, true, 0); st.Active || !st.CanStart {
		t.Errorf("expired must be startable again: %+v", st)
	}
	p = Promotion{StartedAt: now, EndsAt: now.Add(5 * time.Hour)}
	st := buildStatus(now, PromotionTarget{Status: "listed"}, p, true, 1)
	if !st.Active || *st.DaysLeft != 0 {
		t.Errorf("under a day: %+v", st)
	}
	if st := buildStatus(now, PromotionTarget{Status: "sold"}, p, true, 0); st.Active {
		t.Errorf("sold item must not be active: %+v", st)
	}
}

// 好みに近い行も、先頭が「写真なし」にならない（写真のある商品を先に。似ている順は保つ）
func TestPickupsPersonalRowPhotoFirst(t *testing.T) {
	personal := rows("shoes", 4)
	personal[0].ThumbnailPath = "" // SQL の順（似ている順）で先頭が写真なし
	secondID := personal[1].ID     // 並べ替えは同じ配列の中で行うので、先に控える
	repo := &fakeRepo{
		theme:    map[string][]ItemRow{"jacket": rows("jacket", 4), "coat": rows("coat", 4), "bag": rows("bag", 4)},
		personal: personal,
	}
	uc := newEnv(repo, nil,
		genre("jacket", "ジャケット", nil, nil, nil, nil, ip(9)),
		genre("coat", "コート", nil, nil, nil, nil, ip(8)),
		genre("bag", "バッグ", nil, nil, nil, nil, ip(7)))
	me, err := uc.Pickups(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	var items []Card
	for _, r := range me.Rows {
		if r.Kind == KindPersonal {
			items = r.Items
		}
	}
	if len(items) != 4 {
		t.Fatalf("personal items = %d", len(items))
	}
	for i, c := range items {
		if noPhoto := c.ThumbnailURL == nil; noPhoto != (i == 3) {
			t.Errorf("item %d: photo-less card must come last, thumbnail=%v", i, c.ThumbnailURL)
		}
	}
	if items[0].ID != secondID {
		t.Errorf("order of photo items must stay as is")
	}
}

// viewerSeekers は、見ている人として渡された ID を覚える（ホームの行の人数が本人を外して数えているかの確認用）。
type viewerSeekers struct {
	fakeSeekers
	got []uuid.UUID
}

func (v *viewerSeekers) CountSeekersForItemsExcluding(ctx context.Context, ids []uuid.UUID, viewer uuid.UUID) (map[uuid.UUID]int, error) {
	v.got = append(v.got, viewer)
	return v.fakeSeekers.CountSeekersForItemsExcluding(ctx, ids, viewer)
}

// ホームの行の「探している人」は、商品詳細・ホットと同じく見ている本人を数えない（2026-11-15。本人が探していると 1 人多く見えていた）。
// 未ログインのときは誰も外さない（uuid.Nil）。
func TestPickupsExcludeViewerFromCounts(t *testing.T) {
	me := uuid.New()
	for _, tc := range []struct {
		uid  string
		want uuid.UUID
	}{{"me", me}, {"", uuid.Nil}} {
		repo := &fakeRepo{theme: map[string][]ItemRow{"jacket": rows("jacket", 5)}}
		s := &viewerSeekers{fakeSeekers: fakeSeekers{}}
		uc := NewUsecase(repo, fakeRankings{people: []demand.DemandGenre{genre("jacket", "ジャケット", nil, nil, nil, nil, ip(9))}}, s, fakeUsers{"me": me}, fakeMedia{})
		if _, err := uc.Pickups(context.Background(), tc.uid); err != nil {
			t.Fatal(err)
		}
		if len(s.got) == 0 {
			t.Fatalf("uid %q: seekers were never counted", tc.uid)
		}
		for _, v := range s.got {
			if v != tc.want {
				t.Errorf("uid %q: viewer = %v, want %v", tc.uid, v, tc.want)
			}
		}
	}
}

// colorRepo は、色で絞ったときは black だけ、色なしのときは全部を返す（条件をゆるめたときの並び順の確認用）。
type colorRepo struct {
	*fakeRepo
	black, other []ItemRow
}

func (c *colorRepo) ThemeItems(ctx context.Context, q ThemeQuery) ([]ItemRow, error) {
	c.queries = append(c.queries, q)
	if q.Color != nil {
		return append([]ItemRow(nil), c.black...), nil
	}
	return append(append([]ItemRow(nil), c.other...), c.black...), nil
}

// 条件をゆるめて見つけた商品（紺）は、人数が多くても、細かい条件で見つかった商品（黒）より後ろ（2026-11-15。
// 「ブラックのジャケット」の行の先頭が紺のブルゾンになっていた）。同じ段の中では人数の多い順のまま。
func TestPickupsStrictMatchesFirst(t *testing.T) {
	black, other := rows("jacket", 2), rows("jacket", 3)
	repo := &colorRepo{fakeRepo: &fakeRepo{}, black: black, other: other}
	seekers := fakeSeekers{other[0].ID: 30, black[1].ID: 5}
	uc := NewUsecase(repo, fakeRankings{people: []demand.DemandGenre{genre("jacket", "ジャケット", sp("black"), sp("ブラック"), nil, nil, ip(9))}}, seekers, fakeUsers{}, fakeMedia{})
	uc.now = func() time.Time { return time.Unix(60*10, 0) }
	res, err := uc.Pickups(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("rows = %+v", res.Rows)
	}
	got := res.Rows[0].Items
	if len(got) != 5 {
		t.Fatalf("items = %d, want 5 (black 2 + other 3, no duplicates)", len(got))
	}
	if got[0].ID != black[1].ID || got[1].ID != black[0].ID {
		t.Errorf("black items must come first (more people first): %v %v", got[0].ID, got[1].ID)
	}
	if got[2].ID != other[0].ID {
		t.Errorf("among relaxed items, more people first: %v", got[2].ID)
	}
}

// PR の商品がもともと行の先頭にあるときは、時間で回す位置（2 番目）に下げない。
func TestPlacePRKeepsOrganicFront(t *testing.T) {
	items := rows("jacket", 3)
	pr := items[0]
	for _, bucket := range []int{0, 1} {
		out, id := placePR(items, []ItemRow{pr}, "jacket", map[uuid.UUID]bool{}, bucket)
		if id != pr.ID || out[0].ID != pr.ID || len(out) != 3 {
			t.Errorf("bucket %d: PR must stay first without duplicates: %v", bucket, out)
		}
	}
	// 行に入っていない PR は、今までどおり bucket で 1 番目・2 番目を回す
	other := rows("jacket", 1)[0]
	out, _ := placePR(items, []ItemRow{other}, "jacket", map[uuid.UUID]bool{}, 1)
	if out[1].ID != other.ID || len(out) != 4 {
		t.Errorf("new PR should go second on odd bucket: %v", out)
	}
}
