package demand

import "time"

// Genre は需要ランキングの 1 行を DB から読んだもの。
// people_count などは正確な値なので、そのまま外に出してはいけない（usecase の toPublic を通す）。
type Genre struct {
	Rank             int
	PreviousRank     *int // 前の回にこのジャンルがなければ nil
	CategoryCode     string
	CategoryName     string
	ColorCode        *string // nil = 色の指定なし
	ColorName        *string
	HeightBucket     *int    // nil = 身長の指定なし
	GenderTarget     *string // nil = 対象の指定なし
	PeopleCount      int
	BudgetMedian     *int
	ConditionMinMode *int
	MaterialCounts   map[string]int // 素材コード → 人数。"none" = 素材の指定なし
}

// RankingFilter は GET /api/demand/rankings の絞り込み。nil なら絞り込まない。
type RankingFilter struct {
	Gender   *string
	Category *string
	Limit    int
}

// CodeName はマスタの「コードと日本語名」の組。
type CodeName struct {
	Code   string `json:"code"`
	NameJa string `json:"nameJa"`
}

// MaterialCount は素材の内訳の 1 つ（例：レザー 3 人）。
type MaterialCount struct {
	Code        string `json:"code"`
	NameJa      string `json:"nameJa"`
	PeopleCount int    `json:"peopleCount"`
}

// DemandGenre は外に出してよい形の需要の 1 行（api-design.md の DemandGenre）。
type DemandGenre struct {
	Rank              int             `json:"rank"`
	PreviousRank      *int            `json:"previousRank"`
	Label             string          `json:"label"`
	Category          CodeName        `json:"category"`
	Color             *CodeName       `json:"color"`
	HeightBucket      *int            `json:"heightBucket"`
	GenderTarget      *string         `json:"genderTarget"`
	PeopleCount       *int            `json:"peopleCount"` // 3 人未満なら null
	PeopleLabel       string          `json:"peopleLabel"` // "12人" または "少数"
	BudgetCenter      *int            `json:"budgetCenter"`
	ConditionMin      *int            `json:"conditionMin"`
	MaterialBreakdown []MaterialCount `json:"materialBreakdown"`
}

// Rankings は GET /api/demand/rankings のレスポンス。
type Rankings struct {
	SnapshotAt time.Time     `json:"snapshotAt"`
	Items      []DemandGenre `json:"items"`
}

// RefreshResult は POST /api/internal/jobs/refresh-demand のレスポンス。
type RefreshResult struct {
	OK          bool      `json:"ok"`
	SnapshotAt  time.Time `json:"snapshotAt"`
	Rows        int64     `json:"rows"`
	DeletedRows int64     `json:"deletedRows"`
}
