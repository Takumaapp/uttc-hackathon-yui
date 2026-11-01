package demand

// 出品者向けの需要マップ（2026-11-01）：GET /api/demand/map?dim=color|height&gender=mens|womens
// 「いま何を出品すれば売れそうか」を 1 画面で見せる。行 ＝ カテゴリ、列 ＝ 色か身長、マス ＝ 探している人。
// 数え方は db/queries/demand.sql の DemandMapPeople（出品フォームの「探している人」と同じ当てはめ方）。
// 3 人未満は「少数」（k = 3）。予算の中心は 3 人以上が予算を入れていたマスだけ。

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand/demanddb"
)

// 列の種類（GET /api/demand/map の dim）。
const (
	MapDimColor  = "color"
	MapDimHeight = "height"
)

const (
	// mapMaxRows は需要マップに出すカテゴリの数（探している人の多い順）。
	mapMaxRows = 8
	// 品薄：探している人が 3 人以上で、人数 ÷（出品中の数 ＋ 1）が 2 以上（requirements.md「需要マップ」）。
	shortMinPeople = minPeopleToShow
	shortRatio     = 2
)

// MapFilter は GET /api/demand/map の条件。Gender が nil なら「すべて」。
type MapFilter struct {
	Dim    string
	Gender *string // mens / womens / nil
}

// MapCellRaw は DB から読んだ 1 マスの正確な値（外に出す前に toDemandMap を通す）。
type MapCellRaw struct {
	CategoryCode string
	CategoryName string
	RowPeople    int // そのカテゴリ全体の探している人（同じ人は 1 人）
	Col          string
	ColLabel     string
	ColHex       string
	ColOrder     int
	People       int
	BudgetPeople int
	BudgetMedian int
}

// MapSupplyRaw は 1 マスの、いま出品中の商品の数。
type MapSupplyRaw struct {
	CategoryCode string
	Col          string
	Listed       int
}

// mapReader は需要マップの DB の頼みごと（PostgresRepository が満たす）。
type mapReader interface {
	DemandMapData(ctx context.Context, f MapFilter, exclude uuid.UUID) ([]MapCellRaw, []MapSupplyRaw, error)
}

// MapColumn は列の見出し（色なら色見本の hex もつける）。
type MapColumn struct {
	Code  string  `json:"code"`  // 色コード、または身長のまとまり（"155"〜"180"）
	Label string  `json:"label"` // 「ブラック」「〜155cm」「170cm」「180cm〜」
	Hex   *string `json:"hex"`   // 色の列だけ
}

// MapCell は外に出してよい形の 1 マス。
type MapCell struct {
	Column       string  `json:"column"`
	PeopleCount  *int    `json:"peopleCount"`  // 3 人未満なら null
	PeopleLabel  *string `json:"peopleLabel"`  // "12人" / "少数"。0 人なら null
	ListedCount  int     `json:"listedCount"`  // いま出品中の数（出品中の商品はもともと公開の情報）
	BudgetCenter *int    `json:"budgetCenter"` // 3 人以上が予算を入れていたときだけ（500 円単位）
	Level        int     `json:"level"`        // 色の濃さ 0（いない）・1（少数）・2〜4（多いほど濃い）
	Short        bool    `json:"short"`        // 品薄（探している人に比べて出品が少ない）
}

// MapRow はカテゴリ 1 行。
type MapRow struct {
	Category    CodeName  `json:"category"`
	PeopleCount *int      `json:"peopleCount"` // カテゴリ全体の探している人。3 人未満なら null
	PeopleLabel string    `json:"peopleLabel"`
	Cells       []MapCell `json:"cells"` // columns と同じ順・同じ数
}

// DemandMap は GET /api/demand/map のレスポンス。
type DemandMap struct {
	Dim     string      `json:"dim"`
	Gender  *string     `json:"gender"` // null = すべて
	Columns []MapColumn `json:"columns"`
	Rows    []MapRow    `json:"rows"`
}

// IsShort は品薄の判定：探している人が 3 人以上で、人数 ÷（出品中の数 ＋ 1）が 2 以上。
// 例：3 人・出品 0 件 → 品薄、4 人・1 件 → 品薄、5 人・2 件 → ちがう（5 ÷ 3 < 2）。
func IsShort(people, listed int) bool {
	return people >= shortMinPeople && people >= shortRatio*(listed+1)
}

// mapLevel はマスの色の濃さ。0 人は 0、1〜2 人（少数）は 1（いちばん薄い）、
// 3 人以上は マップの中のいちばん多いマスに比べて 3 段階（2・3・4）。3 人未満の人数は濃さからも分からない。
func mapLevel(people, maxPeople int) int {
	switch {
	case people <= 0:
		return 0
	case people < minPeopleToShow:
		return 1
	case maxPeople <= 0:
		return 2
	}
	switch r := float64(people) / float64(maxPeople); {
	case r > 2.0/3:
		return 4
	case r > 1.0/3:
		return 3
	default:
		return 2
	}
}

// toDemandMap は正確な値を、外に出してよい形にする（k = 3）。
// 行は探している人の多い順に上位 8 カテゴリ、列はその行のどこかに人がいる列だけ（並びはマスタの順）。
func toDemandMap(f MapFilter, cells []MapCellRaw, supply []MapSupplyRaw) DemandMap {
	out := DemandMap{Dim: f.Dim, Gender: f.Gender, Columns: []MapColumn{}, Rows: []MapRow{}}

	// 行を選ぶ（cells は行の人数の多い順に並んでいる）
	var rowOrder []string
	rowInfo := map[string]MapCellRaw{}
	for _, c := range cells {
		if _, ok := rowInfo[c.CategoryCode]; ok || c.RowPeople <= 0 {
			continue
		}
		if len(rowOrder) == mapMaxRows {
			break
		}
		rowInfo[c.CategoryCode] = c
		rowOrder = append(rowOrder, c.CategoryCode)
	}

	// 選んだ行のマスと列
	type key struct{ cat, col string }
	byKey := map[key]MapCellRaw{}
	colInfo := map[string]MapCellRaw{}
	maxPeople := 0
	for _, c := range cells {
		if _, ok := rowInfo[c.CategoryCode]; !ok || c.People <= 0 {
			continue
		}
		byKey[key{c.CategoryCode, c.Col}] = c
		if _, ok := colInfo[c.Col]; !ok {
			colInfo[c.Col] = c
		}
		maxPeople = max(maxPeople, c.People)
	}
	listed := map[key]int{}
	for _, s := range supply {
		listed[key{s.CategoryCode, s.Col}] = s.Listed
	}

	cols := make([]MapCellRaw, 0, len(colInfo))
	for _, c := range colInfo {
		cols = append(cols, c)
	}
	slices.SortFunc(cols, func(a, b MapCellRaw) int { return a.ColOrder - b.ColOrder }) // マスタの順（色の並び・身長の低い順）
	for _, c := range cols {
		col := MapColumn{Code: c.Col, Label: c.ColLabel}
		if c.ColHex != "" {
			h := c.ColHex
			col.Hex = &h
		}
		out.Columns = append(out.Columns, col)
	}

	for _, cat := range rowOrder {
		info := rowInfo[cat]
		row := MapRow{
			Category:    CodeName{Code: cat, NameJa: info.CategoryName},
			PeopleLabel: PeopleLabel(info.RowPeople),
			Cells:       make([]MapCell, 0, len(cols)),
		}
		if info.RowPeople >= minPeopleToShow {
			n := info.RowPeople
			row.PeopleCount = &n
		}
		for _, col := range cols {
			raw := byKey[key{cat, col.Col}]
			row.Cells = append(row.Cells, toMapCell(col.Col, raw, listed[key{cat, col.Col}], maxPeople))
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func toMapCell(col string, raw MapCellRaw, listed, maxPeople int) MapCell {
	c := MapCell{
		Column:      col,
		PeopleLabel: SeekerLabel(raw.People),
		ListedCount: listed,
		Level:       mapLevel(raw.People, maxPeople),
		Short:       IsShort(raw.People, listed),
	}
	if raw.People >= minPeopleToShow {
		n := raw.People
		c.PeopleCount = &n
		if raw.BudgetPeople >= minPeopleToShow {
			b := raw.BudgetMedian
			c.BudgetCenter = roundBudget(&b)
		}
	}
	return c
}

// DemandMap は需要マップを作る（GET /api/demand/map）。ログインしていなくても見られる（ランキングと同じ）。
// ログインしているときは、自分の行動・自分の出品を数えない（出品フォームの「探している人」と同じ数になるように）。
func (u *Usecase) DemandMap(ctx context.Context, uid string, f MapFilter) (DemandMap, error) {
	if f.Dim != MapDimHeight {
		f.Dim = MapDimColor
	}
	if u.maps == nil {
		return toDemandMap(f, nil, nil), nil
	}
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return DemandMap{}, err
	}
	exclude := uuid.Nil
	if v != nil {
		exclude = v.UserID
	}
	cells, supply, err := u.maps.DemandMapData(ctx, f, exclude)
	if err != nil {
		return DemandMap{}, fmt.Errorf("demand map: %w", err)
	}
	return toDemandMap(f, cells, supply), nil
}

// ---- DB ----

// DemandMapData は 2 回の SQL（マスごとの探している人・マスごとの出品中の数）で需要マップの材料を読む。
func (r *PostgresRepository) DemandMapData(ctx context.Context, f MapFilter, exclude uuid.UUID) ([]MapCellRaw, []MapSupplyRaw, error) {
	gender := "unisex" // 「すべて」
	if f.Gender != nil {
		gender = *f.Gender
	}
	people, err := r.q.DemandMapPeople(ctx, demanddb.DemandMapPeopleParams{Dim: f.Dim, ExcludeUserID: exclude, GenderTarget: gender})
	if err != nil {
		return nil, nil, err
	}
	supply, err := r.q.DemandMapSupply(ctx, demanddb.DemandMapSupplyParams{Dim: f.Dim, ExcludeUserID: exclude, GenderTarget: gender})
	if err != nil {
		return nil, nil, err
	}
	cells := make([]MapCellRaw, 0, len(people))
	for _, p := range people {
		cells = append(cells, MapCellRaw{
			CategoryCode: p.CategoryCode, CategoryName: p.CategoryName, RowPeople: int(p.RowPeople),
			Col: p.Col, ColLabel: p.ColLabel, ColHex: p.ColHex, ColOrder: int(p.ColOrder),
			People: int(p.People), BudgetPeople: int(p.BudgetPeople), BudgetMedian: int(p.BudgetMedian),
		})
	}
	out := make([]MapSupplyRaw, 0, len(supply))
	for _, s := range supply {
		out = append(out, MapSupplyRaw{CategoryCode: s.CategoryCode, Col: s.Col, Listed: int(s.Listed)})
	}
	return cells, out, nil
}
