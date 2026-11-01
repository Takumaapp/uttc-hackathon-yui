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

func TestSellTimingRise(t *testing.T) {
	cases := []struct {
		now, before int
		want        bool
	}{
		{2, 0, false},  // いまが少数なら知らせない
		{4, 0, false},  // 0 → 4 はまだ「はっきり」ではない
		{5, 0, true},   // 少数 → 5 人
		{5, 2, true},   // 少数 → 5 人
		{4, 3, false},  // +33%
		{5, 3, true},   // +67%
		{6, 4, true},   // +50% ちょうど
		{7, 5, false},  // +40%
		{30, 20, true}, // +50%
		{20, 20, false},
	}
	for _, c := range cases {
		if got := sellTimingRise(c.now, c.before); got != c.want {
			t.Errorf("rise(%d, %d) = %v, want %v", c.now, c.before, got, c.want)
		}
	}
}

func TestBuildSellTimingNoticesOnePerUser(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	item1, item2, item3 := uuid.New(), uuid.New(), uuid.New()
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, jst)
	ns := buildSellTimingNotices([]SellTimingCandidate{
		{OwnerID: a, ItemID: item1, Title: "黒のジャケット", PeopleNow: 6, PeopleBefore: 2},
		{OwnerID: a, ItemID: item2, Title: "白のシャツ", PeopleNow: 9, PeopleBefore: 4}, // a の中でいちばん多い
		{OwnerID: b, ItemID: item3, Title: "デニム", PeopleNow: 3, PeopleBefore: 3},   // 増えていない
	}, day)
	if len(ns) != 1 {
		t.Fatalf("notices = %d, want 1", len(ns))
	}
	n := ns[0]
	if n.UserID != a || n.LinkPath != "/relist/"+item2.String() || n.DedupeKey != "day:2026-11-01" {
		t.Errorf("notice = %+v", n)
	}
	if n.Title != "前に買った『白のシャツ』、いま 9人が探しています。売りどきかも" || !strings.HasPrefix(n.Body, "1週間前は4人でした") {
		t.Errorf("text = %q / %q", n.Title, n.Body)
	}
	// 1 週間前が 1〜2 人なら「少数」と書く（k = 3）
	ns = buildSellTimingNotices([]SellTimingCandidate{{OwnerID: a, ItemID: item1, Title: "x", PeopleNow: 5, PeopleBefore: 2}}, day)
	if !strings.HasPrefix(ns[0].Body, "1週間前は少数でした") {
		t.Errorf("body = %q", ns[0].Body)
	}
}

// fakeSellRepo は Repository の偽物に売りどきの候補を足したもの（ほかのメソッドは呼ばない）。
type fakeSellRepo struct {
	Repository
	cands []SellTimingCandidate
}

func (f fakeSellRepo) SellTimingCandidates(context.Context, time.Time, int) ([]SellTimingCandidate, error) {
	return f.cands, nil
}

type fakeEachNotifier struct{ got []notification.New }

func (f *fakeEachNotifier) NotifyEach(_ context.Context, typ string, ns []notification.New) (int, error) {
	if typ != notification.TypeSellTiming {
		return 0, nil
	}
	f.got = append(f.got, ns...)
	return len(ns), nil
}

func TestSendSellTimingAlerts(t *testing.T) {
	n := &fakeEachNotifier{}
	u := NewUsecase(fakeSellRepo{cands: []SellTimingCandidate{
		{OwnerID: uuid.New(), ItemID: uuid.New(), Title: "a", PeopleNow: 8, PeopleBefore: 1},
		{OwnerID: uuid.New(), ItemID: uuid.New(), Title: "b", PeopleNow: 2, PeopleBefore: 0},
	}}, nil)
	if got := u.sendSellTimingAlerts(context.Background(), time.Now()); got != 0 {
		t.Errorf("without notifier = %d", got)
	}
	u.UseSellTiming(n)
	if got := u.sendSellTimingAlerts(context.Background(), time.Now()); got != 1 || len(n.got) != 1 {
		t.Errorf("sent = %d (%d)", got, len(n.got))
	}
}

// TestDBSellTimingAndOwnedSeekers は本物の DB で、人数の数え方（7 日ずらし・持ち主を数えない）とジョブからの送り方を確かめる。
// 手元の DB のほかのデータが入っても崩れないよう、人数は「足す前との差」で見る。
func TestDBSellTimingAndOwnedSeekers(t *testing.T) {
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
	users := seedUsers(t, pool, 8) // 0: 出品者、1: 買った人、2〜7: 探している人
	seller, buyer, seekers := users[0], users[1], users[2:]
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM notifications WHERE user_id = ANY($1)`, users)
		_, _ = pool.Exec(bg, `DELETE FROM search_events WHERE user_id = ANY($1)`, users)
		_, _ = pool.Exec(bg, `DELETE FROM transactions WHERE buyer_id = ANY($1)`, users)
		_, _ = pool.Exec(bg, `DELETE FROM items WHERE seller_id = ANY($1)`, users)
	})
	var item uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO items (seller_id, status, title, category_code, color_code, gender_target, condition, price, shipping_method,
		                   listed_at, sold_at, fit_height_min, fit_height_max, fit_height_source)
		VALUES ($1, 'sold', 'テストのスカート', 'skirt', 'gold', 'womens', 3, 3000, 'postal', now(), now(), 228, 230, 'seller')
		RETURNING id`, seller).Scan(&item); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO transactions (item_id, buyer_id, seller_id, price, shipping_method, status, shipped_at, received_at, completed_at)
		VALUES ($1, $2, $3, 3000, 'postal', 'completed', now(), now(), now())`, item, buyer, seller); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(pool)
	find := func() SellTimingCandidate {
		t.Helper()
		cands, err := repo.SellTimingCandidates(ctx, time.Now().Add(-time.Hour), 500)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cands {
			if c.ItemID == item {
				return c
			}
		}
		t.Fatal("item is not a candidate")
		return SellTimingCandidate{}
	}
	base := find()
	if base.OwnerID != buyer {
		t.Fatalf("owner = %v", base.OwnerID)
	}

	// 6 人がいま探し、そのうち 1 人は 10 日前にも探した。買った本人の検索は数えない
	add := func(who uuid.UUID, ago string) {
		if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes, gender_target, height_bucket, height_source, created_at)
			VALUES ($1, 'filtered_search', 'skirt', '{gold}', 'womens', 230, 'filter', now() - $2::interval)`, who, ago); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range seekers {
		add(s, "1 hour")
	}
	add(seekers[0], "10 days")
	add(buyer, "1 hour")
	got := find()
	if got.PeopleNow-base.PeopleNow != 6 || got.PeopleBefore-base.PeopleBefore != 1 {
		t.Errorf("now %d→%d, before %d→%d", base.PeopleNow, got.PeopleNow, base.PeopleBefore, got.PeopleBefore)
	}
	owned, err := repo.CountSeekersForOwnedItems(ctx, []uuid.UUID{item}, buyer)
	if err != nil || owned[item] != got.PeopleNow {
		t.Errorf("owned seekers = %d (%v), want %d", owned[item], err, got.PeopleNow)
	}
	all, _ := repo.CountSeekersForOwnedItems(ctx, []uuid.UUID{item}, uuid.Nil)
	if all[item] != owned[item]+1 {
		t.Errorf("with owner = %d, without = %d (owner must not count)", all[item], owned[item])
	}

	// ジョブ：きまりに合えば 1 件。同じ日にもう一度回しても増えない
	u := NewUsecase(repo, nil)
	u.UseSellTiming(notification.NewWriter(pool))
	if _, err := u.RefreshSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND type = 'sell_timing'`, buyer).Scan(&n)
		return n
	}
	want := 0
	if sellTimingRise(got.PeopleNow, got.PeopleBefore) {
		want = 1
	}
	if count() != want {
		t.Fatalf("alerts = %d, want %d (now %d, before %d)", count(), want, got.PeopleNow, got.PeopleBefore)
	}
	u.sendSellTimingAlerts(ctx, time.Now()) // 同じ日にもう一度（集計回は 1 秒に 1 回しか作れないので、送る部分だけ）
	if count() != want {
		t.Errorf("second run alerts = %d, want %d", count(), want)
	}
	if want == 1 {
		// 14 日以内に知らせた服は、次の日でも候補から外れる
		cands, _ := repo.SellTimingCandidates(ctx, time.Now().Add(48*time.Hour), 500)
		for _, c := range cands {
			if c.ItemID == item {
				t.Error("item alerted within 14 days is still a candidate")
			}
		}
	}
}
