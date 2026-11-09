package demand

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/notification"
)

func ip(n int) *int { return &n }

func TestDecidePriceHint(t *testing.T) {
	budgets := func(v, n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = v
		}
		return out
	}
	cases := []struct {
		name string
		f    PriceHintFacts
		want int // 0 なら提案しない
	}{
		{"探している人が 2 人なら出さない", PriceHintFacts{Price: 14800, People: 2, Budgets: budgets(12000, 5)}, 0},
		{"予算の人が 2 人だけなら予算は使えない", PriceHintFacts{Price: 14800, People: 9, Budgets: budgets(12000, 2)}, 0},
		{"価格が予算の中心の 10% 未満の上なら出さない", PriceHintFacts{Price: 13000, People: 9, Budgets: budgets(12000, 5)}, 0},
		{"ちょうど 10% 高ければ出す", PriceHintFacts{Price: 13200, People: 9, Budgets: budgets(12000, 5)}, 12000},
		{"1 回に下げるのは 15% まで（14,800 の 85% は 12,580 → 12,600）", PriceHintFacts{Price: 14800, People: 14, Budgets: budgets(9000, 5)}, 12600},
		{"相場だけ（似た出品 3 件以上）でも出す", PriceHintFacts{Price: 15000, People: 5, Rivals: 3, RivalMedian: 13000}, 13000},
		{"似た出品が 2 件なら相場は使えない", PriceHintFacts{Price: 15000, People: 5, Rivals: 2, RivalMedian: 9000}, 0},
		{"両方高いときは、下げ幅の小さいほう（高い基準）に向かう", PriceHintFacts{Price: 20000, People: 5, Budgets: budgets(15000, 4), Rivals: 4, RivalMedian: 17000}, 17000},
		{"「〇円まで」の下限より下にはしない", PriceHintFacts{Price: 14800, People: 14, Budgets: budgets(9000, 5), NegotiationMin: ip(13500)}, 13500},
		{"下限のせいでほとんど下がらないなら出さない", PriceHintFacts{Price: 14800, People: 14, Budgets: budgets(9000, 5), NegotiationMin: ip(14750)}, 0},
		{"400 円は 85% が 340 円 → 400 円で下がらないので出さない", PriceHintFacts{Price: 400, People: 9, Budgets: budgets(100, 5)}, 0},
		{"最低価格では出さない", PriceHintFacts{Price: 300, People: 9, Budgets: budgets(100, 5)}, 0},
		{"予算の中心は 500 円単位に丸める（11,800 → 12,000。15,000 の 85% は 12,750 → 12,800）", PriceHintFacts{Price: 15000, People: 5, Budgets: budgets(11800, 4)}, 12800},
	}
	for _, c := range cases {
		got, ok := decidePriceHint(c.f)
		if c.want == 0 {
			if ok {
				t.Errorf("%s: 提案が出た %+v", c.name, got)
			}
			continue
		}
		if !ok || got.SuggestedPrice != c.want {
			t.Errorf("%s: got %+v ok=%v, want %d", c.name, got, ok, c.want)
			continue
		}
		if got.SuggestedPrice%100 != 0 || got.SuggestedPrice < 300 || got.SuggestedPrice >= got.CurrentPrice {
			t.Errorf("%s: 提案の値が不正 %d", c.name, got.SuggestedPrice)
		}
		if got.SuggestedPrice*100 < got.CurrentPrice*85 {
			t.Errorf("%s: 15%% を超えて下げている %d → %d", c.name, got.CurrentPrice, got.SuggestedPrice)
		}
	}
}

func TestPriceHintFloorNeverExceedsCap(t *testing.T) {
	for p := 300; p < 40000; p += 7 {
		f := priceHintFloor(p)
		if f*100 < p*85 {
			t.Fatalf("floor(%d) = %d is below 85%%", p, f)
		}
	}
}

func TestBuildPriceHintNotices(t *testing.T) {
	a := uuid.New()
	i1, i2 := uuid.New(), uuid.New()
	day := time.Date(2026, 11, 8, 0, 0, 0, 0, jst)
	c := 12000
	ns := buildPriceHintNotices([]HintNotice{
		{Item: PriceHintItem{ID: i1, SellerID: a, Title: "ブラックのレザーライダースジャケット"}, Hint: PriceHint{CurrentPrice: 14800, SuggestedPrice: 12800, PeopleCount: 14, BudgetCenter: &c}},
		{Item: PriceHintItem{ID: i2, SellerID: a, Title: "別の服"}, Hint: PriceHint{CurrentPrice: 9000, SuggestedPrice: 8000, PeopleCount: 4, BudgetCenter: &c}},
	}, day)
	if len(ns) != 1 {
		t.Fatalf("1 人 1 件のはず: %d", len(ns))
	}
	n := ns[0]
	if n.LinkPath != "/items/"+i1.String() || n.DedupeKey != "day:2026-11-08" {
		t.Errorf("notice = %+v", n)
	}
	if !strings.Contains(n.Title, "探している人は14人") || !strings.Contains(n.Title, "予算の中心は¥12,000です") || !strings.Contains(n.Title, "¥12,800にすると届きやすくなります") {
		t.Errorf("title = %q", n.Title)
	}
	if len([]rune(n.Title)) > 100 {
		t.Errorf("title too long: %d", len([]rune(n.Title)))
	}
}

func TestWatchTrendAndNotices(t *testing.T) {
	str := func(p *string) string {
		if p == nil {
			return "nil"
		}
		return *p
	}
	for _, c := range []struct {
		now, before int
		want        string
	}{{2, 9, "down"}, {4, 1, "nil"}, {5, 1, "up"}, {12, 10, "up"}, {10, 10, "flat"}, {8, 10, "down"}} {
		if got := str(watchTrend(c.now, c.before)); got != c.want {
			t.Errorf("trend(%d,%d) = %s, want %s", c.now, c.before, got, c.want)
		}
	}
	a, b := uuid.New(), uuid.New()
	w1, w2 := uuid.New(), uuid.New()
	day := time.Date(2026, 11, 8, 0, 0, 0, 0, jst)
	ns, ids := buildWatchNotices([]WatchCandidate{
		{ID: w1, UserID: a, CategoryName: "ジャケット", ColorName: "ブラック", PeopleNow: 14, PeopleBefore: 9},
		{ID: w2, UserID: b, CategoryName: "デニム", PeopleNow: 4, PeopleBefore: 3}, // +33%：増えていない
	}, day)
	if len(ns) != 1 || len(ids) != 1 || ids[0] != w1 {
		t.Fatalf("notices = %d ids = %v", len(ns), ids)
	}
	if ns[0].Title != "撮っておいたブラックのジャケット、探す人が先週の1.6倍（14人）。いまが売りどきです" || ns[0].LinkPath != "/check/watch/"+w1.String() {
		t.Errorf("notice = %+v", ns[0])
	}
	ns, _ = buildWatchNotices([]WatchCandidate{{ID: w1, UserID: a, CategoryName: "ジャケット", PeopleNow: 6, PeopleBefore: 1}}, day)
	if !strings.Contains(ns[0].Title, "少数から6人に増えました") {
		t.Errorf("title = %q", ns[0].Title)
	}
	for _, c := range []struct {
		n, b int
		want string
	}{{3, 2, "1.5"}, {6, 3, "2"}, {14, 9, "1.6"}} {
		if got := ratioText(c.n, c.b); got != c.want {
			t.Errorf("ratio(%d,%d) = %s want %s", c.n, c.b, got, c.want)
		}
	}
}

// TestDBWatchAndPriceHint は本物の DB で、見張りの保存（20 件まで）・増えの通知・値下げ提案・1 日 1 件・14 日 1 回・「このままにする」を確かめる。
func TestDBWatchAndPriceHint(t *testing.T) {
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
	users := seedUsers(t, pool, 9) // 0: 出品者、1: 見張る人、2〜8: 探している人
	seller, watcher, seekers := users[0], users[1], users[2:]
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM notifications WHERE user_id = ANY($1)`, users)
		_, _ = pool.Exec(bg, `DELETE FROM closet_watches WHERE user_id = ANY($1)`, users)
		_, _ = pool.Exec(bg, `DELETE FROM item_media WHERE owner_id = ANY($1)`, users)
		_, _ = pool.Exec(bg, `DELETE FROM items WHERE seller_id = ANY($1)`, users)
	})
	repo := NewRepository(pool)
	u := NewUsecase(repo, nil)
	u.UseSeekers(repo)
	u.UseSellTiming(notification.NewWriter(pool))

	// 7 人が（予算 8,000〜10,000 円で）探している
	for _, s := range seekers {
		if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes, gender_target, height_bucket, height_source, price_min, price_max)
			VALUES ($1, 'filtered_search', 'skirt', '{gold}', 'womens', 230, 'filter', 8000, 10000)`, s); err != nil {
			t.Fatal(err)
		}
	}
	notifCount := func(user uuid.UUID, typ string) int {
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND type = $2`, user, typ).Scan(&n)
		return n
	}

	// ---- 値下げ提案 ----
	var item uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO items (seller_id, status, title, category_code, color_code, gender_target, condition, price, shipping_method,
		                   listed_at, fit_height_min, fit_height_max, fit_height_source, price_negotiation, price_negotiation_min)
		VALUES ($1, 'listed', 'テストの金のスカート', 'skirt', 'gold', 'womens', 3, 20000, 'postal', now() - interval '6 days', 228, 230, 'seller', 'ok', 16000)
		RETURNING id`, seller).Scan(&item); err != nil {
		t.Fatal(err)
	}
	// 出品して 5 日たっていなければ候補にならない
	var young uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO items (seller_id, status, title, category_code, color_code, gender_target, condition, price, shipping_method, listed_at, fit_height_min, fit_height_max, fit_height_source)
		VALUES ($1, 'listed', 'まだ新しい', 'skirt', 'gold', 'womens', 3, 20000, 'postal', now() - interval '2 days', 228, 230, 'seller')
		RETURNING id`, seller).Scan(&young); err != nil {
		t.Fatal(err)
	}
	cands, err := repo.PriceHintCandidates(ctx, time.Now().Add(-time.Hour), "k", 5000)
	if err != nil {
		t.Fatal(err)
	}
	has := func(list []PriceHintItem, id uuid.UUID) bool {
		for _, c := range list {
			if c.ID == id {
				return true
			}
		}
		return false
	}
	if !has(cands, item) || has(cands, young) {
		t.Fatalf("candidates: old=%v young=%v", has(cands, item), has(cands, young))
	}
	if got := u.sendPriceHints(ctx, time.Now()); got < 1 {
		t.Fatalf("sent = %d", got)
	}
	if notifCount(seller, "price_hint") != 1 {
		t.Fatalf("price_hint = %d, want 1", notifCount(seller, "price_hint"))
	}
	var title string
	var suggested int
	_ = pool.QueryRow(ctx, `SELECT title, (payload->>'suggestedPrice')::int FROM notifications WHERE user_id = $1 AND type = 'price_hint'`, seller).Scan(&title, &suggested)
	// 20,000 の 85% は 17,000（予算の中心は 9,000 だが、1 回に下げるのは 15% まで。下限 16,000 より上）
	if suggested != 17000 || !strings.Contains(title, "予算の中心は¥9,000です") {
		t.Errorf("suggested = %d title = %q", suggested, title)
	}
	// 同じ日にもう一度回しても増えない（1 日 1 件・14 日 1 回）
	u.sendPriceHints(ctx, time.Now())
	if notifCount(seller, "price_hint") != 1 {
		t.Errorf("second run = %d", notifCount(seller, "price_hint"))
	}
	next, _ := repo.PriceHintCandidates(ctx, time.Now().Add(48*time.Hour), "k", 5000)
	if has(next, item) {
		t.Error("item hinted within 14 days is still a candidate")
	}
	// カードは通知のあとでも出せる。「このままにする」で 14 日は出ない
	if _, ok, _ := repo.OwnPriceHintItem(ctx, item, seller); !ok {
		t.Error("card item should be available")
	}
	if _, ok, _ := repo.OwnPriceHintItem(ctx, item, watcher); ok {
		t.Error("other user must not get the card item")
	}
	if done, err := repo.DismissPriceHint(ctx, item, watcher); err != nil || done {
		t.Errorf("dismiss by other user = %v %v", done, err)
	}
	if done, err := repo.DismissPriceHint(ctx, item, seller); err != nil || !done {
		t.Errorf("dismiss = %v %v", done, err)
	}
	if _, ok, _ := repo.OwnPriceHintItem(ctx, item, seller); ok {
		t.Error("dismissed item still shows the card")
	}

	// ---- 見張り ----
	media := func() uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO item_media (owner_id, media_type, storage_path, content_type, size_bytes, upload_status)
			VALUES ($1, 'photo', $2, 'image/jpeg', 100, 'uploaded') RETURNING id`, watcher, "dbtest/"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	color := "gold"
	in := WatchInput{Category: "skirt", Color: &color, Gender: "womens"}
	m1 := media()
	id, ok, err := repo.SaveWatch(ctx, watcher, in, m1, ip(228), ip(230), 7)
	if err != nil || !ok {
		t.Fatalf("save watch: %v %v", ok, err)
	}
	if again, ok, _ := repo.SaveWatch(ctx, watcher, in, m1, ip(228), ip(230), 7); !ok || again != id {
		t.Errorf("same photo must update the same watch: %v %v", again, ok)
	}
	if own, _ := repo.OwnedPhoto(ctx, m1, seller); own {
		t.Error("photo of another user must not be usable")
	}
	counts, _ := repo.WatchCounts(ctx, []uuid.UUID{id})
	if counts[id].Now < 7 {
		t.Fatalf("watch count now = %d", counts[id].Now)
	}
	// 20 件まで
	for i := 1; i < maxWatches; i++ {
		if _, ok, err := repo.SaveWatch(ctx, watcher, in, media(), ip(228), ip(230), 0); err != nil || !ok {
			t.Fatalf("watch %d: %v %v", i, ok, err)
		}
	}
	if _, ok, _ := repo.SaveWatch(ctx, watcher, in, media(), ip(228), ip(230), 0); ok {
		t.Error("21st watch must be refused")
	}
	if _, ok, _ := repo.SaveWatch(ctx, watcher, in, m1, ip(228), ip(230), 0); !ok {
		t.Error("re-saving an existing watch at the limit must still work")
	}
	// 7 人が探している（7 日前はいない）→ 少数から 7 人への増え。20 件のうち、通知は 1 人 1 件
	if got := u.sendWatchAlerts(ctx, time.Now()); got < 1 {
		t.Fatalf("watch alerts = %d", got)
	}
	if notifCount(watcher, "closet_watch") != 1 {
		t.Fatalf("closet_watch = %d, want 1 (1 人 1 日 1 件)", notifCount(watcher, "closet_watch"))
	}
	var alerted int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM closet_watches WHERE user_id = $1 AND last_alerted_at IS NOT NULL`, watcher).Scan(&alerted)
	if alerted != 1 {
		t.Errorf("alerted watches = %d, want 1", alerted)
	}
	u.sendWatchAlerts(ctx, time.Now())
	if notifCount(watcher, "closet_watch") != 1 {
		t.Errorf("second run = %d", notifCount(watcher, "closet_watch"))
	}
	// きょう届いた人は（売りどき・値下げ提案と合わせて 1 日 1 件なので）見張りの候補から外れる
	cs, _ := repo.WatchAlertCandidates(ctx, time.Now().Add(-time.Hour), 5000)
	for _, c := range cs {
		if c.UserID == watcher {
			t.Error("user with today's notification is still a watch candidate")
		}
	}
	// お知らせをオフにした人には送らない
	if _, err := pool.Exec(ctx, `UPDATE users SET notification_frequency = 'off' WHERE id = $1`, watcher); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `DELETE FROM notifications WHERE user_id = $1`, watcher)
	_, _ = pool.Exec(ctx, `UPDATE closet_watches SET last_alerted_at = NULL WHERE user_id = $1`, watcher)
	cs, _ = repo.WatchAlertCandidates(ctx, time.Now().Add(-time.Hour), 5000)
	for _, c := range cs {
		if c.UserID == watcher {
			t.Error("notification_frequency off must be skipped")
		}
	}
	if done, _ := repo.DeleteWatch(ctx, id, seller); done {
		t.Error("other user deleted my watch")
	}
	if done, _ := repo.DeleteWatch(ctx, id, watcher); !done {
		t.Error("delete failed")
	}
}
