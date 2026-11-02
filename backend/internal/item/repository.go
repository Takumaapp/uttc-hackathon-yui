package item

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/item/itemdb"
)

// DB は repository が使う DB（*pgxpool.Pool がこれを満たす）。
// 出品では「商品を作る」と「写真を紐づける」を 1 つのトランザクションで行うので、Begin も使う。
type DB interface {
	itemdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository は sqlc が作ったコード（itemdb）を包んで、Repository を満たす。
type PostgresRepository struct {
	db DB
	q  *itemdb.Queries
}

func NewRepository(db DB) *PostgresRepository {
	return &PostgresRepository{db: db, q: itemdb.New(db)}
}

func (r *PostgresRepository) Search(ctx context.Context, p SearchParams) ([]Summary, int, error) {
	arg := itemdb.SearchItemsParams{
		IncludeSold:  p.IncludeSold,
		Category:     p.Category,
		Colors:       p.Colors, // nil なら SQL では NULL になり、色で絞り込まない
		Size:         p.Size,
		Height:       toInt16(p.Height),
		Gender:       p.Gender,
		Materials:    p.Materials, // nil なら SQL では NULL になり、素材で絞り込まない
		ConditionMin: toInt16(p.ConditionMin),
		PriceMin:     toInt32(p.PriceMin),
		PriceMax:     toInt32(p.PriceMax),
		Sort:         string(p.Sort),
		RowLimit:     int32(p.Limit),
		ViewerID:     p.ViewerID,
		ViewerHeight: toInt16(p.ViewerHeight),
		ViewerTarget: p.ViewerTarget,
		AsOf:         p.AsOf,
	}
	for _, k := range p.Keywords {
		arg.Keywords = append(arg.Keywords, escapeLike(k))
	}
	if c := p.Cursor; c != nil {
		price, likes, views, demand := int32(c.Price), int32(c.Likes), int32(c.Views), int32(c.Demand)
		arg.CursorID = &c.ID
		arg.CursorListedAt = &c.ListedAt
		arg.CursorPrice = &price
		arg.CursorLikes = &likes
		arg.CursorViews = &views
		arg.CursorDemand = &demand
		score := c.Score
		if score == "" {
			score = "0"
		}
		arg.CursorScore = &score
	}

	rows, err := r.q.SearchItems(ctx, arg)
	if err != nil {
		return nil, 0, err
	}

	items := make([]Summary, 0, len(rows))
	total := 0
	for _, row := range rows {
		total = int(row.TotalCount) // どの行にも同じ「全体の件数」が入っている
		items = append(items, Summary{
			ID:     row.ID,
			Title:  row.Title,
			Status: row.Status,
			// 出品中・売り切れの商品は価格と出品時刻が必ずある（DB の CHECK 制約で保証）
			Price: int(*row.Price),
			// pgx はパソコンの時間帯で時刻を返すので、API の決まり（UTC）にそろえる
			ListedAt:      row.ListedAt.UTC(),
			HasVideo:      row.HasVideo,
			LikeCount:     int(row.LikeCount),
			LikedByMe:     row.LikedByMe,
			SavedByMe:     row.SavedByMe,
			ThumbnailPath: row.ThumbnailPath, // URL にするのは usecase（保存場所の種類を repository は知らない）
			ViewCount:     int(row.ViewCount),
			DemandPeople:  int(row.DemandPeople),
			RecScore:      row.RecScore,
		})
	}
	if err := r.fillDiscounts(ctx, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *PostgresRepository) Masters(ctx context.Context) (Masters, error) {
	cats, err := r.q.ListCategories(ctx)
	if err != nil {
		return Masters{}, err
	}
	colors, err := r.q.ListColors(ctx)
	if err != nil {
		return Masters{}, err
	}
	mats, err := r.q.ListMaterials(ctx)
	if err != nil {
		return Masters{}, err
	}
	var m Masters
	for _, c := range cats {
		m.Categories = append(m.Categories, Category{Code: c.Code, NameJa: c.NameJa, ParentCode: c.ParentCode})
	}
	for _, c := range colors {
		m.Colors = append(m.Colors, ColorRef{Code: c.Code, NameJa: c.NameJa, Hex: c.Hex})
	}
	for _, c := range mats {
		m.Materials = append(m.Materials, CodeName{Code: c.Code, NameJa: c.NameJa})
	}
	return m, nil
}

func (r *PostgresRepository) CreateMedia(ctx context.Context, media []Media) error {
	return r.inTx(ctx, func(q *itemdb.Queries) error {
		for _, m := range media {
			err := q.CreateMedia(ctx, itemdb.CreateMediaParams{
				ID:          m.ID,
				OwnerID:     m.OwnerID,
				MediaType:   m.Type,
				StoragePath: m.StoragePath,
				ContentType: m.ContentType,
				SizeBytes:   m.SizeBytes,
				DurationSec: toInt16(m.DurationSec),
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *PostgresRepository) MediaByIDs(ctx context.Context, ids []uuid.UUID) ([]Media, error) {
	rows, err := r.q.GetMediaByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	media := make([]Media, 0, len(rows))
	for _, row := range rows {
		media = append(media, Media{
			ID:           row.ID,
			OwnerID:      row.OwnerID,
			ItemID:       row.ItemID,
			Type:         row.MediaType,
			StoragePath:  row.StoragePath,
			ContentType:  row.ContentType,
			SizeBytes:    row.SizeBytes,
			UploadStatus: row.UploadStatus,
			DurationSec:  fromInt16(row.DurationSec),
		})
	}
	return media, nil
}

func (r *PostgresRepository) MarkMediaUploaded(ctx context.Context, id uuid.UUID, sizeBytes int64) (Media, error) {
	row, err := r.q.MarkMediaUploaded(ctx, itemdb.MarkMediaUploadedParams{ID: id, SizeBytes: sizeBytes})
	if errors.Is(err, pgx.ErrNoRows) {
		return Media{}, ErrNotFound
	}
	if err != nil {
		return Media{}, err
	}
	return Media{
		ID:           row.ID,
		OwnerID:      row.OwnerID,
		ItemID:       row.ItemID,
		Type:         row.MediaType,
		StoragePath:  row.StoragePath,
		ContentType:  row.ContentType,
		SizeBytes:    row.SizeBytes,
		UploadStatus: row.UploadStatus,
		DurationSec:  fromInt16(row.DurationSec),
	}, nil
}

func (r *PostgresRepository) CreateItem(ctx context.Context, sellerID uuid.UUID, f ItemFields, mediaIDs []uuid.UUID) (uuid.UUID, error) {
	var itemID uuid.UUID
	err := r.inTx(ctx, func(q *itemdb.Queries) error {
		arg := itemdb.InsertItemParams{
			SellerID:            sellerID,
			Status:              f.Status,
			Title:               f.Title,
			Description:         f.Description,
			CategoryCode:        f.CategoryCode,
			ColorCode:           f.ColorCode,
			MaterialCode:        f.MaterialCode,
			Brand:               f.Brand,
			SizeLabel:           f.SizeLabel,
			Condition:           int16(f.Condition),
			Price:               toInt32(f.Price),
			ShippingMethod:      f.ShippingMethod,
			GenderTarget:        f.GenderTarget,
			SourceAiJobID:       f.SourceAIJobID,
			PriceNegotiation:    f.PriceNegotiation,
			PriceNegotiationMin: toInt32(f.PriceNegotiationMin),
		}
		if ref := f.Reference; ref != nil {
			price, at := int32(ref.Price), ref.At
			arg.ReferencePrice, arg.ReferencePriceAt = &price, &at
			arg.ReferencePriceSource, arg.ReferencePriceUrl = nonEmpty(ref.SourceTitle), nonEmpty(ref.SourceURL)
		}
		if fh := f.FitHeight; fh != nil {
			arg.FitHeightMin, arg.FitHeightMax, arg.FitHeightSource = toInt16(&fh.Min), toInt16(&fh.Max), &fh.Source
		}
		id, err := q.InsertItem(ctx, arg)
		if err != nil {
			return err
		}
		itemID = id
		return attachAll(ctx, q, id, sellerID, mediaIDs)
	})
	return itemID, err
}

func (r *PostgresRepository) UpdateItem(ctx context.Context, id, sellerID uuid.UUID, f ItemFields, mediaIDs []uuid.UUID) error {
	return r.inTx(ctx, func(q *itemdb.Queries) error {
		// usecase が「いまの値 ＋ 送られた値」を全部そろえて渡すので、すべての列を書く（set_* も true）
		arg := itemdb.UpdateItemParams{
			ID:                  id,
			Title:               &f.Title,
			Description:         &f.Description,
			CategoryCode:        &f.CategoryCode,
			ColorCode:           f.ColorCode,
			MaterialCode:        f.MaterialCode,
			SetBrand:            true,
			Brand:               f.Brand,
			SetSizeLabel:        true,
			SizeLabel:           f.SizeLabel,
			Condition:           toInt16(&f.Condition),
			Price:               toInt32(f.Price),
			ShippingMethod:      f.ShippingMethod,
			GenderTarget:        &f.GenderTarget,
			SetFitHeight:        true,
			Status:              &f.Status,
			PriceNegotiation:    f.PriceNegotiation,
			PriceNegotiationMin: toInt32(f.PriceNegotiationMin),
		}
		if fh := f.FitHeight; fh != nil {
			arg.FitHeightMin, arg.FitHeightMax, arg.FitHeightSource = toInt16(&fh.Min), toInt16(&fh.Max), &fh.Source
		}
		if err := q.UpdateItem(ctx, arg); err != nil {
			return err
		}
		if mediaIDs == nil {
			return nil // 写真・動画は変えない
		}
		// 並び順の重なり（UNIQUE (item_id, position)）を避けるため、いったん全部はずしてから付け直す
		if err := q.DetachAllMedia(ctx, &id); err != nil {
			return err
		}
		return attachAll(ctx, q, id, sellerID, mediaIDs)
	})
}

// attachAll は mediaIDs をこの順番（position 0, 1, …）で商品に紐づける。
// 1 つでも紐づけられなければ ErrMediaChanged（呼んだ側のトランザクションごと取り消される）。
func attachAll(ctx context.Context, q *itemdb.Queries, itemID, ownerID uuid.UUID, mediaIDs []uuid.UUID) error {
	for i, mid := range mediaIDs {
		pos := int16(i)
		n, err := q.AttachMedia(ctx, itemdb.AttachMediaParams{ItemID: &itemID, Position: &pos, ID: mid, OwnerID: ownerID})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrMediaChanged
		}
	}
	return nil
}

func (r *PostgresRepository) GetItem(ctx context.Context, id uuid.UUID, viewerID *uuid.UUID) (ItemRecord, error) {
	row, err := r.q.GetItemDetail(ctx, itemdb.GetItemDetailParams{ID: id, ViewerID: viewerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ItemRecord{}, ErrNotFound
	}
	if err != nil {
		return ItemRecord{}, err
	}
	media, err := r.q.ListItemMedia(ctx, &id)
	if err != nil {
		return ItemRecord{}, err
	}

	d := Detail{
		ID:                  row.ID,
		Title:               row.Title,
		Description:         row.Description,
		Status:              row.Status,
		Price:               fromInt32(row.Price),
		Category:            CodeName{Code: row.CategoryCode, NameJa: row.CategoryName},
		Brand:               row.Brand,
		SizeLabel:           row.SizeLabel,
		Condition:           int(row.Condition),
		GenderTarget:        row.GenderTarget,
		ShippingMethod:      row.ShippingMethod,
		PriceNegotiation:    row.PriceNegotiation,
		PriceNegotiationMin: fromInt32(row.PriceNegotiationMin),
		Seller: Seller{
			ID:            row.SellerID,
			DisplayName:   row.SellerDisplayName,
			AvatarURL:     row.SellerAvatarUrl,
			ReviewSummary: ReviewSummary{Good: int(row.SellerGood), Normal: int(row.SellerNormal), Bad: int(row.SellerBad)},
		},
		LikeCount:            int(row.LikeCount),
		LikedByMe:            row.LikedByMe,
		SavedByMe:            row.SavedByMe,
		CreatedAt:            row.CreatedAt.UTC(),
		Inherited:            row.Relisted,
		ReferencePrice:       fromInt32(row.ReferencePrice),
		ReferencePriceSource: row.ReferencePriceSource,
		ReferencePriceURL:    row.ReferencePriceUrl,
	}
	if d.Price != nil {
		d.ReferenceDiscountPercent = DiscountPercent(*d.Price, d.ReferencePrice)
	}
	// 取引の当事者でなければ、SQL が「全部 0 の UUID」を返す（item.sql の GetItemDetail）
	if row.MyTransactionID != uuid.Nil {
		txID := row.MyTransactionID
		d.TransactionID = &txID
	}
	if row.ColorCode != nil && row.ColorName != nil && row.ColorHex != nil {
		d.Color = &ColorRef{Code: *row.ColorCode, NameJa: *row.ColorName, Hex: *row.ColorHex}
	}
	if row.MaterialCode != nil && row.MaterialName != nil {
		d.Material = &CodeName{Code: *row.MaterialCode, NameJa: *row.MaterialName}
	}
	// 合う身長の幅は「3 つともある」か「3 つともない」（DB の CHECK 制約で保証）
	if row.FitHeightMin != nil && row.FitHeightMax != nil && row.FitHeightSource != nil {
		d.FitHeight = &FitHeight{Min: int(*row.FitHeightMin), Max: int(*row.FitHeightMax), Source: *row.FitHeightSource}
	}
	if row.ListedAt != nil {
		t := row.ListedAt.UTC()
		d.ListedAt = &t
	}

	rec := ItemRecord{Detail: d, SellerID: row.SellerID, Hidden: row.HiddenAt != nil}
	for _, m := range media {
		sm := StoredMedia{
			ID:            m.ID,
			Type:          m.MediaType,
			StoragePath:   m.StoragePath,
			ThumbnailPath: m.ThumbnailPath,
			DurationSec:   fromInt16(m.DurationSec),
		}
		if m.Position != nil { // 紐づいたメディアは position が必ずある（DB の CHECK 制約）
			sm.Position = int(*m.Position)
		}
		rec.Media = append(rec.Media, sm)
	}
	return rec, nil
}

func (r *PostgresRepository) ItemHistory(ctx context.Context, id uuid.UUID) (ItemHistory, error) {
	row, err := r.q.GetItemHistory(ctx, id)
	if err != nil {
		return ItemHistory{}, err
	}
	return ItemHistory{HasTransaction: row.HasTransaction, HasActiveTransaction: row.HasActiveTransaction, HasDM: row.HasDm}, nil
}

func (r *PostgresRepository) DeleteItem(ctx context.Context, id uuid.UUID) error {
	return r.q.DeleteItem(ctx, id)
}

func (r *PostgresRepository) HideItem(ctx context.Context, id uuid.UUID) error {
	return r.q.HideItem(ctx, id)
}

func (r *PostgresRepository) ListSellerItems(ctx context.Context, sellerID uuid.UUID, status *string, cursor *Cursor, limit int) ([]MySummary, error) {
	arg := itemdb.ListSellerItemsParams{SellerID: sellerID, Status: status, RowLimit: int32(limit)}
	if cursor != nil {
		arg.CursorID = &cursor.ID
		arg.CursorCreatedAt = &cursor.ListedAt // 「自分の出品」のカーソルには作った時刻が入っている
	}
	rows, err := r.q.ListSellerItems(ctx, arg)
	if err != nil {
		return nil, err
	}
	items := make([]MySummary, 0, len(rows))
	for _, row := range rows {
		s := MySummary{
			ID:            row.ID,
			Title:         row.Title,
			Price:         fromInt32(row.Price),
			Status:        row.Status,
			HasVideo:      row.HasVideo,
			LikeCount:     int(row.LikeCount),
			ViewCount:     int(row.ViewCount),
			SaveCount:     int(row.SaveCount),
			CreatedAt:     row.CreatedAt.UTC(),
			ThumbnailPath: row.ThumbnailPath,
		}
		if row.ListedAt != nil {
			t := row.ListedAt.UTC()
			s.ListedAt = &t
		}
		items = append(items, s)
	}
	return items, nil
}

// inTx は fn を 1 つのトランザクションの中で動かす。fn がエラーを返したら全部取り消す。
func (r *PostgresRepository) inTx(ctx context.Context, fn func(q *itemdb.Queries) error) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // Commit のあとの Rollback は何もしない
	if err := fn(r.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// escapeLike は、利用者が入力した % と _ を「ただの文字」として扱うようにする。
// そのままだと LIKE の「何でもよい」の意味になってしまうため。
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func toInt16(p *int) *int16 {
	if p == nil {
		return nil
	}
	v := int16(*p)
	return &v
}

func toInt32(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(*p)
	return &v
}

func fromInt16(p *int16) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

func fromInt32(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

// =========================================================
// いいね・保存・閲覧
// =========================================================

func (r *PostgresRepository) ReactionTarget(ctx context.Context, id uuid.UUID) (ReactionTarget, error) {
	row, err := r.q.GetItemReactionTarget(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReactionTarget{}, ErrNotFound
	}
	if err != nil {
		return ReactionTarget{}, err
	}
	return ReactionTarget{
		SellerID:     row.SellerID,
		Status:       row.Status,
		Hidden:       row.HiddenAt != nil,
		CategoryCode: row.CategoryCode,
		ColorCode:    row.ColorCode,
		MaterialCode: row.MaterialCode,
		GenderTarget: row.GenderTarget,
		FitHeightMin: fromInt16(row.FitHeightMin),
		FitHeightMax: fromInt16(row.FitHeightMax),
	}, nil
}

func (r *PostgresRepository) AddLike(ctx context.Context, userID, itemID uuid.UUID) (bool, error) {
	n, err := r.q.AddLike(ctx, itemdb.AddLikeParams{UserID: userID, ItemID: itemID})
	return n == 1, err
}

func (r *PostgresRepository) RemoveLike(ctx context.Context, userID, itemID uuid.UUID) error {
	return r.q.RemoveLike(ctx, itemdb.RemoveLikeParams{UserID: userID, ItemID: itemID})
}

func (r *PostgresRepository) CountLikes(ctx context.Context, itemID uuid.UUID) (int, error) {
	n, err := r.q.CountLikes(ctx, itemID)
	return int(n), err
}

func (r *PostgresRepository) AddSave(ctx context.Context, userID, itemID uuid.UUID) (bool, error) {
	n, err := r.q.AddSave(ctx, itemdb.AddSaveParams{UserID: userID, ItemID: itemID})
	return n == 1, err
}

func (r *PostgresRepository) RemoveSave(ctx context.Context, userID, itemID uuid.UUID) error {
	return r.q.RemoveSave(ctx, itemdb.RemoveSaveParams{UserID: userID, ItemID: itemID})
}

func (r *PostgresRepository) TouchView(ctx context.Context, itemID, userID uuid.UUID) (bool, error) {
	newToday, err := r.q.TouchItemView(ctx, itemdb.TouchItemViewParams{ItemID: itemID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // 今日すでに見ていた
	}
	return newToday, err
}

func (r *PostgresRepository) AddFeedView(ctx context.Context, itemID, userID uuid.UUID) error {
	return r.q.AddFeedView(ctx, itemdb.AddFeedViewParams{ItemID: itemID, UserID: userID})
}

func (r *PostgresRepository) ListReacted(ctx context.Context, kind string, userID uuid.UUID, cursor *Cursor, limit int) ([]Summary, error) {
	arg := itemdb.ListReactedItemsParams{Kind: kind, UserID: userID, RowLimit: int32(limit)}
	if cursor != nil {
		arg.CursorID = &cursor.ID
		arg.CursorAt = &cursor.ListedAt
	}
	rows, err := r.q.ListReactedItems(ctx, arg)
	if err != nil {
		return nil, err
	}
	items := make([]Summary, 0, len(rows))
	for _, row := range rows {
		items = append(items, Summary{
			ID:            row.ID,
			Title:         row.Title,
			Status:        row.Status,
			Price:         int(*row.Price),    // 出品中・売り切れだけなので必ずある（DB の CHECK 制約）
			ListedAt:      row.ListedAt.UTC(), // 同上
			HasVideo:      row.HasVideo,
			LikeCount:     int(row.LikeCount),
			LikedByMe:     row.LikedByMe,
			SavedByMe:     row.SavedByMe,
			ThumbnailPath: row.ThumbnailPath,
			ReactedAt:     row.ReactedAt.UTC(),
		})
	}
	if err := r.fillDiscounts(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

// PriceDropRecipients は値下げを知らせる人（この商品をいいね・保存した人。出品者本人は除く。多くても limit 人）。
func (r *PostgresRepository) PriceDropRecipients(ctx context.Context, itemID, sellerID uuid.UUID, limit int) ([]PriceDropRecipient, error) {
	rows, err := r.q.ListPriceDropRecipients(ctx, itemdb.ListPriceDropRecipientsParams{ItemID: itemID, SellerID: sellerID, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]PriceDropRecipient, 0, len(rows))
	for _, row := range rows {
		out = append(out, PriceDropRecipient{UserID: row.UserID, Saved: row.Saved})
	}
	return out, nil
}

// PriceDropAudience は、この商品をいいね・保存した人の数（出品者本人は除く）。
func (r *PostgresRepository) PriceDropAudience(ctx context.Context, itemID, sellerID uuid.UUID) (int, error) {
	n, err := r.q.CountPriceDropRecipients(ctx, itemdb.CountPriceDropRecipientsParams{ItemID: itemID, SellerID: sellerID})
	return int(n), err
}

// VideoFeed は動画フィードを読む（GET /api/feed/videos）。
func (r *PostgresRepository) VideoFeed(ctx context.Context, p FeedParams) ([]feedRow, error) {
	arg := itemdb.ListVideoFeedParams{
		ViewerID:     p.ViewerID,
		ViewerHeight: toInt16(p.ViewerHeight),
		ViewerTarget: p.ViewerTarget,
		RowLimit:     int32(p.Limit),
	}
	if c := p.Cursor; c != nil {
		score := int32(c.Demand)
		arg.CursorID = &c.ID
		arg.CursorScore = &score
		arg.CursorListedAt = &c.ListedAt
	}
	rows, err := r.q.ListVideoFeed(ctx, arg)
	if err != nil {
		return nil, err
	}
	out := make([]feedRow, 0, len(rows))
	for _, row := range rows {
		it := FeedItem{
			ID:           row.ID,
			Title:        row.Title,
			Price:        int(*row.Price),    // 出品中だけなので必ずある（DB の CHECK 制約）
			ListedAt:     row.ListedAt.UTC(), // 同上
			Brand:        row.Brand,
			SizeLabel:    row.SizeLabel,
			GenderTarget: row.GenderTarget,
			Video:        FeedVideo{DurationSec: fromInt16(row.VideoDurationSec)},
			Seller:       FeedSeller{DisplayName: row.SellerName},
			LikeCount:    int(row.LikeCount),
			LikedByMe:    row.LikedByMe,
			SavedByMe:    row.SavedByMe,
			CommentCount: int(row.CommentCount),
			FitsMe:       row.FitsMe != nil && *row.FitsMe,
			matchScore:   int(row.MatchScore),
		}
		if row.FitHeightMin != nil && row.FitHeightMax != nil {
			it.FitHeight = &FitRange{Min: int(*row.FitHeightMin), Max: int(*row.FitHeightMax)}
		}
		out = append(out, feedRow{FeedItem: it, VideoPath: row.VideoPath, PosterPath: row.PosterPath})
	}
	return out, nil
}

// ListFromMySearches は「あなたの検索から生まれた新着」（本人の過去 30 日の検索のあとに出品された、条件に合う商品）。
func (r *PostgresRepository) ListFromMySearches(ctx context.Context, userID uuid.UUID, limit int) ([]Summary, error) {
	rows, err := r.q.ListFromMySearches(ctx, itemdb.ListFromMySearchesParams{UserID: userID, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]Summary, 0, len(rows))
	for _, row := range rows {
		items = append(items, Summary{
			ID:            row.ID,
			Title:         row.Title,
			Status:        row.Status,
			Price:         int(*row.Price),    // 出品中だけなので必ずある（DB の CHECK 制約）
			ListedAt:      row.ListedAt.UTC(), // 同上
			HasVideo:      row.HasVideo,
			LikeCount:     int(row.LikeCount),
			LikedByMe:     row.LikedByMe,
			SavedByMe:     row.SavedByMe,
			ThumbnailPath: row.ThumbnailPath,
		})
	}
	if err := r.fillDiscounts(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

// ListCoViewed は「この商品を見た人は、こんな商品も見ています」（db/queries/item.sql の ListCoViewedItems）。
func (r *PostgresRepository) ListCoViewed(ctx context.Context, itemID uuid.UUID, viewerID *uuid.UUID, minCoViewers, limit int) ([]Summary, error) {
	rows, err := r.q.ListCoViewedItems(ctx, itemdb.ListCoViewedItemsParams{
		ItemID: itemID, ViewerID: viewerID, MinCoViewers: int32(minCoViewers), RowLimit: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	items := make([]Summary, 0, len(rows))
	for _, row := range rows {
		items = append(items, Summary{
			ID:            row.ID,
			Title:         row.Title,
			Status:        row.Status,
			Price:         int(*row.Price),    // 出品中だけなので必ずある（DB の CHECK 制約）
			ListedAt:      row.ListedAt.UTC(), // 同上
			HasVideo:      row.HasVideo,
			LikeCount:     int(row.LikeCount),
			LikedByMe:     row.LikedByMe,
			SavedByMe:     row.SavedByMe,
			ThumbnailPath: row.ThumbnailPath,
			CoViewers:     int(row.CoViewers),
		})
	}
	if err := r.fillDiscounts(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

// ListSimilar は「似た商品」（db/queries/item.sql の ListSimilarItems）。
func (r *PostgresRepository) ListSimilar(ctx context.Context, itemID uuid.UUID, viewerID *uuid.UUID, limit int) ([]Summary, error) {
	rows, err := r.q.ListSimilarItems(ctx, itemdb.ListSimilarItemsParams{ItemID: itemID, ViewerID: viewerID, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]Summary, 0, len(rows))
	for _, row := range rows {
		items = append(items, Summary{
			ID:            row.ID,
			Title:         row.Title,
			Status:        row.Status,
			Price:         int(*row.Price),
			ListedAt:      row.ListedAt.UTC(),
			HasVideo:      row.HasVideo,
			LikeCount:     int(row.LikeCount),
			LikedByMe:     row.LikedByMe,
			SavedByMe:     row.SavedByMe,
			ThumbnailPath: row.ThumbnailPath,
			SimilarScore:  int(row.Score),
		})
	}
	if err := r.fillDiscounts(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}
