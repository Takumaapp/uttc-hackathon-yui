package demand

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestIsShort(t *testing.T) {
	cases := []struct {
		people, listed int
		want           bool
	}{
		{0, 0, false},
		{2, 0, false}, // 少数（3 人未満）は品薄にしない
		{3, 0, true},  // 3 ÷ 1 = 3
		{3, 1, false}, // 3 ÷ 2 = 1.5
		{4, 1, true},  // 4 ÷ 2 = 2
		{5, 2, false}, // 5 ÷ 3 < 2
		{6, 2, true},  // 6 ÷ 3 = 2
		{40, 30, false},
	}
	for _, c := range cases {
		if got := IsShort(c.people, c.listed); got != c.want {
			t.Errorf("IsShort(%d, %d) = %v, want %v", c.people, c.listed, got, c.want)
		}
	}
}

func TestMapLevel(t *testing.T) {
	cases := []struct{ people, maxPeople, want int }{
		{0, 10, 0},
		{1, 10, 1}, // 少数はいちばん薄い
		{2, 2, 1},  // 少数だけのマップでも 1（濃さから人数が分からない）
		{3, 30, 2},
		{15, 30, 3},
		{30, 30, 4},
	}
	for _, c := range cases {
		if got := mapLevel(c.people, c.maxPeople); got != c.want {
			t.Errorf("mapLevel(%d, %d) = %d, want %d", c.people, c.maxPeople, got, c.want)
		}
	}
}

func rawCell(cat string, rowPeople int, col string, order, people, budgetPeople, budget int) MapCellRaw {
	return MapCellRaw{CategoryCode: cat, CategoryName: cat + "名", RowPeople: rowPeople, Col: col, ColLabel: col + "名",
		ColHex: "#000000", ColOrder: order, People: people, BudgetPeople: budgetPeople, BudgetMedian: budget}
}

func TestToDemandMapHidesSmallCounts(t *testing.T) {
	cells := []MapCellRaw{
		rawCell("jacket", 9, "navy", 4, 8, 3, 5240),
		rawCell("jacket", 9, "black", 1, 2, 2, 9000),
		rawCell("knit", 2, "red", 10, 2, 0, 0),
	}
	supply := []MapSupplyRaw{{CategoryCode: "jacket", Col: "navy", Listed: 1}, {CategoryCode: "jacket", Col: "black", Listed: 5}}
	m := toDemandMap(MapFilter{Dim: MapDimColor}, cells, supply)

	if len(m.Columns) != 3 || m.Columns[0].Code != "black" || m.Columns[1].Code != "navy" || m.Columns[2].Code != "red" {
		t.Fatalf("columns must follow the master order: %+v", m.Columns)
	}
	if len(m.Rows) != 2 || m.Rows[0].Category.Code != "jacket" {
		t.Fatalf("rows: %+v", m.Rows)
	}
	jacket := m.Rows[0]
	if jacket.PeopleCount == nil || *jacket.PeopleCount != 9 || jacket.PeopleLabel != "9人" {
		t.Errorf("jacket row: %+v", jacket)
	}
	black, navy, red := jacket.Cells[0], jacket.Cells[1], jacket.Cells[2]
	if black.PeopleCount != nil || black.PeopleLabel == nil || *black.PeopleLabel != "少数" || black.BudgetCenter != nil || black.Level != 1 || black.Short {
		t.Errorf("2 people must be 「少数」 with no budget: %+v", black)
	}
	if black.ListedCount != 5 {
		t.Errorf("listed count: %+v", black)
	}
	if navy.PeopleCount == nil || *navy.PeopleCount != 8 || navy.BudgetCenter == nil || *navy.BudgetCenter != 5000 || navy.Level != 4 || !navy.Short {
		t.Errorf("navy: %+v (want 8 people, budget 5000, level 4, short: 8 ÷ 2 ≥ 2)", navy)
	}
	if red.PeopleLabel != nil || red.Level != 0 || red.PeopleCount != nil {
		t.Errorf("no one in jacket × red: %+v", red)
	}
	knit := m.Rows[1]
	if knit.PeopleCount != nil || knit.PeopleLabel != "少数" {
		t.Errorf("knit row must be 「少数」: %+v", knit)
	}
}

func TestToDemandMapBudgetNeedsThreeBudgets(t *testing.T) {
	m := toDemandMap(MapFilter{Dim: MapDimColor}, []MapCellRaw{rawCell("jacket", 5, "navy", 4, 5, 2, 7000)}, nil)
	c := m.Rows[0].Cells[0]
	if c.PeopleCount == nil || *c.PeopleCount != 5 || c.BudgetCenter != nil {
		t.Errorf("budget must be hidden when fewer than 3 people gave one: %+v", c)
	}
	if !c.Short { // 5 人・出品 0 件
		t.Errorf("5 people and nothing listed must be 品薄: %+v", c)
	}
}

func TestToDemandMapKeepsTopEightRows(t *testing.T) {
	var cells []MapCellRaw
	for i := range 10 {
		cells = append(cells, rawCell(string(rune('a'+i)), 20-i, "navy", 4, 20-i, 0, 0))
	}
	m := toDemandMap(MapFilter{Dim: MapDimHeight}, cells, nil)
	if len(m.Rows) != mapMaxRows || m.Rows[0].Category.Code != "a" || m.Dim != MapDimHeight {
		t.Errorf("rows: %d first %+v", len(m.Rows), m.Rows[0].Category)
	}
}

func TestToDemandMapEmpty(t *testing.T) {
	m := toDemandMap(MapFilter{Dim: MapDimColor}, nil, nil)
	if m.Rows == nil || m.Columns == nil || len(m.Rows) != 0 {
		t.Errorf("empty map must have empty arrays (not null): %+v", m)
	}
}

// 本物の DB で、需要マップの 2 つの SQL が動くか（TEST_DATABASE_URL があるときだけ）。
// ほかのデータと混ざるので、前後の差で確かめる。作った行は最後に消す。
func TestDemandMapOnDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	ids := seedUsers(t, pool, 5)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM items WHERE seller_id = ANY($1)`, ids)
	})
	repo := NewRepository(pool)
	me := ids[4]

	cell := func(cells []MapCellRaw, cat, col string) MapCellRaw {
		for _, c := range cells {
			if c.CategoryCode == cat && c.Col == col {
				return c
			}
		}
		return MapCellRaw{}
	}
	listed := func(s []MapSupplyRaw, cat, col string) int {
		for _, x := range s {
			if x.CategoryCode == cat && x.Col == col {
				return x.Listed
			}
		}
		return 0
	}
	mens := "mens"
	fColor := MapFilter{Dim: MapDimColor, Gender: &mens}
	fHeight := MapFilter{Dim: MapDimHeight, Gender: &mens}
	beforeC, beforeS, err := repo.DemandMapData(ctx, fColor, me)
	if err != nil {
		t.Fatal(err)
	}
	beforeHC, beforeHS, err := repo.DemandMapData(ctx, fHeight, me)
	if err != nil {
		t.Fatal(err)
	}

	// 0〜2：サンダル・ゴールド・メンズ・身長 185（→「180〜」）を予算つきで探す。
	// 0 は親カテゴリ（靴）で探す → 子カテゴリのサンダルにも数える。
	// 3：見ただけ（数えない）。me：自分（数えない）
	type ev struct {
		user     uuid.UUID
		typ, cat string
	}
	for _, e := range []ev{{ids[0], "filtered_search", "shoes"}, {ids[1], "filtered_search", "sandals"},
		{ids[1], "like", "sandals"}, {ids[2], "zero_result", "sandals"}, {ids[3], "view", "sandals"}, {me, "filtered_search", "sandals"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes, height_bucket, height_source, gender_target, price_min, price_max)
			VALUES ($1, $2, $3, ARRAY['gold']::text[], 185, 'filter', 'mens', 3000, 5000)`, e.user, e.typ, e.cat); err != nil {
			t.Fatal(err)
		}
	}
	// 出品中：ほかの人のゴールドのサンダル（合う身長 175〜185）1 件、自分の出品 1 件（数えない）、レディース 1 件（メンズでは数えない）
	for _, it := range []struct {
		seller uuid.UUID
		gender string
	}{{ids[0], "mens"}, {me, "mens"}, {ids[1], "womens"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO items (seller_id, status, title, category_code, color_code, condition, price, shipping_method, listed_at,
				gender_target, fit_height_min, fit_height_max, fit_height_source)
			VALUES ($1, 'listed', 'map', 'sandals', 'gold', 3, 4200, 'postal', now(), $2, 175, 185, 'seller')`, it.seller, it.gender); err != nil {
			t.Fatal(err)
		}
	}

	afterC, afterS, err := repo.DemandMapData(ctx, fColor, me)
	if err != nil {
		t.Fatal(err)
	}
	if d := cell(afterC, "sandals", "gold").People - cell(beforeC, "sandals", "gold").People; d != 3 {
		t.Errorf("sandals × gold people +%d, want +3", d)
	}
	if d := cell(afterC, "sandals", "gold").RowPeople - cell(beforeC, "sandals", "gold").RowPeople; d != 3 {
		t.Errorf("sandals row people +%d, want +3", d)
	}
	if d := cell(afterC, "sandals", "gold").BudgetPeople - cell(beforeC, "sandals", "gold").BudgetPeople; d != 3 {
		t.Errorf("sandals × gold budget people +%d, want +3", d)
	}
	if d := listed(afterS, "sandals", "gold") - listed(beforeS, "sandals", "gold"); d != 1 {
		t.Errorf("sandals × gold listed +%d, want +1", d)
	}

	afterHC, afterHS, err := repo.DemandMapData(ctx, fHeight, me)
	if err != nil {
		t.Fatal(err)
	}
	if d := cell(afterHC, "sandals", "180").People - cell(beforeHC, "sandals", "180").People; d != 3 {
		t.Errorf("sandals × 180〜 people +%d, want +3", d)
	}
	if d := cell(afterHC, "sandals", "160").People - cell(beforeHC, "sandals", "160").People; d != 0 {
		t.Errorf("sandals × 160 people +%d, want +0", d)
	}
	if c := cell(afterHC, "sandals", "180"); c.ColLabel != "180cm〜" {
		t.Errorf("label %q", c.ColLabel)
	}
	// 合う身長 175〜185 → 175・180〜 の列に数える。170 には届かない（175 - 2 > 170）
	if d := listed(afterHS, "sandals", "175") - listed(beforeHS, "sandals", "175"); d != 1 {
		t.Errorf("sandals × 175 listed +%d, want +1", d)
	}
	if d := listed(afterHS, "sandals", "180") - listed(beforeHS, "sandals", "180"); d != 1 {
		t.Errorf("sandals × 180〜 listed +%d, want +1", d)
	}
	if d := listed(afterHS, "sandals", "170") - listed(beforeHS, "sandals", "170"); d != 0 {
		t.Errorf("sandals × 170 listed +%d, want +0", d)
	}
}
