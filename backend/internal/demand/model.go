package demand

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Genre は需要ランキングの 1 行を DB から読んだもの。
// people_count などは正確な値なので、そのまま外に出してはいけない（usecase の toPublic を通す）。
type Genre struct {
	Rank             int
	PreviousRank     *int // 前の回にこのジャンルがなければ nil
	PreviousPeople   *int // 前の回の人数（正確な値。順位を人数順に付け直すためだけに使う。外には出さない）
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
	Gender     *string
	Category   *string
	Limit      int
	Sort       string // SortPeople（既定）か SortGrowth
	GrowthBase string // GrowthBaseWeek（既定）か GrowthBaseDay
	ForMe      bool   // true なら自分の身長（±5cm）・好みに合う行だけ（ログインが必要）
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
	// MatchesMe は自分の身長（±5cm）・好みに合うジャンルか。ログインしていないときは出さない
	MatchesMe *bool `json:"matchesMe,omitempty"`
	// Growth は急上昇の情報。比べる前の回がないとき・3 人未満のときは null
	Growth *Growth `json:"growth"`
	// GrowthRank は急上昇の順位（sort=growth のときだけ）
	GrowthRank *int `json:"growthRank,omitempty"`
}

// Rankings は GET /api/demand/rankings のレスポンス。
type Rankings struct {
	SnapshotAt time.Time `json:"snapshotAt"`
	Sort       string    `json:"sort"`
	GrowthBase string    `json:"growthBase"`
	// BaseSnapshotAt は急上昇で比べた前の回の時刻（なければ null）
	BaseSnapshotAt *time.Time    `json:"baseSnapshotAt"`
	Items          []DemandGenre `json:"items"`
}

// RefreshResult は POST /api/internal/jobs/refresh-demand のレスポンス。
type RefreshResult struct {
	OK          bool      `json:"ok"`
	SnapshotAt  time.Time `json:"snapshotAt"`
	Rows        int64     `json:"rows"`
	DeletedRows int64     `json:"deletedRows"`
	// SellTimingAlerts はこの回に入れた売りどきアラートの数（012）
	SellTimingAlerts int `json:"sellTimingAlerts"`
	// ClosetWatchAlerts・PriceHints はこの回に入れた見張りの売りどき・値下げ提案の数（020）
	ClosetWatchAlerts int `json:"closetWatchAlerts"`
	PriceHints        int `json:"priceHints"`
}

// 並び順（GET /api/demand/rankings の sort）。
const (
	SortPeople = "people" // 人気順（スナップショットの順位。既定）
	SortGrowth = "growth" // 急上昇（比べる前の回からの人数の伸び率）
)

// 急上昇で比べる前の回（GET /api/demand/rankings の growthBase）。
const (
	GrowthBaseDay  = "24h"
	GrowthBaseWeek = "7d"
)

// Viewer はランキングを見ている人の体と好み（matchesMe・持っていそうな物の判定に使う）。
type Viewer struct {
	UserID       uuid.UUID
	HeightBucket *int    // nil = 身長が未登録（身長では絞らない）
	Target       *string // nil = 「どちらも」（メンズ・レディース・男女兼用のすべて）
}

// Growth は急上昇の情報。人数そのものが推測されないよう、伸び率は「今も前も 3 人以上」のときだけ出す。
type Growth struct {
	Percent *int    `json:"percent"` // 前の回からの人数の伸び（%）。前の回が 3 人未満・なかったときは null
	Trend   *string `json:"trend"`   // up / flat / down（きまりは trend.go の WeekTrend。画面の矢印・「横ばい」はこれに従う）
	IsNew   bool    `json:"isNew"`   // 前の回は 3 人未満（またはなかった）が、今は 3 人以上になった（新しく入ってきた）
}

// StandbyItem は「持っていそうな物」に添える自分のスタンバイ品。
type StandbyItem struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}

// LikelyItem は「あなたが持っていそうな物」の 1 件。
type LikelyItem struct {
	Genre          DemandGenre   `json:"genre"`
	Message        string        `json:"message"`
	MyStandbyItems []StandbyItem `json:"myStandbyItems"`
}

// LikelyItems は GET /api/users/me/likely-items のレスポンス。
type LikelyItems struct {
	HeightBucket *int         `json:"heightBucket"`
	GenderTarget *string      `json:"genderTarget"`
	Items        []LikelyItem `json:"items"`
	Reason       *string      `json:"reason,omitempty"` // 身長が未登録なら "HEIGHT_NOT_SET"
}

var (
	// ErrNotRegistered は Firebase にはログインしたが、まだ POST /auth/register していないこと（→ 403）。
	ErrNotRegistered = errors.New("user not registered")
	// ErrLoginRequired はログインが必要な絞り込み（forMe=true）を、ログインせずに使ったこと（→ 401）。
	ErrLoginRequired = errors.New("login required")
)
