package demand

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/demand/demanddb"
)

// PostgresRepository は sqlc が作ったコード（demanddb）を包んで、Repository を満たす。
type PostgresRepository struct {
	q  *demanddb.Queries
	db demanddb.DBTX
}

func NewRepository(db demanddb.DBTX) *PostgresRepository {
	return &PostgresRepository{q: demanddb.New(db), db: db}
}

func (r *PostgresRepository) LatestSnapshotAt(ctx context.Context) (time.Time, bool, error) {
	at, err := r.q.LatestSnapshotAt(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	// pgx はパソコンの時間帯で時刻を返すので、API の決まり（UTC）にそろえる
	return at.UTC(), true, nil
}

func (r *PostgresRepository) SnapshotGenres(ctx context.Context, at time.Time, f RankingFilter) ([]Genre, error) {
	rows, err := r.q.ListSnapshotGenres(ctx, demanddb.ListSnapshotGenresParams{
		SnapshotAt: at,
		Gender:     f.Gender,
		Category:   f.Category,
		RowLimit:   int32(f.Limit),
	})
	if err != nil {
		return nil, err
	}

	genres := make([]Genre, 0, len(rows))
	for _, row := range rows {
		materials, err := parseMaterialCounts(row.MaterialBreakdown)
		if err != nil {
			return nil, err
		}
		genres = append(genres, Genre{
			Rank:             int(row.Rank),
			PreviousRank:     intPtr(row.PreviousRank),
			PreviousPeople:   intPtr(row.PreviousPeopleCount),
			CategoryCode:     row.CategoryCode,
			CategoryName:     row.CategoryName,
			ColorCode:        row.ColorCode,
			ColorName:        row.ColorName,
			HeightBucket:     intPtr(row.HeightBucket),
			GenderTarget:     row.GenderTarget,
			PeopleCount:      int(row.PeopleCount),
			BudgetMedian:     intPtr(row.BudgetMedian),
			ConditionMinMode: intPtr(row.ConditionMinMode),
			MaterialCounts:   materials,
		})
	}
	return genres, nil
}

func (r *PostgresRepository) LiveGenres(ctx context.Context, f RankingFilter) ([]Genre, error) {
	rows, err := r.q.ListLiveGenres(ctx, demanddb.ListLiveGenresParams{
		Gender:   f.Gender,
		Category: f.Category,
		RowLimit: int32(f.Limit),
	})
	if err != nil {
		return nil, err
	}

	genres := make([]Genre, 0, len(rows))
	for _, row := range rows {
		materials, err := parseMaterialCounts(row.MaterialBreakdown)
		if err != nil {
			return nil, err
		}
		genres = append(genres, Genre{
			Rank:             int(row.Rank),
			PreviousRank:     nil, // 比べる前の回がまだない
			CategoryCode:     row.CategoryCode,
			CategoryName:     row.CategoryName,
			ColorCode:        row.ColorCode,
			ColorName:        row.ColorName,
			HeightBucket:     intPtr(row.HeightBucket),
			GenderTarget:     row.GenderTarget,
			PeopleCount:      int(row.PeopleCount),
			BudgetMedian:     intPtr(row.BudgetMedian),
			ConditionMinMode: intPtr(row.ConditionMinMode),
			MaterialCounts:   materials,
		})
	}
	return genres, nil
}

func (r *PostgresRepository) MaterialNames(ctx context.Context) (map[string]string, error) {
	rows, err := r.q.ListMaterials(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row.Code] = row.NameJa
	}
	return names, nil
}

func (r *PostgresRepository) SaveSnapshot(ctx context.Context, at time.Time) (int64, error) {
	return r.q.RefreshDemandSnapshot(ctx, at)
}

func (r *PostgresRepository) DeleteSnapshotsBefore(ctx context.Context, before time.Time) (int64, error) {
	return r.q.DeleteSnapshotsBefore(ctx, before)
}

// parseMaterialCounts は jsonb の {"leather": 3, "none": 2} を Go の map にする。
func parseMaterialCounts(raw []byte) (map[string]int, error) {
	counts := map[string]int{}
	if len(raw) == 0 {
		return counts, nil
	}
	if err := json.Unmarshal(raw, &counts); err != nil {
		return nil, fmt.Errorf("parse material_breakdown: %w", err)
	}
	return counts, nil
}

// intPtr は DB の小さい整数型（int16 / int32）のポインタを int のポインタにする。
func intPtr[T int16 | int32](p *T) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

// NotifyChannel は、需要ログを書いたときに NOTIFY する PostgreSQL のチャンネル名。
// realtime（WebSocket）が各サーバーで LISTEN して、購読している画面に「探している人」の変化を送る（api-design.md 5 章）。
const NotifyChannel = "demand_events"

func (r *PostgresRepository) InsertEvent(ctx context.Context, row EventRow) error {
	if err := r.insertEvent(ctx, row); err != nil {
		return err
	}
	// 見ただけ（view）は「探している人」に数えないので知らせない。同じリクエストの中で NOTIFY する
	// （応答のあとだと Cloud Run が CPU を絞って届かないことがあるため）。失敗しても記録は済んでいるのでエラーにしない
	if row.EventType != EventView {
		if _, err := r.db.Exec(ctx, "SELECT pg_notify($1, $2)", NotifyChannel, ""); err != nil {
			slog.Warn("demand notify failed", "err", err)
		}
	}
	return nil
}

func (r *PostgresRepository) insertEvent(ctx context.Context, row EventRow) error {
	return r.q.InsertSearchEvent(ctx, demanddb.InsertSearchEventParams{
		UserID:        row.UserID,
		EventType:     row.EventType,
		CategoryCode:  row.CategoryCode,
		ColorCodes:    row.ColorCodes,
		MaterialCodes: row.MaterialCodes,
		HeightBucket:  toInt16(row.HeightBucket),
		HeightSource:  row.HeightSource,
		GenderTarget:  row.GenderTarget,
		ConditionMin:  toInt16(row.ConditionMin),
		PriceMin:      toInt32(row.PriceMin),
		PriceMax:      toInt32(row.PriceMax),
		RawKeyword:    row.RawKeyword,
		ResultCount:   toInt32(row.ResultCount),
		ItemID:        row.ItemID,
		Source:        row.Source,
	})
}

func (r *PostgresRepository) HasGenreAffinity(ctx context.Context, userID, itemID uuid.UUID, category string, color *string, since time.Time) (bool, error) {
	return r.q.HasGenreAffinity(ctx, demanddb.HasGenreAffinityParams{
		UserID: userID, ItemID: itemID, Since: since, CategoryCode: category, ColorCode: color,
	})
}

func (r *PostgresRepository) SnapshotNear(ctx context.Context, target, from, to time.Time) (time.Time, bool, error) {
	at, err := r.q.SnapshotNear(ctx, demanddb.SnapshotNearParams{FromAt: from, ToAt: to, Target: target})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return at.UTC(), true, nil
}

func (r *PostgresRepository) StandbyItemsForGenre(ctx context.Context, sellerID uuid.UUID, category string, color *string) ([]StandbyItem, error) {
	rows, err := r.q.ListStandbyItemsForGenre(ctx, demanddb.ListStandbyItemsForGenreParams{
		SellerID: sellerID, CategoryCode: category, ColorCode: color,
	})
	if err != nil {
		return nil, err
	}
	out := make([]StandbyItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, StandbyItem{ID: row.ID, Title: row.Title})
	}
	return out, nil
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

func (r *PostgresRepository) SuggestQueries(ctx context.Context) ([]SuggestQueryRow, error) {
	rows, err := r.q.ListSuggestQueries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SuggestQueryRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, SuggestQueryRow{Keyword: row.Keyword, People: int(row.People)})
	}
	return out, nil
}

func (r *PostgresRepository) SuggestBrands(ctx context.Context) ([]SuggestBrandRow, error) {
	rows, err := r.q.ListSuggestBrands(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SuggestBrandRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, SuggestBrandRow{Brand: row.Brand, ItemCount: int(row.ItemCount)})
	}
	return out, nil
}

func (r *PostgresRepository) SuggestCategories(ctx context.Context) ([]SuggestCategoryRow, error) {
	rows, err := r.q.ListSuggestCategories(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SuggestCategoryRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, SuggestCategoryRow{Code: row.Code, NameJa: row.NameJa, ItemCount: int(row.ItemCount)})
	}
	return out, nil
}

func (r *PostgresRepository) DemandIndexWeeks(ctx context.Context) (int, int, error) {
	row, err := r.q.CountDemandIndexPeople(ctx)
	if err != nil {
		return 0, 0, err
	}
	return int(row.People), int(row.PrevPeople), nil
}

func (r *PostgresRepository) DemandIndexDaily(ctx context.Context) ([]DailyPeople, error) {
	rows, err := r.q.ListDemandIndexDaily(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DailyPeople, 0, len(rows))
	for _, row := range rows {
		out = append(out, DailyPeople{Date: row.Day.Time.Format("2006-01-02"), People: int(row.People)})
	}
	return out, nil
}
