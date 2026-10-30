package ai

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/ai/aidb"
)

// PriceFacts は価格提案の材料を DB から集める（読み取りだけ）。商品がなければ found = false。
func (r *PostgresRepository) PriceFacts(ctx context.Context, itemID uuid.UUID) (PriceFacts, bool, error) {
	row, err := r.q.GetPriceItem(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PriceFacts{}, false, nil
	}
	if err != nil {
		return PriceFacts{}, false, err
	}
	f := PriceFacts{
		ItemID: row.ID, SellerID: row.SellerID, Status: row.Status, Hidden: row.HiddenAt != nil, Title: row.Title,
		Genre: row.CategoryName, Views: int(row.Views), Likes: int(row.Likes), Saves: int(row.Saves),
	}
	if row.ColorName != nil {
		f.Genre = *row.ColorName + "・" + row.CategoryName
	}
	if row.Price != nil {
		f.Price = int(*row.Price)
	}
	if row.ListedAt != nil {
		f.ListedAt = *row.ListedAt
	}
	if row.PriceNegotiation == "ok" && row.PriceNegotiationMin != nil {
		m := int(*row.PriceNegotiationMin)
		f.NegotiationMin = &m
	}
	if f.Status != "listed" {
		return f, true, nil // 出品中でなければ、残りの材料はいらない
	}

	cat := row.CategoryCode
	trend, err := r.q.GetGenreDemandTrend(ctx, aidb.GetGenreDemandTrendParams{
		CategoryCode: &cat, SellerID: row.SellerID, ColorCode: row.ColorCode, GenderTarget: row.GenderTarget})
	if err != nil {
		return PriceFacts{}, false, err
	}
	f.PeopleNow, f.PeoplePrev = int(trend.PeopleNow), int(trend.PeoplePrev)

	budget, err := r.q.GetGenreBudget(ctx, aidb.GetGenreBudgetParams{
		CategoryCode: &cat, SellerID: row.SellerID, ColorCode: row.ColorCode, GenderTarget: row.GenderTarget})
	if err != nil {
		return PriceFacts{}, false, err
	}
	f.BudgetPeople, f.BudgetMedian = int(budget.People), int(budget.Median)

	comp, err := r.q.GetGenreCompetitors(ctx, aidb.GetGenreCompetitorsParams{
		CategoryCode: cat, ItemID: row.ID, ColorCode: row.ColorCode})
	if err != nil {
		return PriceFacts{}, false, err
	}
	f.Competitors, f.CompetitorMedian = int(comp.N), int(comp.Median)

	times, err := r.q.ListGenreViewTimes(ctx, cat)
	if err != nil {
		return PriceFacts{}, false, err
	}
	for _, t := range times {
		f.ViewTimes = append(f.ViewTimes, ViewTime{Dow: int(t.Dow), Hour: int(t.Hour), N: int(t.N)})
	}
	return f, true, nil
}

// CachedJobOutput は同じキャッシュのキーで since 以降に成功したジョブの output（なければ found = false）。
func (r *PostgresRepository) CachedJobOutput(ctx context.Context, jobType, cacheKey string, since time.Time) ([]byte, bool, error) {
	b, err := r.q.FindCachedJobOutput(ctx, aidb.FindCachedJobOutputParams{JobType: jobType, CacheKey: cacheKey, Since: since})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}
