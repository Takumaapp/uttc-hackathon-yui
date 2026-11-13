package demand

// 出品フォームの価格のグラフと 3 つの作戦（GET /api/demand/price-insight。2026-11-01、オーナー承認）。
//
//   - 予算の届き方：「¥X なら、予算が届く人 ○人」（予算が X 円以上の人の数）を価格ごとに。入れた価格も
//   - 需要の見通し：直近 14 日の日ごとの探している人と、次の 7 日の見通し（ふつうの最小二乗法の直線。重い機械学習は使わない）
//   - ライバル：いま出品中の似た商品の数と価格の中央値
//   - 3 つの作戦「早く売る／バランス／高めに粘る」：予算の百分位（25%・50%・75%）から
//
// 数字はすべて SQL と Go で作る（Gemini は使わない）。3 人未満の数は出さない（k = 3）。
// 1 人ずつの予算・行動は外に出さない（出すのは人数・百分位・丸めた価格だけ）。

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/demand/demanddb"
)

const (
	insightDays     = 14 // 見通しに使う過去の日数（今日を含む）
	forecastDays    = 7  // 見通しを出す先の日数
	manyRivals      = 5  // ライバルがこれ以上なら、作戦の価格を少し下げる
	rivalDiscount   = 0.95
	reachChartSteps = 12 // 予算の届き方のグラフの、だいたいの点の数
)

// PriceInsightRaw は DB から読んだ正確な値（外に出す前に toPriceInsight を通す）。
type PriceInsightRaw struct {
	People       int            // 探している人（過去 30 日）
	Budgets      []int          // 1 人ごとの予算（予算を入れていた人だけ。小さい順）
	PeopleBefore int            // 7 日前の時点の探している人（増減を言うきまり WeekTrend 用）
	Daily        map[string]int // 日本時間の日付（2006-01-02）→ その日に探した人の数。いない日は入らない
	Rivals       int            // 出品中の似た商品の数
	RivalMedian  int            // その価格の中央値（Rivals が 0 なら 0）
}

// priceInsightReader は価格のグラフ用の DB の頼みごと（PostgresRepository が満たす）。
type priceInsightReader interface {
	PriceInsightData(ctx context.Context, c SeekerCondition, exclude, alsoExclude uuid.UUID) (PriceInsightRaw, error)
}

// itemSellerReader は商品の出品者を引く頼みごと（PostgresRepository が満たす）。
type itemSellerReader interface {
	ItemSeller(ctx context.Context, itemID uuid.UUID) (uuid.UUID, bool, error)
}

// PriceInsight は GET /api/demand/price-insight のレスポンス。
type PriceInsight struct {
	PeopleCount *int        `json:"peopleCount"` // 3 人未満なら null
	PeopleLabel *string     `json:"peopleLabel"` // "12人" / "少数"。0 人なら null
	Budget      BudgetReach `json:"budget"`
	Outlook     Outlook     `json:"outlook"`
	Rivals      Rivals      `json:"rivals"`
	// Strategies は 3 つの作戦（fast / balanced / high の順）。予算のデータが足りなければ空
	Strategies []Strategy `json:"strategies"`
}

// BudgetReach は「¥X なら、予算が届く人 ○人」。
type BudgetReach struct {
	// Available は出せるか。false なら Reason（few_people：探している人が 3 人未満 / few_budgets：予算を入れていた人が 3 人未満）
	Available    bool         `json:"available"`
	Reason       string       `json:"reason,omitempty"`
	BudgetPeople *int         `json:"budgetPeople"` // 予算を入れていた人（3 人未満なら null）
	Center       *int         `json:"center"`       // 予算の中心（中央値を 500 円単位に）
	Points       []ReachPoint `json:"points"`       // 価格の小さい順
	Entered      *ReachPoint  `json:"entered"`      // 入れた価格（price を送ったときだけ）
}

// ReachPoint は 1 つの価格と、その価格に予算が届く人。
type ReachPoint struct {
	Price  int    `json:"price"`
	People *int   `json:"people"` // 1〜2 人は null（「少数」）
	Label  string `json:"label"`  // "8人" / "少数" / "0人"
}

// Outlook は需要の見通し。
type Outlook struct {
	Available bool       `json:"available"`
	Reason    string     `json:"reason,omitempty"` // few_people
	Days      []DayPoint `json:"days"`             // 過去 14 日（古い順。今日が最後）
	Forecast  []DayPoint `json:"forecast"`         // 次の 7 日の見通し
	Trend     string     `json:"trend,omitempty"`  // up / flat / down
	Summary   string     `json:"summary,omitempty"`
	Note      string     `json:"note"` // 見通しの作り方（ふつうの言葉で）
}

// DayPoint は 1 日分。
type DayPoint struct {
	Date   string   `json:"date"`   // 2006-01-02（日本時間）
	People *int     `json:"people"` // 過去：1〜2 人は null（「少数」）。見通し：四捨五入した人数（3 未満は null）
	Value  *float64 `json:"value"`  // 見通しの線の高さ（0.1 人単位。0 より下にしない）。過去の日は null
	Label  string   `json:"label"`  // "5人" / "少数" / "0人"
}

// Rivals はいま出品中の似た商品。出品中の価格はもともと公開の情報なので、数が少なくても出す。
type Rivals struct {
	Count       int  `json:"count"`
	PriceMedian *int `json:"priceMedian"` // 1 件以上あるとき（100 円単位）
}

// Strategy は 1 つの作戦。
type Strategy struct {
	Key         string `json:"key"`   // fast / balanced / high
	Label       string `json:"label"` // 早く売る / バランス / 高めに粘る
	Price       int    `json:"price"`
	ReachPeople *int   `json:"reachPeople"` // 予算が届く人（1〜2 人は null）
	ReachLabel  string `json:"reachLabel"`  // "8人" / "少数" / "0人"
	Ease        string `json:"ease"`        // 売れやすさ（ことば）
	Note        string `json:"note"`        // どう決めたか（ひとこと）
}

const outlookNote = "過去14日の「その日に探した人の数」に、まっすぐな線（いちばん近くを通る直線）を引いて、" +
	"その先の7日を伸ばしたものです。天気予報のような確かなものではなく、おおよその見通しです。0人より下にはしません。"

// usePriceInsight は価格のグラフ用の DB を覚える（UseSeekers の repo が満たしていれば自動で使う）。
func (u *Usecase) usePriceInsight(repo any) {
	if r, ok := repo.(priceInsightReader); ok {
		u.insight = r
	}
	if r, ok := repo.(itemSellerReader); ok {
		u.sellers = r
	}
	// 需要マップも同じ repo で読む（demand_map.go）
	if r, ok := repo.(mapReader); ok {
		u.maps = r
	}
}

// PriceInsight は出品フォームの条件の、価格のグラフと 3 つの作戦を作る（GET /api/demand/price-insight）。
// 自分の行動・自分の出品は数えない。price は出品者が入れた価格（なければ nil）。
func (u *Usecase) PriceInsight(ctx context.Context, uid string, c SeekerCondition, price *int) (PriceInsight, error) {
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return PriceInsight{}, err
	}
	if v == nil {
		return PriceInsight{}, ErrNotRegistered
	}
	if u.insight == nil {
		return toPriceInsight(PriceInsightRaw{}, price, u.now()), nil
	}
	raw, err := u.insight.PriceInsightData(ctx, c, v.UserID, uuid.Nil)
	if err != nil {
		return PriceInsight{}, fmt.Errorf("price insight: %w", err)
	}
	return toPriceInsight(raw, price, u.now()), nil
}

// toPriceInsight は正確な値を、外に出してよい形にする（k = 3）。now は「今日（日本時間）」を決めるため。
func toPriceInsight(raw PriceInsightRaw, entered *int, now time.Time) PriceInsight {
	budgets := append([]int(nil), raw.Budgets...)
	sort.Ints(budgets)
	out := PriceInsight{
		PeopleLabel: SeekerLabel(raw.People),
		Rivals:      Rivals{Count: raw.Rivals},
		Strategies:  []Strategy{},
		Budget:      BudgetReach{Points: []ReachPoint{}},
	}
	if raw.Rivals > 0 {
		m := roundPrice(float64(raw.RivalMedian))
		out.Rivals.PriceMedian = &m
	}
	out.Outlook = buildOutlook(raw, now)

	switch {
	case raw.People < minPeopleToShow:
		out.Budget.Reason = "few_people"
		return out
	case len(budgets) < minPeopleToShow:
		n := raw.People
		out.PeopleCount = &n
		out.Budget.Reason = "few_budgets"
		return out
	}
	n, bp := raw.People, len(budgets)
	out.PeopleCount = &n
	out.Budget.Available = true
	out.Budget.BudgetPeople = &bp
	med := int(math.Round(percentile(budgets, 0.5)))
	out.Budget.Center = roundBudget(&med)
	out.Budget.Points = reachPoints(budgets, entered)
	if entered != nil {
		p := reachPoint(budgets, *entered)
		out.Budget.Entered = &p
	}
	out.Strategies = strategies(budgets, raw.Rivals)
	return out
}

// buildOutlook は過去 14 日の日ごとの人数と、次の 7 日の見通し（最小二乗法の直線。0 未満にしない）。
func buildOutlook(raw PriceInsightRaw, now time.Time) Outlook {
	o := Outlook{Days: []DayPoint{}, Forecast: []DayPoint{}, Note: outlookNote}
	if raw.People < minPeopleToShow {
		o.Reason = "few_people"
		return o
	}
	today := now.In(jst)
	ys := make([]float64, insightDays)
	for i := range insightDays {
		d := today.AddDate(0, 0, i-(insightDays-1)).Format(time.DateOnly)
		n := raw.Daily[d]
		ys[i] = float64(n)
		people, label := kCount(n)
		o.Days = append(o.Days, DayPoint{Date: d, People: people, Label: label})
	}
	fc, _, _ := linearForecast(ys, forecastDays)
	sum := 0.0
	for i, y := range fc {
		d := today.AddDate(0, 0, i+1).Format(time.DateOnly)
		v := math.Round(y*10) / 10
		people, label := kCount(int(math.Round(y)))
		o.Forecast = append(o.Forecast, DayPoint{Date: d, People: people, Value: &v, Label: label})
		sum += y
	}
	o.Available = true
	// 増減は、見張り・出品の分析と同じきまり（trend.go の WeekTrend：いまと 7 日前の人数）。直線の傾きは見通しの線にだけ使う
	if t := WeekTrend(raw.People, raw.PeopleBefore); t != nil {
		o.Trend = *t
	}
	avg := int(math.Round(sum / float64(len(fc))))
	if avg >= minPeopleToShow {
		o.Summary = fmt.Sprintf("次の7日は、1日あたり 約%d人が探しそうです", avg)
	} else {
		o.Summary = fmt.Sprintf("次の7日は、1日あたり 3人未満の見通しです")
	}
	return o
}

// linearForecast は ys（x = 0, 1, …, n-1）にふつうの最小二乗法で直線 y = a + b·x を引き、
// x = n, …, n+ahead-1 の値を返す（0 より下は 0）。傾き b と ys の平均も返す。
func linearForecast(ys []float64, ahead int) (fc []float64, slope, mean float64) {
	n := float64(len(ys))
	if len(ys) == 0 {
		return make([]float64, ahead), 0, 0
	}
	xMean := (n - 1) / 2
	for _, y := range ys {
		mean += y
	}
	mean /= n
	var sxy, sxx float64
	for i, y := range ys {
		dx := float64(i) - xMean
		sxy += dx * (y - mean)
		sxx += dx * dx
	}
	if sxx > 0 {
		slope = sxy / sxx
	}
	a := mean - slope*xMean
	fc = make([]float64, ahead)
	for k := range ahead {
		fc[k] = max(0, a+slope*(n+float64(k)))
	}
	return fc, slope, mean
}

// kCount は人数を k = 3 の決まりで出す：0 人は「0人」、1〜2 人は null と「少数」、3 人以上はそのまま。
func kCount(n int) (*int, string) {
	switch {
	case n <= 0:
		z := 0
		return &z, "0人"
	case n < minPeopleToShow:
		return nil, "少数"
	}
	return &n, fmt.Sprintf("%d人", n)
}

// percentile は小さい順の xs の p 分位（0〜1）。間は直線でうめる（PostgreSQL の percentile_cont と同じ）。
func percentile(sorted []int, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := p * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := min(lo+1, len(sorted)-1)
	frac := pos - float64(lo)
	return float64(sorted[lo]) + (float64(sorted[hi])-float64(sorted[lo]))*frac
}

// roundPrice は作戦の価格の丸め：1 万円未満は 100 円単位、1 万円以上は 500 円単位。最低 300 円（出品できる最低価格）。
func roundPrice(v float64) int {
	unit := 100.0
	if v >= 10000 {
		unit = 500
	}
	p := int(math.Round(v/unit) * unit)
	return max(p, 300)
}

// reachCount は、予算が price 以上の人の数（小さい順の budgets から）。
func reachCount(sorted []int, price int) int {
	return len(sorted) - sort.SearchInts(sorted, price)
}

func reachPoint(sorted []int, price int) ReachPoint {
	people, label := kCount(reachCount(sorted, price))
	return ReachPoint{Price: price, People: people, Label: label}
}

// reachPoints はグラフの価格の並び。予算の 10%〜90% のあたりを中心に、入れた価格も入るように広げ、
// きりのよい刻み（100・200・500・1,000 円…）で 12 点くらい。
func reachPoints(sorted []int, entered *int) []ReachPoint {
	p10, p90 := percentile(sorted, 0.1), percentile(sorted, 0.9)
	lo, hi := p10*0.6, p90*1.25
	if entered != nil {
		hi = max(hi, min(float64(*entered)*1.15, p90*3))
		lo = min(lo, max(float64(*entered)*0.85, p10*0.3))
	}
	step := niceStep((hi - lo) / reachChartSteps)
	start := max(math.Floor(lo/step)*step, math.Ceil(300/step)*step)
	end := math.Ceil(hi/step) * step
	out := []ReachPoint{}
	for x := start; x <= end && len(out) < 40; x += step {
		out = append(out, reachPoint(sorted, int(x)))
	}
	return out
}

// niceStep は v 以上の、きりのよい刻み。
func niceStep(v float64) float64 {
	for _, s := range []float64{100, 200, 250, 500, 1000, 2000, 2500, 5000, 10000, 20000, 25000, 50000, 100000} {
		if s >= v {
			return s
		}
	}
	return 100000
}

// priceUnit は作戦の価格の刻み：1 万円未満は 100 円、1 万円以上は 500 円。
func priceUnit(v float64) float64 {
	if v >= 10000 {
		return 500
	}
	return 100
}

// strategies は 3 つの作戦。予算の百分位から：
//
//	早く売る　 ＝ 25% の予算（予算を入れた人のおよそ 4 人に 3 人に届く）
//	バランス　 ＝ 中央値（およそ半分に届く）
//	高めに粘る ＝ 75% の予算（およそ 4 人に 1 人に届く）
//
// 似た商品が 5 件以上出品中なら、どれも 5% 下げる。丸めは roundPrice。
// 予算がかたまっていて百分位がバランスとほとんど変わらないときも、作戦が同じ値に見えないよう、
// 早く売る は バランスの 10% 以上下、高めに粘る は 10% 以上上にする（きりのよい刻みに丸める）。
// ただし 高めに粘る は、いちばん高い予算より上にはしない（データの外には出ない）。
func strategies(sorted []int, rivals int) []Strategy {
	defs := []struct {
		key, label string
		p          float64
		note       string
	}{
		{"fast", "早く売る", 0.25, "予算を入れた人の、およそ4人に3人に届く価格"},
		{"balanced", "バランス", 0.5, "予算のまん中（中央値）"},
		{"high", "高めに粘る", 0.75, "予算が高めの、およそ4人に1人に届く価格"},
	}
	vals := make([]float64, len(defs))
	for i, d := range defs {
		vals[i] = percentile(sorted, d.p)
		if rivals >= manyRivals {
			vals[i] *= rivalDiscount
		}
	}
	bal := roundPrice(vals[1])
	u := priceUnit(float64(bal))
	fast := min(roundPrice(vals[0]), max(int(math.Floor(float64(bal)*0.9/u)*u), 300))
	high := max(roundPrice(vals[2]), int(math.Ceil(float64(bal)*1.1/u)*u))
	if top := sorted[len(sorted)-1]; high > top { // いちばん高い予算より上にはしない（ただしバランスより下にもならない）
		high = max(int(math.Floor(float64(top)/u)*u), bal)
	}
	prices := []int{fast, bal, high}

	out := make([]Strategy, 0, len(defs))
	for i, d := range defs {
		note := d.note
		if rivals >= manyRivals {
			note += fmt.Sprintf("。似た商品が%d件出品中なので、5%%下げています", rivals)
		}
		price := prices[i]
		n := reachCount(sorted, price)
		people, label := kCount(n)
		out = append(out, Strategy{
			Key: d.key, Label: d.label, Price: price, ReachPeople: people, ReachLabel: label,
			Ease: easeWords(float64(n)/float64(len(sorted)), rivals), Note: note,
		})
	}
	return out
}

// easeWords は売れやすさのことば。予算が届く人の割合と、ライバルの多さから。
func easeWords(share float64, rivals int) string {
	level := 0 // 0：売れやすい 1：ふつう 2：時間がかかりそう
	switch {
	case share >= 0.6:
		level = 0
	case share >= 0.35:
		level = 1
	default:
		level = 2
	}
	if rivals >= manyRivals*2 && level < 2 {
		level++ // 似た商品がとても多いと、同じ価格でも選ばれにくい
	}
	return []string{"売れやすい", "ふつう", "時間がかかりそう"}[level]
}

// ---- DB ----

// exclude はライバルの出品も外す人、alsoExclude は人数・予算・日ごとからだけ外す人（なければ uuid.Nil。誰も外さない）。
func (r *PostgresRepository) PriceInsightData(ctx context.Context, c SeekerCondition, exclude, alsoExclude uuid.UUID) (PriceInsightRaw, error) {
	b, err := r.q.PriceInsightBudgets(ctx, demanddb.PriceInsightBudgetsParams{
		CategoryCode: c.CategoryCode, ExcludeUserID: exclude, AlsoExcludeUserID: alsoExclude, ColorCode: c.ColorCode, GenderTarget: c.GenderTarget,
		FitMin: toInt32(c.FitHeightMin), FitMax: toInt32(c.FitHeightMax),
	})
	if err != nil {
		return PriceInsightRaw{}, fmt.Errorf("budgets: %w", err)
	}
	raw := PriceInsightRaw{People: int(b.People), Daily: map[string]int{}}
	for _, v := range b.Budgets {
		raw.Budgets = append(raw.Budgets, int(v))
	}
	before, err := r.q.PriceInsightPeopleBefore(ctx, demanddb.PriceInsightPeopleBeforeParams{
		CategoryCode: c.CategoryCode, ExcludeUserID: exclude, AlsoExcludeUserID: alsoExclude, ColorCode: c.ColorCode, GenderTarget: c.GenderTarget,
		FitMin: toInt32(c.FitHeightMin), FitMax: toInt32(c.FitHeightMax),
	})
	if err != nil {
		return PriceInsightRaw{}, fmt.Errorf("people before: %w", err)
	}
	raw.PeopleBefore = int(before)
	if raw.People > 0 { // 誰もいなければ日ごとは数えなくてよい
		days, err := r.q.PriceInsightDaily(ctx, demanddb.PriceInsightDailyParams{
			CategoryCode: c.CategoryCode, ExcludeUserID: exclude, AlsoExcludeUserID: alsoExclude, ColorCode: c.ColorCode, GenderTarget: c.GenderTarget,
			FitMin: toInt32(c.FitHeightMin), FitMax: toInt32(c.FitHeightMax),
		})
		if err != nil {
			return PriceInsightRaw{}, fmt.Errorf("daily: %w", err)
		}
		for _, d := range days {
			if d.Day.Valid {
				raw.Daily[d.Day.Time.Format(time.DateOnly)] = int(d.People)
			}
		}
	}
	rv, err := r.q.PriceInsightRivals(ctx, demanddb.PriceInsightRivalsParams{
		CategoryCode: c.CategoryCode, ExcludeUserID: exclude, ColorCode: c.ColorCode, GenderTarget: c.GenderTarget,
		FitMin: toInt32(c.FitHeightMin), FitMax: toInt32(c.FitHeightMax),
	})
	if err != nil {
		return PriceInsightRaw{}, fmt.Errorf("rivals: %w", err)
	}
	raw.Rivals, raw.RivalMedian = int(rv.Items), int(rv.PriceMedian)
	return raw, nil
}

var jst = time.FixedZone("Asia/Tokyo", 9*60*60)

// PriceInsightForItem は商品詳細の「着なくなったら」「値下げ交渉」用（GET /api/demand/price-insight?itemId=）。
// 数え方は PriceInsight と同じだが、外す人を「見ている人」ではなく「その商品の出品者」にする。
// 外す人は「出品者」と「見ている人」の両方。商品詳細の札の「探している人」（item の seekerLabels）も同じ 2 人を外すので、
// 見ている人が自分で探していても、札・カード・オファーの人数が同じになる（以前は札だけ見ている人を含み、20 人と 19 人にずれた）。
// 商品が見つからなければ PriceInsight と同じ（見ている人だけを外す）。
func (u *Usecase) PriceInsightForItem(ctx context.Context, uid string, itemID uuid.UUID, c SeekerCondition, price *int) (PriceInsight, error) {
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return PriceInsight{}, err
	}
	if v == nil {
		return PriceInsight{}, ErrNotRegistered
	}
	if u.insight == nil {
		return toPriceInsight(PriceInsightRaw{}, price, u.now()), nil
	}
	exclude, also := v.UserID, uuid.Nil
	if u.sellers != nil {
		seller, found, err := u.sellers.ItemSeller(ctx, itemID)
		if err != nil {
			return PriceInsight{}, fmt.Errorf("item seller: %w", err)
		}
		if found {
			if seller != v.UserID {
				also = v.UserID // 出品者でないとき、見ている人も外す
			}
			exclude = seller
		}
	}
	raw, err := u.insight.PriceInsightData(ctx, c, exclude, also)
	if err != nil {
		return PriceInsight{}, fmt.Errorf("price insight: %w", err)
	}
	// 人数は、商品ページの上の印（CountSeekersForItems）と同じ数え方にそろえる。
	// 条件での数え方（身長は「170cm前後」のまとまり）と、商品での数え方（合う身長の幅 ±2cm）は少しずれるので、
	// 同じ画面に 20 人と 19 人が並ばないように（2026-11-14）。予算・推移は条件での数え方のまま。
	if cnt, ok := u.sellers.(itemSeekerExcluder); ok && also != uuid.Nil {
		counts, err := cnt.CountSeekersForItemsExcluding(ctx, []uuid.UUID{itemID}, also)
		if err != nil {
			return PriceInsight{}, fmt.Errorf("item seekers: %w", err)
		}
		if n, found := counts[itemID]; found {
			raw.People = n
		}
	}
	return toPriceInsight(raw, price, u.now()), nil
}

// itemSeekerExcluder は商品ごとの「探している人」を、見ている人を外して数える頼みごと（PostgresRepository が満たす）。
type itemSeekerExcluder interface {
	CountSeekersForItemsExcluding(ctx context.Context, ids []uuid.UUID, viewer uuid.UUID) (map[uuid.UUID]int, error)
}

// ItemSeller は商品の出品者の ID（商品がなければ found = false）。
func (r *PostgresRepository) ItemSeller(ctx context.Context, itemID uuid.UUID) (uuid.UUID, bool, error) {
	id, err := r.q.ItemSellerID(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}
