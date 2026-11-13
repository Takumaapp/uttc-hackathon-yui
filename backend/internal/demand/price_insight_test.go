package demand

import (
	"context"
	"math"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/user"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestLinearForecast(t *testing.T) {
	// y = x（0〜13）→ 傾き 1、次の 7 日は 14〜20
	ys := make([]float64, 14)
	for i := range ys {
		ys[i] = float64(i)
	}
	fc, slope, mean := linearForecast(ys, 7)
	if !near(slope, 1) || !near(mean, 6.5) || !near(fc[0], 14) || !near(fc[6], 20) {
		t.Errorf("rising: slope %v mean %v fc %v", slope, mean, fc)
	}
	// 減っていく線は 0 より下にしない
	down := []float64{10, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0, 0, 0, 0}
	fc, slope, _ = linearForecast(down, 7)
	for i, v := range fc {
		if v < 0 {
			t.Errorf("negative forecast day %d: %v", i, v)
		}
	}
	if fc[6] != 0 || slope >= 0 {
		t.Errorf("falling: slope %v fc %v", slope, fc)
	}
	// 平らなら横ばい。空なら 0
	fc, slope, _ = linearForecast([]float64{4, 4, 4, 4}, 2)
	if !near(slope, 0) || !near(fc[0], 4) {
		t.Errorf("flat: %v %v", slope, fc)
	}
	if fc, _, _ := linearForecast(nil, 3); len(fc) != 3 || fc[0] != 0 {
		t.Errorf("empty: %v", fc)
	}
}

func TestPercentileAndRounding(t *testing.T) {
	xs := []int{1000, 2000, 3000, 4000, 5000}
	if !near(percentile(xs, 0.25), 2000) || !near(percentile(xs, 0.5), 3000) || !near(percentile(xs, 0.1), 1400) {
		t.Errorf("percentile: %v %v %v", percentile(xs, 0.25), percentile(xs, 0.5), percentile(xs, 0.1))
	}
	if percentile([]int{4200}, 0.75) != 4200 || percentile(nil, 0.5) != 0 {
		t.Error("percentile edge")
	}
	cases := map[float64]int{4849: 4800, 4850: 4900, 9949: 9900, 12200: 12000, 12300: 12500, 100: 300, 0: 300}
	for in, want := range cases {
		if got := roundPrice(in); got != want {
			t.Errorf("roundPrice(%v) = %d, want %d", in, got, want)
		}
	}
	if reachCount(xs, 3000) != 3 || reachCount(xs, 3001) != 2 || reachCount(xs, 100) != 5 || reachCount(xs, 9000) != 0 {
		t.Error("reachCount")
	}
}

func TestStrategies(t *testing.T) {
	budgets := []int{3000, 4000, 5000, 6000, 7000}
	s := strategies(budgets, 0)
	if len(s) != 3 || s[0].Key != "fast" || s[0].Price != 4000 || s[1].Price != 5000 || s[2].Price != 6000 {
		t.Fatalf("strategies: %+v", s)
	}
	// 4000 円 → 4 人、5000 円 → 3 人、6000 円 → 2 人（少数）
	if *s[0].ReachPeople != 4 || *s[1].ReachPeople != 3 || s[2].ReachPeople != nil || s[2].ReachLabel != "少数" {
		t.Errorf("reach: %+v", s)
	}
	if s[0].Ease != "売れやすい" || s[1].Ease != "売れやすい" || s[2].Ease != "ふつう" {
		t.Errorf("ease: %s %s %s", s[0].Ease, s[1].Ease, s[2].Ease)
	}
	// ライバルが多いと 5% 下げる（4000→3800、5000→4750→4800、6000→5700）
	r := strategies(budgets, 5)
	if r[0].Price != 3800 || r[1].Price != 4800 || r[2].Price != 5700 {
		t.Errorf("rival discount: %+v", r)
	}
	// 予算がそろっていても、早く売る ≤ バランス ≤ 高めに粘る。早く売るは 10% 以上下、高めに粘るは最高予算より上にはしない
	same := strategies([]int{5000, 5000, 5000}, 0)
	if same[0].Price != 4500 || same[1].Price != 5000 || same[2].Price != 5000 {
		t.Errorf("same budgets: %+v", same)
	}
	// 百分位がバランスに近くても、高めに粘るは 10% 以上上（最高予算 15000 の範囲で）、早く売るは 10% 以上下
	close := strategies([]int{11500, 11800, 12000, 12200, 12500, 15000}, 0)
	if close[1].Price != 12000 || close[2].Price < 13200 || close[2].Price > 15000 || close[0].Price > 10800 {
		t.Errorf("close budgets: %+v", close)
	}
}

func TestPriceInsightK3(t *testing.T) {
	now := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC) // 日本時間 11/1 12:00
	price := 4000

	// 2 人：数も予算も見通しも出さない
	few := toPriceInsight(PriceInsightRaw{People: 2, Budgets: []int{3000, 5000}, Daily: map[string]int{"2026-11-01": 2}}, &price, now)
	if few.PeopleCount != nil || *few.PeopleLabel != "少数" || few.Budget.Available || few.Budget.Reason != "few_people" ||
		len(few.Budget.Points) != 0 || few.Budget.Entered != nil || few.Budget.Center != nil ||
		few.Outlook.Available || len(few.Outlook.Days) != 0 || len(few.Strategies) != 0 {
		t.Errorf("few people leaked: %+v", few)
	}
	// 5 人いても予算を入れたのが 2 人なら、予算・作戦は出さない（人数は出す）
	fewB := toPriceInsight(PriceInsightRaw{People: 5, Budgets: []int{3000, 5000}}, &price, now)
	if fewB.PeopleCount == nil || *fewB.PeopleCount != 5 || fewB.Budget.Available || fewB.Budget.Reason != "few_budgets" ||
		fewB.Budget.BudgetPeople != nil || len(fewB.Strategies) != 0 || !fewB.Outlook.Available {
		t.Errorf("few budgets: %+v", fewB)
	}

	raw := PriceInsightRaw{
		People:  8,
		Budgets: []int{7000, 3000, 4000, 5000, 6000, 4500}, // 並びは Go でそろえる
		Daily:   map[string]int{"2026-11-01": 5, "2026-10-31": 2, "2026-10-19": 3, "2026-10-18": 9},
		Rivals:  2, RivalMedian: 5250,
	}
	got := toPriceInsight(raw, &price, now)
	if !got.Budget.Available || *got.Budget.BudgetPeople != 6 || *got.Budget.Center != 5000 || len(got.Strategies) != 3 {
		t.Fatalf("insight: %+v", got.Budget)
	}
	// ¥4,000 なら 5 人（4000 以上の予算）
	if e := got.Budget.Entered; e == nil || e.Price != 4000 || e.People == nil || *e.People != 5 || e.Label != "5人" {
		t.Errorf("entered: %+v", got.Budget.Entered)
	}
	// グラフの点：1〜2 人は数を出さない
	for _, p := range got.Budget.Points {
		if p.People != nil && *p.People > 0 && *p.People < 3 {
			t.Errorf("point leaks small count: %+v", p)
		}
		if p.People == nil && p.Label != "少数" {
			t.Errorf("hidden point label: %+v", p)
		}
		if p.Price < 300 {
			t.Errorf("point below min price: %+v", p)
		}
	}
	// 見通し：14 日（10/19〜11/1）。10/18 は範囲の外。2 人の日は「少数」
	o := got.Outlook
	if !o.Available || len(o.Days) != 14 || o.Days[0].Date != "2026-10-19" || o.Days[13].Date != "2026-11-01" ||
		len(o.Forecast) != 7 || o.Forecast[0].Date != "2026-11-02" {
		t.Fatalf("outlook days: %+v", o)
	}
	if *o.Days[13].People != 5 || o.Days[12].People != nil || o.Days[12].Label != "少数" || *o.Days[1].People != 0 {
		t.Errorf("day masking: %+v %+v %+v", o.Days[13], o.Days[12], o.Days[1])
	}
	for _, f := range o.Forecast {
		if f.Value == nil || *f.Value < 0 || (f.People != nil && *f.People > 0 && *f.People < 3) {
			t.Errorf("forecast point: %+v", f)
		}
	}
	if o.Note == "" || o.Summary == "" {
		t.Error("outlook note/summary")
	}
	if got.Rivals.Count != 2 || *got.Rivals.PriceMedian != 5300 {
		t.Errorf("rivals: %+v", got.Rivals)
	}
	// 0 人の条件：ラベルなし・すべて出さない
	zero := toPriceInsight(PriceInsightRaw{}, nil, now)
	if zero.PeopleLabel != nil || zero.Rivals.PriceMedian != nil || zero.Strategies == nil {
		t.Errorf("zero: %+v", zero)
	}
}

// 本物の DB で、価格のグラフの 3 つの SQL が動くか（TEST_DATABASE_URL があるときだけ）。
// 作った行は最後に消す。
func TestPriceInsightOnDB(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var ids []uuid.UUID
	for range 4 {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, 'pi') RETURNING id`,
			"dbtest-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM search_events WHERE user_id = ANY($1)`, ids)
		_, _ = pool.Exec(ctx, `DELETE FROM items WHERE seller_id = ANY($1)`, ids)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, ids)
	})
	// ほかのデータと混ざるので、前後の差で確かめる
	repo := NewRepository(pool)
	var color string
	if err := pool.QueryRow(ctx, `SELECT code FROM colors ORDER BY code LIMIT 1`).Scan(&color); err != nil {
		t.Fatal(err)
	}
	cond := SeekerCondition{CategoryCode: "jacket", ColorCode: &color, GenderTarget: "unisex"}
	me := ids[3]
	before, err := repo.PriceInsightData(ctx, cond, me, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	// 3 人が予算つきで探す（1 人は見ただけ → 数えない）。自分（me）の検索も数えない
	for i, u := range ids {
		typ := "filtered_search"
		if i == 2 {
			typ = "view"
		}
		if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes, price_min, price_max)
			VALUES ($1, $2, 'jacket', ARRAY[$3]::text[], 3000, 5000)`, u, typ, color); err != nil {
			t.Fatal(err)
		}
	}
	// 自分の出品はライバルに数えない。ほかの人の出品は数える
	for _, u := range []uuid.UUID{ids[0], me} {
		if _, err := pool.Exec(ctx, `INSERT INTO items (seller_id, status, title, category_code, color_code, condition, price, shipping_method, listed_at)
			VALUES ($1, 'listed', 'pi', 'jacket', $2, 3, 4200, 'postal', now())`, u, color); err != nil {
			t.Fatal(err)
		}
	}
	after, err := repo.PriceInsightData(ctx, cond, me, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	if after.People-before.People != 2 || len(after.Budgets)-len(before.Budgets) != 2 || after.Rivals-before.Rivals != 1 {
		t.Errorf("before %+v after %+v", before, after)
	}
	today := time.Now().In(jst).Format(time.DateOnly)
	if after.Daily[today]-before.Daily[today] != 2 {
		t.Errorf("daily today: before %d after %d", before.Daily[today], after.Daily[today])
	}
}

// 需要チェックの「売りどき」の増減は、見張り・出品の分析と同じきまり（WeekTrend）になる
func TestOutlookTrendUsesWeekTrend(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, jst)
	for _, c := range []struct {
		people, before int
		want           string
	}{{19, 13, "up"}, {19, 18, "flat"}, {10, 20, "down"}, {4, 1, ""}} {
		o := buildOutlook(PriceInsightRaw{People: c.people, PeopleBefore: c.before, Daily: map[string]int{}}, now)
		if o.Trend != c.want {
			t.Errorf("outlook trend(%d,%d) = %q, want %q", c.people, c.before, o.Trend, c.want)
		}
	}
}

// 商品詳細：itemId があるときは、出品者と見ている人の両方を外して数える（商品の札と同じ人数にする）。
type fakeItemInsight struct{ exclude, also uuid.UUID }

func (f *fakeItemInsight) PriceInsightData(_ context.Context, _ SeekerCondition, exclude, also uuid.UUID) (PriceInsightRaw, error) {
	f.exclude, f.also = exclude, also
	return PriceInsightRaw{}, nil
}

func (f *fakeItemInsight) ItemSeller(_ context.Context, _ uuid.UUID) (uuid.UUID, bool, error) {
	return f.seller(), true, nil
}

var fakeSeller = uuid.New()

func (f *fakeItemInsight) seller() uuid.UUID { return fakeSeller }

func TestPriceInsightForItemExcludesSellerAndViewer(t *testing.T) {
	viewer := newUser("hanako", nil, user.GenderFemale, false)
	uc := NewUsecase(nil, fakeUsers{viewer.ID: viewer})
	f := &fakeItemInsight{}
	uc.insight = f
	uc.sellers = f
	if _, err := uc.PriceInsightForItem(context.Background(), "uid-hanako", uuid.New(), SeekerCondition{CategoryCode: "jacket", GenderTarget: "mens"}, nil); err != nil {
		t.Fatal(err)
	}
	if f.exclude != fakeSeller {
		t.Errorf("外すのは出品者: got %v", f.exclude)
	}
	if f.also != viewer.ID {
		t.Errorf("見ている人も外す: got %v", f.also)
	}
	if _, err := uc.PriceInsight(context.Background(), "uid-hanako", SeekerCondition{CategoryCode: "jacket", GenderTarget: "mens"}, nil); err != nil {
		t.Fatal(err)
	}
	if f.exclude != viewer.ID {
		t.Errorf("itemId なしは見ている人を外す: got %v", f.exclude)
	}
}
