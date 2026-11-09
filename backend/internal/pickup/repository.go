package pickup

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/pickup/pickupdb"
)

// PostgresRepository は sqlc が作ったコード（pickupdb）を包んで、Repository を満たす。
// items・item_media・categories・likes・item_saves・item_views は他のモジュールの表なので、読み取りだけ
// （読み取り専用の JOIN の例外。architecture.md）。書くのは自分の表 item_promotions だけ。
type PostgresRepository struct{ q *pickupdb.Queries }

func NewRepository(db pickupdb.DBTX) *PostgresRepository {
	return &PostgresRepository{q: pickupdb.New(db)}
}

func itemRow(id uuid.UUID, title string, price *int32, brand *string, category, categoryName string, parent *string,
	listedAt *time.Time, thumb string) ItemRow {
	r := ItemRow{ID: id, Title: title, Brand: brand, CategoryCode: category, CategoryName: categoryName, ParentCode: parent, ThumbnailPath: thumb}
	if price != nil {
		r.Price = int(*price)
	}
	if listedAt != nil {
		r.ListedAt = *listedAt
	}
	return r
}

func int16p(p *int) *int16 {
	if p == nil {
		return nil
	}
	n := int16(*p) //nolint:gosec // 身長（100〜230）
	return &n
}

func int32p(p *int) *int32 {
	if p == nil {
		return nil
	}
	n := int32(*p) //nolint:gosec // 価格（円）
	return &n
}

func (r *PostgresRepository) ThemeItems(ctx context.Context, q ThemeQuery) ([]ItemRow, error) {
	rows, err := r.q.ListThemeItems(ctx, pickupdb.ListThemeItemsParams{
		ViewerID: q.ViewerID, Category: q.Category, Color: q.Color, Gender: q.Gender,
		Height: int16p(q.Height), PriceMin: int32p(q.PriceMin), PriceMax: int32p(q.PriceMax), RowLimit: int32(q.Limit), //nolint:gosec // 30
	})
	if err != nil {
		return nil, err
	}
	out := make([]ItemRow, 0, len(rows))
	for _, x := range rows {
		out = append(out, itemRow(x.ID, x.Title, x.Price, x.Brand, x.CategoryCode, x.CategoryName, x.ParentCode, x.ListedAt, x.ThumbnailPath))
	}
	return out, nil
}

func (r *PostgresRepository) ActivePromoted(ctx context.Context, viewer *uuid.UUID, limit int) ([]ItemRow, error) {
	rows, err := r.q.ListActivePromoted(ctx, pickupdb.ListActivePromotedParams{ViewerID: viewer, RowLimit: int32(limit)}) //nolint:gosec // 200
	if err != nil {
		return nil, err
	}
	out := make([]ItemRow, 0, len(rows))
	for _, x := range rows {
		out = append(out, itemRow(x.ID, x.Title, x.Price, x.Brand, x.CategoryCode, x.CategoryName, x.ParentCode, x.ListedAt, x.ThumbnailPath))
	}
	return out, nil
}

func (r *PostgresRepository) PersonalPicks(ctx context.Context, userID uuid.UUID, minScore, limit int) ([]ItemRow, error) {
	rows, err := r.q.ListPersonalPicks(ctx, pickupdb.ListPersonalPicksParams{
		UserID: userID, MinScore: int32(minScore), RowLimit: int32(limit), //nolint:gosec // 小さな定数
	})
	if err != nil {
		return nil, err
	}
	out := make([]ItemRow, 0, len(rows))
	for _, x := range rows {
		out = append(out, itemRow(x.ID, x.Title, x.Price, x.Brand, x.CategoryCode, x.CategoryName, x.ParentCode, x.ListedAt, x.ThumbnailPath))
	}
	return out, nil
}

func (r *PostgresRepository) PromotionTarget(ctx context.Context, itemID uuid.UUID) (PromotionTarget, bool, error) {
	row, err := r.q.GetPromotionTarget(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PromotionTarget{}, false, nil
	}
	if err != nil {
		return PromotionTarget{}, false, err
	}
	return PromotionTarget{SellerID: row.SellerID, Status: row.Status, Hidden: row.Hidden}, true, nil
}

func (r *PostgresRepository) Promotion(ctx context.Context, itemID uuid.UUID) (Promotion, bool, error) {
	row, err := r.q.GetPromotion(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Promotion{}, false, nil
	}
	if err != nil {
		return Promotion{}, false, err
	}
	return Promotion{ItemID: row.ItemID, SellerID: row.SellerID, StartedAt: row.StartedAt, EndsAt: row.EndsAt}, true, nil
}

func (r *PostgresRepository) CountActivePromotions(ctx context.Context, sellerID uuid.UUID) (int, error) {
	n, err := r.q.CountActivePromotions(ctx, sellerID)
	return int(n), err
}

func (r *PostgresRepository) StartPromotion(ctx context.Context, itemID, sellerID uuid.UUID, days, maxActive int) (Promotion, bool, error) {
	row, err := r.q.StartPromotion(ctx, pickupdb.StartPromotionParams{
		ItemID: itemID, SellerID: sellerID, Days: int32(days), MaxActive: int32(maxActive), //nolint:gosec // 30・3
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Promotion{}, false, nil
	}
	if err != nil {
		return Promotion{}, false, err
	}
	return Promotion{ItemID: row.ItemID, SellerID: row.SellerID, StartedAt: row.StartedAt, EndsAt: row.EndsAt}, true, nil
}

func (r *PostgresRepository) StopPromotion(ctx context.Context, itemID, sellerID uuid.UUID) error {
	_, err := r.q.StopPromotion(ctx, pickupdb.StopPromotionParams{ItemID: itemID, SellerID: sellerID})
	return err
}
