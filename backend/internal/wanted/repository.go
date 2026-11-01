package wanted

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/platform/database"
	"github.com/uttc-hackathon/backend/internal/wanted/wanteddb"
)

// DB は repository が使う DB（*pgxpool.Pool が満たす）。
type DB interface {
	wanteddb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository は sqlc が作ったコード（wanteddb）を包んで、Repository を満たす。
type PostgresRepository struct {
	db DB
	q  *wanteddb.Queries
}

func NewRepository(db DB) *PostgresRepository {
	return &PostgresRepository{db: db, q: wanteddb.New(db)}
}

func (r *PostgresRepository) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return database.InTx(ctx, r.db, fn)
}

// queries は、context に DB トランザクションが入っていればそれを使う。
func (r *PostgresRepository) queries(ctx context.Context) *wanteddb.Queries {
	if tx, ok := database.TxFromContext(ctx); ok {
		return r.q.WithTx(tx)
	}
	return r.q
}

func (r *PostgresRepository) Masters(ctx context.Context) (Masters, error) {
	cats, err := r.queries(ctx).ListWantedCategories(ctx)
	if err != nil {
		return Masters{}, err
	}
	cols, err := r.queries(ctx).ListWantedColors(ctx)
	if err != nil {
		return Masters{}, err
	}
	m := Masters{Categories: make(map[string]Category, len(cats)), Colors: make(map[string]string, len(cols))}
	for _, c := range cats {
		m.Categories[c.Code] = Category{Code: c.Code, ParentCode: c.ParentCode, NameJa: c.NameJa}
	}
	for _, c := range cols {
		m.Colors[c.Code] = c.NameJa
	}
	return m, nil
}

func (r *PostgresRepository) LockAuthor(ctx context.Context, authorID uuid.UUID) error {
	return r.queries(ctx).LockWantedAuthor(ctx, authorID)
}

func (r *PostgresRepository) CountOpen(ctx context.Context, authorID uuid.UUID) (int, error) {
	n, err := r.queries(ctx).CountOpenWantedPostsByAuthor(ctx, authorID)
	return int(n), err
}

func (r *PostgresRepository) CountCreatedSince(ctx context.Context, authorID uuid.UUID, since time.Time) (int, error) {
	n, err := r.queries(ctx).CountWantedPostsCreatedSince(ctx, wanteddb.CountWantedPostsCreatedSinceParams{AuthorID: authorID, Since: since})
	return int(n), err
}

func (r *PostgresRepository) Create(ctx context.Context, n NewRecord) (uuid.UUID, error) {
	return r.queries(ctx).CreateWantedPost(ctx, wanteddb.CreateWantedPostParams{
		AuthorID: n.AuthorID, CategoryCode: n.CategoryCode, ColorCodes: n.ColorCodes, GenderTarget: n.GenderTarget,
		HeightCm: toInt16(n.HeightCm), SizeLabel: n.SizeLabel, BudgetMax: toInt32(n.BudgetMax), Note: n.Note,
		ExpiresAt: n.ExpiresAt,
	})
}

func (r *PostgresRepository) Get(ctx context.Context, id uuid.UUID) (Record, error) {
	row, err := r.queries(ctx).GetWantedPost(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	return Record(rowFields(row)), nil
}

func (r *PostgresRepository) ListOpen(ctx context.Context, category *string, cursor *Cursor, limit int) ([]Record, error) {
	arg := wanteddb.ListOpenWantedPostsParams{CategoryCode: category, RowLimit: int32(limit)} //nolint:gosec // limit は 51 まで
	if cursor != nil {
		at, id := cursor.CreatedAt, cursor.ID
		arg.CursorAt, arg.CursorID = &at, &id
	}
	rows, err := r.queries(ctx).ListOpenWantedPosts(ctx, arg)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, Record(rowFields(wanteddb.GetWantedPostRow(row))))
	}
	return out, nil
}

func (r *PostgresRepository) ListByAuthor(ctx context.Context, authorID uuid.UUID, cursor *Cursor, limit int) ([]Record, error) {
	arg := wanteddb.ListWantedPostsByAuthorParams{AuthorID: authorID, RowLimit: int32(limit)} //nolint:gosec // limit は 51 まで
	if cursor != nil {
		at, id := cursor.CreatedAt, cursor.ID
		arg.CursorAt, arg.CursorID = &at, &id
	}
	rows, err := r.queries(ctx).ListWantedPostsByAuthor(ctx, arg)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, Record(rowFields(wanteddb.GetWantedPostRow(row))))
	}
	return out, nil
}

func (r *PostgresRepository) Close(ctx context.Context, id, authorID uuid.UUID) (bool, error) {
	n, err := r.queries(ctx).CloseWantedPost(ctx, wanteddb.CloseWantedPostParams{ID: id, AuthorID: authorID})
	return n > 0, err
}

func (r *PostgresRepository) LikelyOwners(ctx context.Context, q OwnerQuery) ([]Owner, error) {
	rows, err := r.queries(ctx).ListLikelyOwnersForWanted(ctx, wanteddb.ListLikelyOwnersForWantedParams{
		AuthorID: q.AuthorID, CategoryCode: q.CategoryCode, ColorCodes: nonNil(q.ColorCodes), GenderTarget: q.GenderTarget,
		DayStart: q.DayStart, PostID: q.PostID, RowLimit: int32(q.Limit), //nolint:gosec // 50 まで
	})
	if err != nil {
		return nil, err
	}
	out := make([]Owner, 0, len(rows))
	for _, row := range rows {
		out = append(out, Owner{
			UserID: row.BuyerID, ItemID: row.ItemID, Title: row.Title, CategoryCode: row.CategoryCode,
			ColorCode: row.ColorCode, GenderTarget: row.GenderTarget,
			FitHeightMin: fromInt16(row.FitHeightMin), FitHeightMax: fromInt16(row.FitHeightMax),
		})
	}
	return out, nil
}

func (r *PostgresRepository) MatchingPosts(ctx context.Context, q MatchQuery) ([]Match, error) {
	rows, err := r.queries(ctx).ListWantedPostsMatchingItem(ctx, wanteddb.ListWantedPostsMatchingItemParams{
		SellerID: q.SellerID, CategoryCode: q.CategoryCode, ColorCode: q.ColorCode, GenderTarget: q.GenderTarget,
		FitMin: toInt32(q.FitHeightMin), FitMax: toInt32(q.FitHeightMax),
		Price: int32(q.Price), RowLimit: int32(q.Limit), //nolint:gosec // 価格は 9,999,999 まで・件数は 50 まで
	})
	if err != nil {
		return nil, err
	}
	out := make([]Match, 0, len(rows))
	for _, row := range rows {
		out = append(out, Match{PostID: row.ID, AuthorID: row.AuthorID})
	}
	return out, nil
}

// recordFields は 3 つの一覧・1 件の SQL の同じ形の行を Record にするための中間の形（Record と同じ並び）。
type recordFields struct {
	ID           uuid.UUID
	AuthorID     uuid.UUID
	CategoryCode string
	CategoryName string
	ColorCodes   []string
	ColorNames   []string
	GenderTarget *string
	HeightCm     *int
	SizeLabel    *string
	BudgetMax    *int
	Note         string
	Status       string
	ExpiresAt    time.Time
	CreatedAt    time.Time
	Seekers      int
}

func rowFields(row wanteddb.GetWantedPostRow) recordFields {
	return recordFields{
		ID: row.ID, AuthorID: row.AuthorID, CategoryCode: row.CategoryCode, CategoryName: row.CategoryName,
		ColorCodes: nonNil(row.ColorCodes), ColorNames: nonNil(row.ColorNames), GenderTarget: row.GenderTarget,
		HeightCm: fromInt16(row.HeightCm), SizeLabel: row.SizeLabel, BudgetMax: fromInt32(row.BudgetMax),
		Note: row.Note, Status: row.Status, ExpiresAt: row.ExpiresAt, CreatedAt: row.CreatedAt, Seekers: int(row.Seekers),
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func toInt16(v *int) *int16 {
	if v == nil {
		return nil
	}
	n := int16(*v) //nolint:gosec // 100〜230 を確かめてから入れる
	return &n
}

func toInt32(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v) //nolint:gosec // 9,999,999 まで
	return &n
}

func fromInt16(v *int16) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func fromInt32(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}
