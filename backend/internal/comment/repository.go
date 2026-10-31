package comment

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/comment/commentdb"
	"github.com/uttc-hackathon/backend/internal/platform/database"
)

// DB は repository が使う DB（*pgxpool.Pool が満たす）。
type DB interface {
	commentdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository は sqlc が作ったコード（commentdb）を包んで、Repository を満たす。
type PostgresRepository struct {
	db DB
	q  *commentdb.Queries
}

func NewRepository(db DB) *PostgresRepository {
	return &PostgresRepository{db: db, q: commentdb.New(db)}
}

func (r *PostgresRepository) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return database.InTx(ctx, r.db, fn)
}

// queries は、context に DB トランザクションが入っていればそれを使う。
func (r *PostgresRepository) queries(ctx context.Context) *commentdb.Queries {
	if tx, ok := database.TxFromContext(ctx); ok {
		return r.q.WithTx(tx)
	}
	return r.q
}

func (r *PostgresRepository) Item(ctx context.Context, id uuid.UUID) (ItemRecord, error) {
	row, err := r.queries(ctx).GetCommentItem(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ItemRecord{}, ErrNotFound
	}
	if err != nil {
		return ItemRecord{}, err
	}
	f := ItemFacts{
		Title: row.Title, Description: row.Description, Status: row.Status, Condition: int(row.Condition),
		Category: row.CategoryName, Color: deref(row.ColorName), Material: deref(row.MaterialName),
		Size: deref(row.SizeLabel), Brand: deref(row.Brand), ShippingMethod: deref(row.ShippingMethod),
		GenderTarget: row.GenderTarget, PriceNegotiation: row.PriceNegotiation,
	}
	if row.Price != nil {
		p := int(*row.Price)
		f.Price = &p
	}
	if row.PriceNegotiationMin != nil {
		m := int(*row.PriceNegotiationMin)
		f.PriceNegotiationMin = &m
	}
	if row.FitHeightMin != nil && row.FitHeightMax != nil {
		lo, hi := int(*row.FitHeightMin), int(*row.FitHeightMax)
		f.FitHeightMin, f.FitHeightMax = &lo, &hi
	}
	return ItemRecord{
		ID: row.ID, SellerID: row.SellerID, Status: row.Status, Hidden: row.HiddenAt != nil, Facts: f,
		CategoryCode: row.CategoryCode, ColorCode: row.ColorCode, MaterialCode: row.MaterialCode,
	}, nil
}

func (r *PostgresRepository) CountRecentByAuthor(ctx context.Context, authorID uuid.UUID, since time.Time) (int, error) {
	n, err := r.queries(ctx).CountRecentCommentsByAuthor(ctx, commentdb.CountRecentCommentsByAuthorParams{AuthorID: &authorID, Since: since})
	return int(n), err
}

// Create はコメントを入れ、書いた人の表示名も入った形で読み直して返す。
func (r *PostgresRepository) Create(ctx context.Context, n NewRecord) (Record, error) {
	q := r.queries(ctx)
	row, err := q.CreateComment(ctx, commentdb.CreateCommentParams{
		ItemID: n.ItemID, ParentID: n.ParentID, AuthorKind: n.AuthorKind, AuthorID: n.AuthorID, Body: n.Body, AiJobID: n.AIJobID,
	})
	if err != nil {
		return Record{}, err
	}
	return r.Get(ctx, row.ID)
}

func (r *PostgresRepository) Get(ctx context.Context, id uuid.UUID) (Record, error) {
	row, err := r.queries(ctx).GetComment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	return Record{
		ID: row.ID, ItemID: row.ItemID, ParentID: row.ParentID, AuthorKind: row.AuthorKind, AuthorID: row.AuthorID,
		AuthorName: row.AuthorName, Body: row.Body, DeletedAt: row.DeletedAt, CreatedAt: row.CreatedAt,
	}, nil
}

func (r *PostgresRepository) SoftDelete(ctx context.Context, id uuid.UUID) error {
	return r.queries(ctx).SoftDeleteComment(ctx, id)
}

func (r *PostgresRepository) SoftDeleteAIReplies(ctx context.Context, parentID uuid.UUID) error {
	return r.queries(ctx).SoftDeleteAIReplies(ctx, &parentID)
}

func (r *PostgresRepository) ListTop(ctx context.Context, itemID uuid.UUID, viewer *uuid.UUID, cursor *Cursor, limit int) ([]Record, error) {
	arg := commentdb.ListTopCommentsParams{ItemID: itemID, ViewerID: viewer, RowLimit: int32(limit)} //nolint:gosec // 上限 51
	if cursor != nil {
		at, id := cursor.CreatedAt, cursor.ID
		arg.CursorAt, arg.CursorID = &at, &id
	}
	rows, err := r.queries(ctx).ListTopComments(ctx, arg)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, Record{
			ID: row.ID, ItemID: itemID, AuthorKind: row.AuthorKind, AuthorID: row.AuthorID, AuthorName: row.AuthorName,
			Body: row.Body, DeletedAt: row.DeletedAt, CreatedAt: row.CreatedAt, LikeCount: int(row.LikeCount), LikedByMe: row.LikedByMe,
		})
	}
	return out, nil
}

func (r *PostgresRepository) ListReplies(ctx context.Context, parentIDs []uuid.UUID, viewer *uuid.UUID) ([]Record, error) {
	rows, err := r.queries(ctx).ListReplies(ctx, commentdb.ListRepliesParams{ParentIds: parentIDs, ViewerID: viewer})
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, Record{
			ID: row.ID, ParentID: row.ParentID, AuthorKind: row.AuthorKind, AuthorID: row.AuthorID, AuthorName: row.AuthorName,
			Body: row.Body, CreatedAt: row.CreatedAt, LikeCount: int(row.LikeCount), LikedByMe: row.LikedByMe,
		})
	}
	return out, nil
}

func (r *PostgresRepository) Count(ctx context.Context, itemID uuid.UUID) (int, error) {
	n, err := r.queries(ctx).CountComments(ctx, itemID)
	return int(n), err
}

func (r *PostgresRepository) AddReport(ctx context.Context, commentID, reporterID uuid.UUID, reason *string) error {
	return r.queries(ctx).AddCommentReport(ctx, commentdb.AddCommentReportParams{CommentID: commentID, ReporterID: reporterID, Reason: reason})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (r *PostgresRepository) AddLike(ctx context.Context, commentID, userID uuid.UUID) error {
	_, err := r.queries(ctx).AddCommentLike(ctx, commentdb.AddCommentLikeParams{CommentID: commentID, UserID: userID})
	return err
}

func (r *PostgresRepository) RemoveLike(ctx context.Context, commentID, userID uuid.UUID) error {
	return r.queries(ctx).RemoveCommentLike(ctx, commentdb.RemoveCommentLikeParams{CommentID: commentID, UserID: userID})
}

func (r *PostgresRepository) CountLikes(ctx context.Context, commentID uuid.UUID) (int, error) {
	n, err := r.queries(ctx).CountCommentLikes(ctx, commentID)
	return int(n), err
}
