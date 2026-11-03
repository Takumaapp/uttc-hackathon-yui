package offer

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/offer/offerdb"
	"github.com/uttc-hackathon/backend/internal/platform/database"
)

// DB は repository が使う DB（*pgxpool.Pool が満たす）。
type DB interface {
	offerdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository は sqlc が作ったコード（offerdb）を包む。
type PostgresRepository struct {
	db DB
	q  *offerdb.Queries
}

func NewRepository(db DB) *PostgresRepository {
	return &PostgresRepository{db: db, q: offerdb.New(db)}
}

func (r *PostgresRepository) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return database.InTx(ctx, r.db, fn)
}

// queries は、context に DB トランザクションが入っていればそれを使う。
func (r *PostgresRepository) queries(ctx context.Context) *offerdb.Queries {
	if tx, ok := database.TxFromContext(ctx); ok {
		return r.q.WithTx(tx)
	}
	return r.q
}

// Item は提案の前に読む商品（トランザクションの中なら行を共有ロックする）。なければ ErrNotFound。
func (r *PostgresRepository) Item(ctx context.Context, id uuid.UUID) (ItemRecord, error) {
	row, err := r.queries(ctx).GetOfferItem(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ItemRecord{}, ErrNotFound
	}
	if err != nil {
		return ItemRecord{}, err
	}
	rec := ItemRecord{
		ID: row.ID, SellerID: row.SellerID, Status: row.Status, Hidden: row.HiddenAt != nil, Title: row.Title,
		Negotiable: row.PriceNegotiation == "ok", CategoryCode: row.CategoryCode,
		ColorCode: row.ColorCode, MaterialCode: row.MaterialCode, GenderTarget: row.GenderTarget,
	}
	if row.Price != nil {
		p := int(*row.Price)
		rec.Price = &p
	}
	if row.FitHeightMin != nil && row.FitHeightMax != nil {
		lo, hi := int(*row.FitHeightMin), int(*row.FitHeightMax)
		rec.FitHeightMin, rec.FitHeightMax = &lo, &hi
	}
	return rec, nil
}

// Upsert は提案を入れる（同じ人・同じ商品の古い提案は同じ行を上書きして返事待ちに戻す）。
func (r *PostgresRepository) Upsert(ctx context.Context, itemID, buyerID, sellerID uuid.UUID, listingPrice, price int, message string) (uuid.UUID, error) {
	row, err := r.queries(ctx).UpsertOffer(ctx, offerdb.UpsertOfferParams{
		ItemID: itemID, BuyerID: buyerID, SellerID: sellerID,
		ListingPrice: int32(listingPrice), //nolint:gosec // 9,999,999 以下（呼ぶ前に確かめ、DB の CHECK 制約もある）
		Price:        int32(price),        //nolint:gosec // 同上
		Message:      message,
	})
	return row.ID, err
}

// Get は提案 1 件。なければ ErrNotFound。
func (r *PostgresRepository) Get(ctx context.Context, id uuid.UUID) (Record, error) {
	row, err := r.queries(ctx).GetOffer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	return toRecord(offerdb.ListOffersForSellerRow(row)), nil
}

// Mine は買い手の、その商品への提案。なければ ok = false。
func (r *PostgresRepository) Mine(ctx context.Context, itemID, buyerID uuid.UUID) (Record, bool, error) {
	row, err := r.queries(ctx).GetMyOfferForItem(ctx, offerdb.GetMyOfferForItemParams{ItemID: itemID, BuyerID: buyerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	return toRecord(offerdb.ListOffersForSellerRow(row)), true, nil
}

// ListForSeller は出品者の「届いた交渉」。itemID が nil なら全部の商品。
func (r *PostgresRepository) ListForSeller(ctx context.Context, sellerID uuid.UUID, itemID *uuid.UUID) ([]Record, error) {
	rows, err := r.queries(ctx).ListOffersForSeller(ctx, offerdb.ListOffersForSellerParams{
		SellerID: sellerID, ItemID: itemID, RowLimit: receivedLimit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]Record, len(rows))
	for i, row := range rows {
		out[i] = toRecord(row)
	}
	return out, nil
}

// Answer は返事待ちの提案に返事をする（承認なら期限を入れる）。すでに返事済みなら ok = false。
func (r *PostgresRepository) Answer(ctx context.Context, id, sellerID uuid.UUID, status string) (bool, error) {
	_, err := r.queries(ctx).AnswerOffer(ctx, offerdb.AnswerOfferParams{
		ID: id, SellerID: sellerID, Status: status, ValidHours: ValidHours,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Redeem は購入のときに transaction の usecase が呼ぶ（商品を sold にしたあと・同じ DB トランザクションの中で）。
// 買い手の、期限内の承認済みの提案があれば「買われた」にして、その値段を返す。
// そのあと、その商品の残りの提案（返事待ち・承認済み）を終わりにする（先に買った人が勝ち）。
func (r *PostgresRepository) Redeem(ctx context.Context, itemID, buyerID uuid.UUID) (int, bool, error) {
	q := r.queries(ctx)
	row, err := q.RedeemApprovedOffer(ctx, offerdb.RedeemApprovedOfferParams{ItemID: itemID, BuyerID: buyerID})
	found := true
	if errors.Is(err, pgx.ErrNoRows) {
		found, err = false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("redeem offer: %w", err)
	}
	if _, err := q.CloseOpenOffersForItem(ctx, itemID); err != nil {
		return 0, false, fmt.Errorf("close offers: %w", err)
	}
	if !found {
		return 0, false, nil
	}
	return int(row.Price), true, nil
}

func toRecord(row offerdb.ListOffersForSellerRow) Record {
	return Record{
		ID: row.ID, ItemID: row.ItemID, BuyerID: row.BuyerID, SellerID: row.SellerID,
		Direction: row.Direction, ListingPrice: int(row.ListingPrice), Price: int(row.Price), Message: row.Message, Status: row.Status,
		RespondedAt: row.RespondedAt, ExpiresAt: row.ExpiresAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		ItemTitle: row.ItemTitle, ItemStatus: row.ItemStatus, ThumbnailPath: row.ThumbnailPath, BuyerName: row.BuyerDisplayName,
	}
}
