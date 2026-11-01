package item

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/item/itemdb"
)

// 買った服・ワンタップ再出品の DB（relist.go の relistRepo を満たす）。

func (r *PostgresRepository) ListPurchased(ctx context.Context, buyerID uuid.UUID, cursor *Cursor, limit int) ([]PurchasedRecord, error) {
	arg := itemdb.ListPurchasedItemsParams{BuyerID: buyerID, RowLimit: int32(limit)} //nolint:gosec // limit は 51 まで
	if cursor != nil {
		at, id := cursor.ListedAt, cursor.ID
		arg.CursorAt, arg.CursorID = &at, &id
	}
	rows, err := r.q.ListPurchasedItems(ctx, arg)
	if err != nil {
		return nil, err
	}
	out := make([]PurchasedRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, PurchasedRecord{
			ID: row.ID, Title: row.Title, Price: int(row.Price), CompletedAt: row.CompletedAt,
			ThumbnailPath: row.ThumbnailPath, RelistStatus: row.RelistStatus,
		})
	}
	return out, nil
}

func (r *PostgresRepository) RelistSource(ctx context.Context, itemID, buyerID uuid.UUID) (RelistSource, error) {
	row, err := r.q.GetRelistSource(ctx, itemdb.GetRelistSourceParams{ItemID: itemID, BuyerID: buyerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return RelistSource{}, ErrNotFound
	}
	if err != nil {
		return RelistSource{}, err
	}
	f := ItemFields{
		Title: row.Title, Description: row.Description, CategoryCode: row.CategoryCode, ColorCode: row.ColorCode,
		MaterialCode: row.MaterialCode, Brand: row.Brand, SizeLabel: row.SizeLabel, Condition: int(row.Condition),
		GenderTarget: row.GenderTarget,
	}
	if row.FitHeightMin != nil && row.FitHeightMax != nil {
		src := "seller"
		if row.FitHeightSource != nil {
			src = *row.FitHeightSource
		}
		f.FitHeight = &FitHeight{Min: int(*row.FitHeightMin), Max: int(*row.FitHeightMax), Source: src}
	}
	photos, err := r.q.ListItemPhotosForCopy(ctx, &itemID)
	if err != nil {
		return RelistSource{}, err
	}
	out := RelistSource{Fields: f}
	for _, p := range photos {
		out.Photos = append(out.Photos, Media{Type: MediaPhoto, StoragePath: p.StoragePath, ContentType: p.ContentType, SizeBytes: p.SizeBytes})
	}
	return out, nil
}

func (r *PostgresRepository) RelistsOf(ctx context.Context, sourceID, sellerID uuid.UUID) ([]RelistRef, error) {
	rows, err := r.q.ListRelistsOf(ctx, itemdb.ListRelistsOfParams{SourceID: &sourceID, SellerID: sellerID})
	if err != nil {
		return nil, err
	}
	out := make([]RelistRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, RelistRef{ID: row.ID, Status: row.Status})
	}
	return out, nil
}

func (r *PostgresRepository) CreateRelistDraft(ctx context.Context, sellerID, sourceID uuid.UUID, f ItemFields, photos []Media) (uuid.UUID, bool, error) {
	var itemID uuid.UUID
	created := false
	err := r.inTx(ctx, func(q *itemdb.Queries) error {
		// 同時に押されたときのために、鍵をかけてから「もう再出品があるか」を見直す
		if err := q.LockRelist(ctx, itemdb.LockRelistParams{SourceID: sourceID, SellerID: sellerID}); err != nil {
			return err
		}
		existing, err := q.ListRelistsOf(ctx, itemdb.ListRelistsOfParams{SourceID: &sourceID, SellerID: sellerID})
		if err != nil {
			return err
		}
		for _, e := range existing {
			if e.Status == StatusListed || e.Status == StatusSold {
				return errRelistAlreadyListed
			}
		}
		for _, e := range existing {
			if e.Status == StatusStandby {
				itemID = e.ID
				return nil
			}
		}
		created = true
		arg := itemdb.InsertItemParams{
			SellerID: sellerID, Status: f.Status, Title: f.Title, Description: f.Description, CategoryCode: f.CategoryCode,
			ColorCode: f.ColorCode, MaterialCode: f.MaterialCode, Brand: f.Brand, SizeLabel: f.SizeLabel,
			Condition: int16(f.Condition), GenderTarget: f.GenderTarget, PriceNegotiation: f.PriceNegotiation, //nolint:gosec // 1〜6
		}
		if fh := f.FitHeight; fh != nil {
			arg.FitHeightMin, arg.FitHeightMax, arg.FitHeightSource = toInt16(&fh.Min), toInt16(&fh.Max), &fh.Source
		}
		id, err := q.InsertItem(ctx, arg)
		if err != nil {
			return err
		}
		itemID = id
		if err := q.SetRelistedFrom(ctx, itemdb.SetRelistedFromParams{ID: id, SourceID: &sourceID}); err != nil {
			return err
		}
		for i, p := range photos {
			if err := q.InsertCopiedMedia(ctx, itemdb.InsertCopiedMediaParams{
				ID: p.ID, OwnerID: sellerID, ItemID: &id, StoragePath: p.StoragePath, ContentType: p.ContentType,
				SizeBytes: p.SizeBytes, Position: toInt16(&i),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return itemID, created, err
}

func (r *PostgresRepository) RelistedFrom(ctx context.Context, itemID uuid.UUID) (*uuid.UUID, error) {
	id, err := r.q.GetRelistedFrom(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil || id == uuid.Nil {
		return nil, err
	}
	return &id, nil
}
