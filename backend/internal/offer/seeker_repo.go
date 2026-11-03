package offer

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/offer/offerdb"
)

// LockSeekerItem は探している人へのオファーを送る前に、商品の行をロックして読む（トランザクションの中で）。
func (r *PostgresRepository) LockSeekerItem(ctx context.Context, id uuid.UUID) (SeekerItem, error) {
	row, err := r.queries(ctx).LockItemForSeekerSend(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return SeekerItem{}, ErrNotFound
	}
	if err != nil {
		return SeekerItem{}, err
	}
	it := SeekerItem{ID: row.ID, SellerID: row.SellerID, Status: row.Status, Hidden: row.HiddenAt != nil, Title: row.Title}
	if row.Price != nil {
		p := int(*row.Price)
		it.Price = &p
	}
	return it, nil
}

// Sends は商品への送信の履歴（新しい順）。
func (r *PostgresRepository) Sends(ctx context.Context, itemID uuid.UUID) ([]SendRecord, error) {
	rows, err := r.queries(ctx).ListSeekerSends(ctx, itemID)
	if err != nil {
		return nil, err
	}
	out := make([]SendRecord, len(rows))
	for i, s := range rows {
		out[i] = SendRecord{
			ID: s.ID, ListingPrice: int(s.ListingPrice), Price: int(s.Price), Message: s.Message,
			RecipientCount: int(s.RecipientCount), PurchasedCount: int(s.PurchasedCount), SentAt: s.SentAt,
		}
	}
	return out, nil
}

// NewRecipients は候補のうち、この商品の有効なオファーをまだ持っていない人を、ランダムな順に max 人まで返す。
func (r *PostgresRepository) NewRecipients(ctx context.Context, itemID uuid.UUID, candidates []uuid.UUID, max int) ([]uuid.UUID, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	return r.queries(ctx).FilterNewSeekerRecipients(ctx, offerdb.FilterNewSeekerRecipientsParams{
		UserIds: candidates, ItemID: itemID, MaxRows: int32(max), //nolint:gosec // 100 以下
	})
}

// InsertSend は送信を 1 件入れる。
func (r *PostgresRepository) InsertSend(ctx context.Context, itemID, sellerID uuid.UUID, listingPrice, price int, message string, recipients int) (uuid.UUID, time.Time, error) {
	row, err := r.queries(ctx).InsertSeekerSend(ctx, offerdb.InsertSeekerSendParams{
		ItemID: itemID, SellerID: sellerID,
		ListingPrice: int32(listingPrice), Price: int32(price), //nolint:gosec // 9,999,999 以下（DB の CHECK 制約もある）
		Message: message, RecipientCount: int32(recipients), //nolint:gosec // 100 以下
	})
	return row.ID, row.SentAt, err
}

// InsertSeekerOffers は受け取る人ぜんいんぶんの提案（はじめから approved）を 1 回の SQL で入れる。
func (r *PostgresRepository) InsertSeekerOffers(ctx context.Context, itemID, sellerID, sendID uuid.UUID, listingPrice, price int, message string, buyers []uuid.UUID) (int, error) {
	n, err := r.queries(ctx).InsertSeekerOffers(ctx, offerdb.InsertSeekerOffersParams{
		ItemID: itemID, SellerID: sellerID, SendID: sendID,
		ListingPrice: int32(listingPrice), Price: int32(price), //nolint:gosec // 同上
		Message: message, ValidHours: ValidHours, BuyerIds: buyers,
	})
	return int(n), err
}
