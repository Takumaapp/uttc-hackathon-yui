package demand

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"
)

// 需要インデックス（GET /api/demand/index。2026-11-07）。ホームの一番上に出す「いま探している人」の全体の数。
//   - people     ＝ 直近 7 日に需要ログ（見ただけの view 以外）を残した人の数（同じ人は 1 人。「探している人」と同じ数え方）
//   - prevPeople ＝ その前の 7 日の同じ数
//   - series     ＝ 直近 14 日の日ごとの同じ数（日本時間の日付）
//
// 全体の合計なので、日ごとの値は 3 人未満でも出してよい。ただし全体（people）が 3 人未満のときは
// 数字を出さず collecting = true（画面は「集計中」）。比べる前の週が 3 人未満のときは changeRate を出さない。
const (
	demandIndexCacheTTL = 60 * time.Second
	demandIndexDays     = 14
	demandIndexGenres   = 3
)

// DailyPeople は日ごとの人数。
type DailyPeople struct {
	Date   string `json:"date"` // YYYY-MM-DD（日本時間）
	People int    `json:"people"`
}

// IndexGenre は「いま探されている」ジャンル（3 人以上のものだけ）。
type IndexGenre struct {
	Label       string `json:"label"`
	PeopleLabel string `json:"peopleLabel"`
}

// DemandIndex は GET /api/demand/index のレスポンス。
type DemandIndex struct {
	// People は 3 人未満なら null（Collecting = true）
	People     *int `json:"people"`
	Collecting bool `json:"collecting"`
	// PrevPeople・ChangeRate は前の週が 3 人未満（または今週が 3 人未満）なら null
	PrevPeople *int          `json:"prevPeople"`
	ChangeRate *int          `json:"changeRate"` // 先週比 %（四捨五入）
	Series     []DailyPeople `json:"series"`
	TopGenres  []IndexGenre  `json:"topGenres"`
	AsOf       time.Time     `json:"asOf"`
}

// DemandIndexSource はインデックスの材料を DB から読む部品（PostgresRepository が満たす。テストでは偽物にする）。
type DemandIndexSource interface {
	// DemandIndexWeeks は直近 7 日と、その前の 7 日の人数。
	DemandIndexWeeks(ctx context.Context) (people, prev int, err error)
	// DemandIndexDaily は直近 14 日の日ごとの人数（古い順）。
	DemandIndexDaily(ctx context.Context) ([]DailyPeople, error)
}

type demandIndexCache struct {
	mu      sync.Mutex
	builtAt time.Time
	value   DemandIndex
}

// UseDemandIndex はインデックスの材料を読む部品を渡す（main.go）。nil なら空（集計中）を返す。
func (u *Usecase) UseDemandIndex(src DemandIndexSource) {
	u.indexSrc = src
}

// DemandIndex は需要インデックスを返す（60 秒キャッシュ。作っている間は他のリクエストも待ち、同じ SQL を何度も投げない）。
func (u *Usecase) DemandIndex(ctx context.Context) (DemandIndex, error) {
	u.indexMemo.mu.Lock()
	defer u.indexMemo.mu.Unlock()
	if !u.indexMemo.builtAt.IsZero() && u.now().Sub(u.indexMemo.builtAt) < demandIndexCacheTTL {
		return u.indexMemo.value, nil
	}
	v, err := u.buildDemandIndex(ctx)
	if err != nil {
		return DemandIndex{}, err
	}
	u.indexMemo.value, u.indexMemo.builtAt = v, u.now()
	return v, nil
}

func (u *Usecase) buildDemandIndex(ctx context.Context) (DemandIndex, error) {
	out := DemandIndex{Series: []DailyPeople{}, TopGenres: []IndexGenre{}, AsOf: u.now().UTC().Truncate(time.Second)}
	if u.indexSrc == nil {
		out.Collecting = true
		return out, nil
	}
	people, prev, err := u.indexSrc.DemandIndexWeeks(ctx)
	if err != nil {
		return DemandIndex{}, fmt.Errorf("demand index weeks: %w", err)
	}
	daily, err := u.indexSrc.DemandIndexDaily(ctx)
	if err != nil {
		return DemandIndex{}, fmt.Errorf("demand index daily: %w", err)
	}
	if daily != nil {
		out.Series = daily
	}

	if people < minPeopleToShow {
		out.Collecting = true // 数字は出さない（少ない合計から誰かを推測されないように）
		return out, nil
	}
	out.People = &people
	if prev >= minPeopleToShow {
		p := prev
		out.PrevPeople = &p
		rate := int(math.Round(float64(people-prev) / float64(prev) * 100))
		out.ChangeRate = &rate
	}

	// いま探されているジャンル：ランキングの上位（Rankings が 3 人未満を隠す）
	rk, err := u.Rankings(ctx, "", RankingFilter{Limit: 10})
	if err != nil {
		return DemandIndex{}, fmt.Errorf("demand index genres: %w", err)
	}
	for _, g := range rk.Items {
		if g.PeopleCount == nil {
			continue
		}
		out.TopGenres = append(out.TopGenres, IndexGenre{Label: g.Label, PeopleLabel: g.PeopleLabel})
		if len(out.TopGenres) == demandIndexGenres {
			break
		}
	}
	return out, nil
}
