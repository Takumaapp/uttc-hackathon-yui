package insight

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/insight/insightdb"
)

// PostgresRepository は sqlc が作ったコード（insightdb）を包んで、Repository を満たす。
type PostgresRepository struct{ q *insightdb.Queries }

func NewRepository(db insightdb.DBTX) *PostgresRepository {
	return &PostgresRepository{q: insightdb.New(db)}
}

func smallInt(p *int16) *int {
	if p == nil {
		return nil
	}
	n := int(*p)
	return &n
}

func intp(p *int32) *int {
	if p == nil {
		return nil
	}
	n := int(*p)
	return &n
}

func newItemRow(id uuid.UUID, title string, price *int32, status string, listedAt *time.Time, category string,
	color *string, gender string, fitMin, fitMax *int16, ref *int32, thumb string) ItemRow {
	it := ItemRow{ID: id, Title: title, Status: status, ListedAt: listedAt, Category: category, Color: color,
		Gender: gender, FitHeightMin: smallInt(fitMin), FitHeightMax: smallInt(fitMax), ReferencePrice: intp(ref), ThumbnailPath: thumb}
	if price != nil {
		it.Price = int(*price)
	}
	return it
}

func (r *PostgresRepository) ListItems(ctx context.Context, sellerID uuid.UUID) ([]ItemRow, error) {
	rows, err := r.q.ListInsightItems(ctx, sellerID)
	if err != nil {
		return nil, err
	}
	out := make([]ItemRow, 0, len(rows))
	for _, x := range rows {
		out = append(out, newItemRow(x.ID, x.Title, x.Price, x.Status, x.ListedAt, x.CategoryCode, x.ColorCode,
			x.GenderTarget, x.FitHeightMin, x.FitHeightMax, x.ReferencePrice, x.ThumbnailPath))
	}
	return out, nil
}

func (r *PostgresRepository) GetItem(ctx context.Context, itemID, sellerID uuid.UUID) (ItemRow, error) {
	x, err := r.q.GetInsightItem(ctx, insightdb.GetInsightItemParams{ItemID: itemID, SellerID: sellerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ItemRow{}, ErrNotFound
	}
	if err != nil {
		return ItemRow{}, err
	}
	return newItemRow(x.ID, x.Title, x.Price, x.Status, x.ListedAt, x.CategoryCode, x.ColorCode,
		x.GenderTarget, x.FitHeightMin, x.FitHeightMax, x.ReferencePrice, x.ThumbnailPath), nil
}

func (r *PostgresRepository) DailyCounts(ctx context.Context, ids []uuid.UUID, sellerID uuid.UUID, since time.Time) (map[uuid.UUID]map[string]DayCounts, error) {
	rows, err := r.q.ListInsightDailyCounts(ctx, insightdb.ListInsightDailyCountsParams{ItemIds: ids, Since: since, SellerID: sellerID})
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]map[string]DayCounts{}
	for _, x := range rows {
		m := out[x.ItemID]
		if m == nil {
			m = map[string]DayCounts{}
			out[x.ItemID] = m
		}
		c := m[x.Day]
		switch x.Kind {
		case "view":
			c.Views += int(x.N)
		case "like":
			c.Likes += int(x.N)
		case "save":
			c.Saves += int(x.N)
		}
		m[x.Day] = c
	}
	return out, nil
}
