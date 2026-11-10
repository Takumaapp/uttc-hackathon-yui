package insight

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/insight/

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/demand"
)

type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}

type fakeSeekers struct{ now, before int }

func (f fakeSeekers) CountSeekersForItems(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	m := map[uuid.UUID]int{}
	for _, id := range ids {
		m[id] = f.now
	}
	return m, nil
}

func (f fakeSeekers) CountSeekersForItemsBefore(_ context.Context, ids []uuid.UUID, _ int) (map[uuid.UUID]int, error) {
	m := map[uuid.UUID]int{}
	for _, id := range ids {
		m[id] = f.before
	}
	return m, nil
}

type fakeInsighter struct{ center *int }

func (f fakeInsighter) PriceInsight(_ context.Context, _ string, _ demand.SeekerCondition, _ *int) (demand.PriceInsight, error) {
	return demand.PriceInsight{Budget: demand.BudgetReach{Center: f.center}}, nil
}

type fakeStore struct{}

func (fakeStore) PublicURL(k string) string { return "https://cdn.example/" + k }

func TestInsightDB(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	mk := func(name string) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, 'テスト') RETURNING id`,
			"insight-"+name+"-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	seller, other, v1, v2 := mk("seller"), mk("other"), mk("v1"), mk("v2")
	mark := "ins-" + uuid.NewString()[:8]
	var itemID, standbyID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO items (seller_id, status, title, category_code, condition, price, shipping_method, listed_at, reference_price, reference_price_at)
		VALUES ($1, 'listed', $2, 'jacket', 3, 4000, 'postal', '2026-10-01T00:00:00Z', 10000, now()) RETURNING id`, seller, mark).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO items (seller_id, status, title, category_code, condition) VALUES ($1, 'standby', $2, 'jacket', 3) RETURNING id`,
		seller, mark+"-standby").Scan(&standbyID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM items WHERE title LIKE $1`, mark+"%")
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = ANY($1)`, []uuid.UUID{seller, other, v1, v2})
	})

	// 「いま」は 2026-11-02 12:00 JST に固定。14 日の窓は 10/20〜11/02（日本時間）。
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, jst)
	// v1：11/02 00:30 JST（今日の最初の分。UTC では 11/01）に見た。フィードだけで見た行（last_viewed_at = -infinity）。
	// v2：10/19 23:59 JST（窓の外）に見た → 数えない。出品者本人の閲覧は数えない。
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO item_views (item_id, user_id, first_viewed_at, last_viewed_at) VALUES ($1, $2, '2026-11-02T00:30:00+09:00', '-infinity')`, []any{itemID, v1}},
		{`INSERT INTO item_views (item_id, user_id, first_viewed_at, last_viewed_at) VALUES ($1, $2, '2026-10-19T23:59:00+09:00', '2026-10-19T23:59:00+09:00')`, []any{itemID, v2}},
		{`INSERT INTO item_views (item_id, user_id, first_viewed_at, last_viewed_at) VALUES ($1, $2, '2026-11-01T10:00:00+09:00', '2026-11-01T10:00:00+09:00')`, []any{itemID, seller}},
		{`INSERT INTO item_views (item_id, user_id, first_viewed_at, last_viewed_at) VALUES ($1, $2, '2026-10-21T10:00:00+09:00', '2026-10-21T10:00:00+09:00')`, []any{itemID, other}},
		{`INSERT INTO likes (user_id, item_id, created_at) VALUES ($1, $2, '2026-11-01T23:59:59+09:00')`, []any{v1, itemID}},
		{`INSERT INTO item_saves (user_id, item_id, created_at) VALUES ($1, $2, '2026-10-28T09:00:00+09:00')`, []any{v1, itemID}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}

	center := 5000
	uc := NewUsecase(NewRepository(pool), fakeUsers{"seller": seller, "other": other}, fakeSeekers{now: 5, before: 1}, fakeInsighter{center: &center}, fakeStore{})
	uc.now = func() time.Time { return now }

	got, err := uc.Item(ctx, "seller", itemID.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Days) != 14 || got.Days[0].Date != "2026-10-20" || got.Days[13].Date != "2026-11-02" {
		t.Fatalf("days = %+v", got.Days)
	}
	day := func(d string) Day {
		for _, x := range got.Days {
			if x.Date == d {
				return x
			}
		}
		t.Fatalf("no day %s", d)
		return Day{}
	}
	if day("2026-11-02").Views != 1 { // フィードだけ・UTC では前日でも、日本時間の 11/02
		t.Fatalf("11/02 views = %d", day("2026-11-02").Views)
	}
	if day("2026-10-21").Views != 1 || day("2026-11-01").Views != 0 { // 出品者本人の閲覧は数えない
		t.Fatalf("views = %+v / %+v", day("2026-10-21"), day("2026-11-01"))
	}
	if day("2026-11-01").Likes != 1 || day("2026-10-28").Saves != 1 {
		t.Fatalf("likes/saves = %+v / %+v", day("2026-11-01"), day("2026-10-28"))
	}
	if got.Views.Current != 1 || got.Views.Previous != 1 || got.Likes.Current != 1 || got.Saves.Current != 1 || got.Saves.Previous != 0 {
		t.Fatalf("changes = %+v %+v %+v", got.Views, got.Likes, got.Saves)
	}
	if got.Price.VsBudgetPercent == nil || *got.Price.VsBudgetPercent != -20 || got.Price.VsReferencePct == nil || *got.Price.VsReferencePct != 40 {
		t.Fatalf("price = %+v", got.Price)
	}
	if got.ListedDays != 32 {
		t.Fatalf("listedDays = %d", got.ListedDays)
	}
	if got.Seekers.Count == nil || *got.Seekers.Count != 5 || got.Seekers.PreviousLabel == nil || *got.Seekers.PreviousLabel != "少数" ||
		got.Seekers.Trend == nil || *got.Seekers.Trend != "up" || !got.SellTiming.Rising {
		t.Fatalf("seekers = %+v", got.Seekers)
	}
	if len(got.Advice) == 0 || got.Advice[0].Code != "sell_now" {
		t.Fatalf("advice = %+v", got.Advice)
	}

	// 他人・スタンバイ・でたらめな ID は、どれも同じ 404（存在を教えない）
	for name, tc := range map[string]struct{ uid, id string }{
		"他人の商品":    {"other", itemID.String()},
		"スタンバイ":    {"seller", standbyID.String()},
		"存在しない":    {"seller", uuid.NewString()},
		"UUID でない": {"seller", "abc"},
	} {
		if _, err := uc.Item(ctx, tc.uid, tc.id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	if _, err := uc.Item(ctx, "nobody", itemID.String()); !errors.Is(err, ErrNotRegistered) {
		t.Fatalf("unregistered: %v", err)
	}

	// 一覧：自分の出品中だけ（スタンバイは出ない）。他人の一覧には出ない
	ov, err := uc.Overview(ctx, "seller")
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Items) != 1 || ov.Items[0].ID != itemID || len(ov.Items[0].ViewsDaily) != 14 || ov.Items[0].ViewsDaily[13] != 1 {
		t.Fatalf("overview = %+v", ov.Items)
	}
	if ov.Totals.Views.Current != 1 || ov.Totals.Seekers.Count == nil || *ov.Totals.Seekers.Count != 5 {
		t.Fatalf("totals = %+v", ov.Totals)
	}
	if ov.Items[0].Advice.Code != "stale" { // 32 日・閲覧 2 回。一覧は予算の中心を引かない（商品ごとに SQL を投げない）
		t.Fatalf("chip = %+v", ov.Items[0].Advice)
	}
	ov2, err := uc.Overview(ctx, "other")
	if err != nil || len(ov2.Items) != 0 {
		t.Fatalf("other overview = %+v, %v", ov2, err)
	}
}

func (f fakeSeekers) GenreWeekCountsForItems(_ context.Context, _ []uuid.UUID) (map[uuid.UUID]demand.GenreWeek, error) {
	return map[uuid.UUID]demand.GenreWeek{}, nil
}
