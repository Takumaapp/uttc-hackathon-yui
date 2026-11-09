package demand

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/demand/demanddb"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// 値下げ提案（2026-11-08。api-design.md 4.21、requirements.md「見張りと値下げ提案の決定事項」）。
// 「探している人はいるのに、まだ売れていない出品」の出品者に、価格を下げる案を出す。
// 需要の集計の定期ジョブ（15 分ごと）の中で同期的に通知を入れ、出品者が自分の商品ページを開いたときは、通知がなくても同じカードを出す（読むときに計算）。
//
// きまり（decidePriceHint。すべて満たすときだけ）：
//   - 出品中で、出品して 5 日以上たっている（SQL）
//   - この商品を探している人が 3 人以上（CountSeekersForItems と同じ数え方。3 人未満は人数を出さない・提案しない）
//   - いまの価格が、次のどちらか（または両方）より 10% 以上高い
//       予算の中心：予算を入れていた人が 3 人以上いるときだけ（500 円単位に丸めた値。画面に出す値と同じ）
//       似た出品の中央値：似た出品が 3 件以上のとき（100 円単位）
//   - 出品者がお知らせをオフにしていない（通知のときだけ。カードは出す）
// 提案する価格：高いほうの基準（下げ幅が小さいほう）に向かって 100 円単位に丸める。ただし
//   1 回で下げるのは 15% まで（15% を超えないよう 100 円単位に切り上げる）、「〇円まで」の下限（price_negotiation_min）より下には
//   しない、300 円（出品できる最低価格）より下にしない。いまの価格より 100 円以上安くならなければ提案しない。
// 頻度：同じ商品は 14 日に 1 回（通知）、1 人 1 日 1 件（売りどき・見張りと合わせて）、「このままにする」で 14 日は出さない・知らせない。
// 1 回のジョブで数える商品は多くても priceHintCandidates 件、提案の計算（SQL 数回）は priceHintEvaluations 件まで。

const (
	priceHintMinPeople  = 3   // 探している人の下限（k = 3）
	priceHintMinRivals  = 3   // 似た出品の中央値を使う最低の件数
	priceHintAbovePct   = 10  // 基準より何 % 高ければ「高い」とするか
	priceHintMaxStepPct = 15  // 1 回で下げる最大の割合
	priceHintUnit       = 100 // 提案は 100 円単位
	priceHintMinPrice   = 300 // 出品できる最低価格（item の minPrice と同じ）
	priceHintCandidates = 300 // 1 回のジョブで見る候補の商品の数
	// priceHintEvaluations は 1 回のジョブで、提案の計算（予算・似た出品の SQL）までする商品の数（探している人の多い順）
	priceHintEvaluations = 40
)

// PriceHintFacts は提案を決める材料（外には出さない）。
type PriceHintFacts struct {
	Price          int
	NegotiationMin *int
	People         int   // 探している人（正確な値）
	Budgets        []int // 1 人ごとの予算（小さい順）
	Rivals         int   // 似た出品の件数
	RivalMedian    int   // その価格の中央値
}

// PriceHint は GET /api/items/{itemId}/price-hint のカード（出品者本人にだけ）。
type PriceHint struct {
	CurrentPrice   int `json:"currentPrice"`
	SuggestedPrice int `json:"suggestedPrice"`
	// PeopleCount は探している人（3 人以上のときだけ提案するので、いつも 3 以上）
	PeopleCount int `json:"peopleCount"`
	// BudgetCenter・MarketMedian は、いまの価格が 10% 以上高い基準だけ入る（理由として見せる）
	BudgetCenter *int `json:"budgetCenter"`
	MarketMedian *int `json:"marketMedian"`
}

func round100(v int) int { return (v + priceHintUnit/2) / priceHintUnit * priceHintUnit }

func ceil100(v int) int { return (v + priceHintUnit - 1) / priceHintUnit * priceHintUnit }

// priceHintFloor は 1 回で下げてよい最低の価格（いまの価格の 85%。100 円単位に切り上げる）。
func priceHintFloor(price int) int {
	// 85% を割り算の前に 100 円単位へ切り上げる（先に切り捨てると、わずかに 15% を超えることがある）
	return (price*(100-priceHintMaxStepPct) + 100*priceHintUnit - 1) / (100 * priceHintUnit) * priceHintUnit
}

// decidePriceHint は上のきまりで、提案を出すか・いくらにするかを決める。
func decidePriceHint(f PriceHintFacts) (PriceHint, bool) {
	if f.People < priceHintMinPeople || f.Price < priceHintMinPrice {
		return PriceHint{}, false
	}
	hint := PriceHint{CurrentPrice: f.Price, PeopleCount: f.People}
	ref := 0
	if len(f.Budgets) >= minPeopleToShow {
		c := (int(percentile(f.Budgets, 0.5)) + budgetUnit/2) / budgetUnit * budgetUnit
		if c > 0 && f.Price*100 >= c*(100+priceHintAbovePct) {
			hint.BudgetCenter = &c
			ref = max(ref, c)
		}
	}
	if f.Rivals >= priceHintMinRivals && f.RivalMedian > 0 {
		m := round100(f.RivalMedian)
		if m > 0 && f.Price*100 >= m*(100+priceHintAbovePct) {
			hint.MarketMedian = &m
			ref = max(ref, m)
		}
	}
	if ref == 0 {
		return PriceHint{}, false
	}
	s := max(round100(ref), priceHintFloor(f.Price), priceHintMinPrice)
	if f.NegotiationMin != nil {
		s = max(s, ceil100(*f.NegotiationMin))
	}
	if s > f.Price-priceHintUnit { // 下げる意味がない（下限・1 回の幅のせいで、ほとんど下がらない）
		return PriceHint{}, false
	}
	hint.SuggestedPrice = s
	return hint, true
}

// ---- 部品 ----

// PriceHintItem は提案の候補の商品 1 つ。
type PriceHintItem struct {
	ID             uuid.UUID
	SellerID       uuid.UUID
	Title          string
	Price          int
	NegotiationMin *int
	CategoryCode   string
	CategoryName   string
	Condition      SeekerCondition // 探している人・予算・似た出品を数える条件（商品の色・対象・身長）
}

// priceHintStore は値下げ提案の DB の頼みごと（PostgresRepository が満たす。Repository に足すとテストの偽物を全部直すことになるので別にしている）。
type priceHintStore interface {
	PriceHintCandidates(ctx context.Context, dayStart time.Time, dayKey string, limit int) ([]PriceHintItem, error)
	OwnPriceHintItem(ctx context.Context, itemID, sellerID uuid.UUID) (PriceHintItem, bool, error)
	// PriceHintFacts は商品の条件の、予算（小さい順）・似た出品の数と中央値（出品者本人の行動・出品は数えない）。
	PriceHintFacts(ctx context.Context, it PriceHintItem) (budgets []int, rivals, rivalMedian int, err error)
	DismissPriceHint(ctx context.Context, itemID, sellerID uuid.UUID) (bool, error)
}

// itemSeekerCounter は商品ごとの「探している人」を数える（PostgresRepository の CountSeekersForItems）。
type itemSeekerCounter interface {
	CountSeekersForItems(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error)
}

func (u *Usecase) hintFacts(ctx context.Context, store priceHintStore, it PriceHintItem, people int) (PriceHintFacts, error) {
	budgets, rivals, median, err := store.PriceHintFacts(ctx, it)
	if err != nil {
		return PriceHintFacts{}, err
	}
	return PriceHintFacts{
		Price: it.Price, NegotiationMin: it.NegotiationMin, People: people,
		Budgets: budgets, Rivals: rivals, RivalMedian: median,
	}, nil
}

// PriceHint は出品者本人が商品ページを開いたときのカード（GET /api/items/{itemId}/price-hint）。
// 出せない（出品中でない・5 日たっていない・探している人が少ない・価格が高くない・「このままにする」から 14 日以内）ときは nil。
// 自分の商品でなければ ErrNotFound（ほかの人の商品があるかも教えない）。
func (u *Usecase) PriceHint(ctx context.Context, uid, itemID string) (*PriceHint, error) {
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, ErrNotRegistered
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return nil, ErrNotFound
	}
	store, ok := u.repo.(priceHintStore)
	counter, ok2 := u.repo.(itemSeekerCounter)
	if !ok || !ok2 {
		return nil, nil
	}
	it, found, err := store.OwnPriceHintItem(ctx, id, v.UserID)
	if err != nil {
		return nil, fmt.Errorf("price hint item: %w", err)
	}
	if !found {
		// 自分の商品なのに条件に合わない場合と、他人の商品を区別するため、持ち主の確認だけ別にする
		own, err := u.isOwnItem(ctx, id, v.UserID)
		if err != nil {
			return nil, err
		}
		if !own {
			return nil, ErrNotFound
		}
		return nil, nil
	}
	counts, err := counter.CountSeekersForItems(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, fmt.Errorf("count seekers: %w", err)
	}
	people := counts[id]
	if people < priceHintMinPeople {
		return nil, nil
	}
	facts, err := u.hintFacts(ctx, store, it, people)
	if err != nil {
		return nil, fmt.Errorf("price hint facts: %w", err)
	}
	if h, ok := decidePriceHint(facts); ok {
		return &h, nil
	}
	return nil, nil
}

// DismissPriceHint は「このままにする」（POST /api/items/{itemId}/price-hint/dismiss）。14 日は提案を出さない・知らせない。
func (u *Usecase) DismissPriceHint(ctx context.Context, uid, itemID string) error {
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return err
	}
	if v == nil {
		return ErrNotRegistered
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return ErrNotFound
	}
	store, ok := u.repo.(priceHintStore)
	if !ok {
		return ErrNotFound
	}
	done, err := store.DismissPriceHint(ctx, id, v.UserID)
	if err != nil {
		return fmt.Errorf("dismiss price hint: %w", err)
	}
	if !done {
		return ErrNotFound
	}
	return nil
}

func (u *Usecase) isOwnItem(ctx context.Context, itemID, userID uuid.UUID) (bool, error) {
	o, ok := u.repo.(ownItemChecker)
	if !ok {
		return false, nil
	}
	return o.IsOwnItem(ctx, itemID, userID)
}

// ownItemChecker は商品が自分のものか（PostgresRepository が満たす）。
type ownItemChecker interface {
	IsOwnItem(ctx context.Context, itemID, userID uuid.UUID) (bool, error)
}

// ErrNotFound は商品・見張りがない（または自分のものでない。404）。
var ErrNotFound = errors.New("not found")

// ---- 通知（ジョブ）----

// HintNotice は 1 人に送る値下げ提案（通知の中身を作る材料）。
type HintNotice struct {
	Item PriceHintItem
	Hint PriceHint
}

// buildPriceHintNotices は、1 人 1 件（探している人がいちばん多い商品）にして通知の中身を作る。
func buildPriceHintNotices(hints []HintNotice, dayStart time.Time) []notification.New {
	best := map[uuid.UUID]HintNotice{}
	for _, h := range hints {
		if b, ok := best[h.Item.SellerID]; !ok || h.Hint.PeopleCount > b.Hint.PeopleCount {
			best[h.Item.SellerID] = h
		}
	}
	day := dayStart.Format("2006-01-02")
	out := make([]notification.New, 0, len(best))
	for _, h := range best {
		out = append(out, notification.New{
			UserID:    h.Item.SellerID,
			Title:     priceHintTitle(h),
			Body:      fmt.Sprintf("いまの価格は%s。ワンタップで下げられます。いいね・保存した人にも値下げが届きます", yen(h.Hint.CurrentPrice)),
			LinkPath:  "/items/" + h.Item.ID.String(),
			Payload:   map[string]any{"itemId": h.Item.ID.String(), "people": h.Hint.PeopleCount, "price": h.Hint.CurrentPrice, "suggestedPrice": h.Hint.SuggestedPrice},
			DedupeKey: "day:" + day,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID.String() < out[j].UserID.String() })
	return out
}

func priceHintTitle(h HintNotice) string {
	reason := ""
	switch {
	case h.Hint.BudgetCenter != nil:
		reason = fmt.Sprintf("予算の中心は%sです。", yen(*h.Hint.BudgetCenter))
	case h.Hint.MarketMedian != nil:
		reason = fmt.Sprintf("似た出品の中央値は%sです。", yen(*h.Hint.MarketMedian))
	}
	return fmt.Sprintf("『%s』を探している人は%d人。%s%sにすると届きやすくなります",
		truncateTitle(h.Item.Title, 20), h.Hint.PeopleCount, reason, yen(h.Hint.SuggestedPrice))
}

// yen は 12800 → "¥12,800"。
func yen(n int) string {
	s := fmt.Sprint(n)
	out := []byte{}
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return "¥" + string(out)
}

// sendPriceHints は値下げ提案を入れ、入った件数を返す。失敗はログだけ（ジョブの集計は成功させる）。
func (u *Usecase) sendPriceHints(ctx context.Context, at time.Time) int {
	store, ok := u.repo.(priceHintStore)
	counter, ok2 := u.repo.(itemSeekerCounter)
	if u.sellNotifier == nil || !ok || !ok2 {
		return 0
	}
	y, m, d := at.In(jst).Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, jst)
	cands, err := store.PriceHintCandidates(ctx, dayStart, dayStart.Format("2006-01-02"), priceHintCandidates)
	if err != nil {
		slog.WarnContext(ctx, "price hint candidates failed", "err", err)
		return 0
	}
	if len(cands) == 0 {
		return 0
	}
	ids := make([]uuid.UUID, len(cands))
	for i, c := range cands {
		ids[i] = c.ID
	}
	counts, err := counter.CountSeekersForItems(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "price hint seekers failed", "err", err)
		return 0
	}
	// 探している人が 3 人以上の商品を、人数の多い順に priceHintEvaluations 件まで計算する
	var withPeople []PriceHintItem
	for _, c := range cands {
		if counts[c.ID] >= priceHintMinPeople {
			withPeople = append(withPeople, c)
		}
	}
	sort.SliceStable(withPeople, func(i, j int) bool { return counts[withPeople[i].ID] > counts[withPeople[j].ID] })
	if len(withPeople) > priceHintEvaluations {
		withPeople = withPeople[:priceHintEvaluations]
	}
	var hints []HintNotice
	for _, it := range withPeople {
		facts, err := u.hintFacts(ctx, store, it, counts[it.ID])
		if err != nil {
			slog.WarnContext(ctx, "price hint facts failed", "err", err, "itemId", it.ID)
			continue
		}
		if h, ok := decidePriceHint(facts); ok {
			hints = append(hints, HintNotice{Item: it, Hint: h})
		}
	}
	n, err := u.sellNotifier.NotifyEach(ctx, notification.TypePriceHint, buildPriceHintNotices(hints, dayStart))
	if err != nil {
		slog.WarnContext(ctx, "price hint notify failed", "err", err)
		return 0
	}
	return n
}

// ---- DB ----

func hintItemFrom(id, seller uuid.UUID, title string, price, negMin *int32, cat, catName string, color *string, gender string, fitMin, fitMax *int16) (PriceHintItem, bool) {
	if price == nil {
		return PriceHintItem{}, false
	}
	return PriceHintItem{
		ID: id, SellerID: seller, Title: title, Price: int(*price), NegotiationMin: intPtr(negMin),
		CategoryCode: cat, CategoryName: catName,
		Condition: SeekerCondition{CategoryCode: cat, ColorCode: color, GenderTarget: gender, FitHeightMin: intPtr(fitMin), FitHeightMax: intPtr(fitMax)},
	}, true
}

func (r *PostgresRepository) PriceHintCandidates(ctx context.Context, dayStart time.Time, dayKey string, limit int) ([]PriceHintItem, error) {
	rows, err := r.q.ListPriceHintCandidates(ctx, demanddb.ListPriceHintCandidatesParams{
		DayStart: dayStart, DayKey: dayKey, RowLimit: int32(limit), //nolint:gosec // 300 まで
	})
	if err != nil {
		return nil, err
	}
	out := make([]PriceHintItem, 0, len(rows))
	for _, row := range rows {
		if it, ok := hintItemFrom(row.ID, row.SellerID, row.Title, row.Price, row.PriceNegotiationMin, row.CategoryCode, row.CategoryName,
			row.ColorCode, row.GenderTarget, row.FitHeightMin, row.FitHeightMax); ok {
			out = append(out, it)
		}
	}
	return out, nil
}

func (r *PostgresRepository) OwnPriceHintItem(ctx context.Context, itemID, sellerID uuid.UUID) (PriceHintItem, bool, error) {
	row, err := r.q.GetOwnPriceHintItem(ctx, demanddb.GetOwnPriceHintItemParams{ItemID: itemID, SellerID: sellerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return PriceHintItem{}, false, nil
	}
	if err != nil {
		return PriceHintItem{}, false, err
	}
	it, ok := hintItemFrom(row.ID, row.SellerID, row.Title, row.Price, row.PriceNegotiationMin, row.CategoryCode, row.CategoryName,
		row.ColorCode, row.GenderTarget, row.FitHeightMin, row.FitHeightMax)
	return it, ok, nil
}

func (r *PostgresRepository) PriceHintFacts(ctx context.Context, it PriceHintItem) ([]int, int, int, error) {
	c := it.Condition
	b, err := r.q.PriceInsightBudgets(ctx, demanddb.PriceInsightBudgetsParams{
		CategoryCode: c.CategoryCode, ExcludeUserID: it.SellerID, ColorCode: c.ColorCode, GenderTarget: c.GenderTarget,
		FitMin: toInt32(c.FitHeightMin), FitMax: toInt32(c.FitHeightMax),
	})
	if err != nil {
		return nil, 0, 0, fmt.Errorf("budgets: %w", err)
	}
	budgets := make([]int, 0, len(b.Budgets))
	for _, v := range b.Budgets {
		budgets = append(budgets, int(v))
	}
	rv, err := r.q.PriceInsightRivals(ctx, demanddb.PriceInsightRivalsParams{
		CategoryCode: c.CategoryCode, ExcludeUserID: it.SellerID, ColorCode: c.ColorCode, GenderTarget: c.GenderTarget,
		FitMin: toInt32(c.FitHeightMin), FitMax: toInt32(c.FitHeightMax),
	})
	if err != nil {
		return nil, 0, 0, fmt.Errorf("rivals: %w", err)
	}
	return budgets, int(rv.Items), int(rv.PriceMedian), nil
}

func (r *PostgresRepository) DismissPriceHint(ctx context.Context, itemID, sellerID uuid.UUID) (bool, error) {
	n, err := r.q.DismissPriceHint(ctx, demanddb.DismissPriceHintParams{ItemID: itemID, SellerID: sellerID})
	return n > 0, err
}

func (r *PostgresRepository) IsOwnItem(ctx context.Context, itemID, userID uuid.UUID) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE id = $1 AND seller_id = $2 AND hidden_at IS NULL)`, itemID, userID).Scan(&ok)
	return ok, err
}
