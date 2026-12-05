package demand

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/demand/
// ほかのデータとまざらないよう、身長のまとまり 230（ふつうは誰も使わない）で試す。自分で作った行は最後に消す。

import (
	"context"
	"math"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/user"
)

func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func seedUsers(t *testing.T, pool *pgxpool.Pool, n int) []uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var ids []uuid.UUID
	for i := 0; i < n; i++ {
		var id uuid.UUID
		err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name, height_cm, gender)
			VALUES ($1, 'テスト', 229, 'male') RETURNING id`, "dbtest-"+uuid.NewString()).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM search_events WHERE user_id = ANY($1)`, ids)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, ids)
	})
	return ids
}

func TestMultiColorSearchIsSplitWithDividedWeight(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	ids := seedUsers(t, pool, 2)
	rec := NewRecorder(NewRepository(pool), user.NewUsecase(user.NewRepository(pool)))

	cat := "jacket"
	// A：ブラックとネイビーの 2 色・レザーとスウェードで 1 回検索（1 行）
	if ok, err := rec.RecordSearch(ctx, SearchEvent{UserID: ids[0], ResultCount: 2, CategoryCode: &cat,
		ColorCodes: []string{"black", "navy"}, MaterialCodes: []string{"leather", "suede"}}); err != nil || !ok {
		t.Fatalf("record A: %v %v", ok, err)
	}
	// B：ブラックだけで 2 回検索（同じ人は 1 人）
	for i := 0; i < 2; i++ {
		if ok, err := rec.RecordSearch(ctx, SearchEvent{UserID: ids[1], ResultCount: 1, CategoryCode: &cat,
			ColorCodes: []string{"black"}}); err != nil || !ok {
			t.Fatalf("record B: %v %v", ok, err)
		}
	}

	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search_events WHERE user_id = $1`, ids[0]).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("a multi-color search must be 1 row, got %d (%v)", rows, err)
	}

	type live struct {
		people int
		score  float64
	}
	got := map[string]live{}
	r, err := pool.Query(ctx, `SELECT color_code, people_count, score::float8 FROM demand_scores_live
		WHERE height_bucket = 230 AND category_code = 'jacket'`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		var c string
		var l live
		if err := r.Scan(&c, &l.people, &l.score); err != nil {
			t.Fatal(err)
		}
		got[c] = l
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	// ブラック：A（2 ÷ 2 色 = 1）＋ B（2）= 3 人ぶんではなく 2 人・スコア約 3。ネイビー：A だけ（1 人・スコア約 1）
	if b := got["black"]; b.people != 2 || math.Abs(b.score-3) > 0.01 {
		t.Errorf("black = %+v, want 2 people / score ≈ 3", b)
	}
	if n := got["navy"]; n.people != 1 || math.Abs(n.score-1) > 0.01 {
		t.Errorf("navy = %+v, want 1 person / score ≈ 1 (weight divided by 2 colors)", n)
	}

	// 素材の内訳：ブラックの中に レザー 1・スウェード 1・指定なし 1（B）
	breakdown := map[string]int{}
	r, err = pool.Query(ctx, `SELECT COALESCE(material_code, 'none'), people_count FROM demand_material_breakdown_live
		WHERE height_bucket = 230 AND category_code = 'jacket' AND color_code = 'black'`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		var m string
		var n int
		if err := r.Scan(&m, &n); err != nil {
			t.Fatal(err)
		}
		breakdown[m] = n
	}
	if breakdown["leather"] != 1 || breakdown["suede"] != 1 || breakdown["none"] != 1 || len(breakdown) != 3 {
		t.Errorf("breakdown = %v", breakdown)
	}
}

func TestSearchEventsRejectUnknownOrDuplicatedCodes(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	ids := seedUsers(t, pool, 1)
	repo := NewRepository(pool)
	cat := "jacket"
	for _, colors := range [][]string{{"bordeaux"}, {"black", "black"}} {
		err := repo.InsertEvent(ctx, EventRow{UserID: ids[0], EventType: EventFilteredSearch, CategoryCode: &cat,
			ColorCodes: colors, MaterialCodes: []string{}})
		if err == nil {
			t.Errorf("colors %v should be rejected by the trigger", colors)
		}
	}
}

// 需要インデックス：view は数えず、同じ人は 1 人、14 日ぶんの日ごとの行（0 の日も）が返る。
func TestDemandIndexQueries(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	repo := NewRepository(pool)
	baseP, baseV, err := repo.DemandIndexWeeks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := seedUsers(t, pool, 3)
	for _, id := range ids {
		for i := 0; i < 2; i++ { // 同じ人の 2 回は 1 人
			if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type) VALUES ($1, 'filtered_search')`, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type) VALUES ($1, 'view')`, ids[0]); err != nil {
		t.Fatal(err)
	}
	people, _, err := repo.DemandIndexWeeks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if people != baseP+3 {
		t.Errorf("people = %d, want %d", people, baseP+3)
	}
	_ = baseV
	daily, err := repo.DemandIndexDaily(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(daily) != 14 {
		t.Fatalf("daily rows = %d, want 14", len(daily))
	}
	if daily[13].People < 3 {
		t.Errorf("today = %d, want >= 3", daily[13].People)
	}
}

// 022：商品を「見ただけ」（view）の人は、ランキングの人数・素材の内訳に入れない（スコアには足す）。
// 商品ページ・需要チェックの人数（view を外す）と、ホーム・ホットの人数が同じ数え方になるように。
func TestViewOnlyPeopleAreNotCountedAsSeekers(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	ids := seedUsers(t, pool, 3)

	insert := func(u uuid.UUID, eventType, cat string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes, height_bucket, height_source)
			VALUES ($1, $2, $3, ARRAY['black'], 230, 'filter')`, u, eventType, cat); err != nil {
			t.Fatal(err)
		}
	}
	// コート：A は検索（2 点）、B は見ただけ（1 点）→ 1 人・スコア約 3
	insert(ids[0], "filtered_search", "coat")
	insert(ids[1], "view", "coat")
	// スニーカー：C は見ただけ → 人数 0 なので行が出ない
	insert(ids[2], "view", "sneakers")

	var people int
	var score float64
	if err := pool.QueryRow(ctx, `SELECT people_count, score::float8 FROM demand_scores_live
		WHERE height_bucket = 230 AND category_code = 'coat' AND color_code = 'black'`).Scan(&people, &score); err != nil {
		t.Fatal(err)
	}
	if people != 1 || math.Abs(score-3) > 0.01 {
		t.Errorf("coat = %d people / score %.2f, want 1 person / score ≈ 3 (view adds score, not people)", people, score)
	}

	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM demand_scores_live
		WHERE height_bucket = 230 AND category_code = 'sneakers'`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("a genre with only viewers must not appear, got %d rows (%v)", rows, err)
	}

	var breakdown int
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(people_count), 0)::integer FROM demand_material_breakdown_live
		WHERE height_bucket = 230 AND category_code = 'coat' AND color_code = 'black'`).Scan(&breakdown); err != nil || breakdown != 1 {
		t.Errorf("coat breakdown people = %d, want 1 (%v)", breakdown, err)
	}
}
