package notification

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification/notificationdb"
)

// Repository は一覧・未読数・既読の API が DB に頼むこと。テストでは偽物に差し替える。
type Repository interface {
	// List は userID の通知を新しい順に最大 p.Limit 件返す（p.Cursor より古いもの）。
	List(ctx context.Context, p ListParams) ([]Record, error)
	// CountUnread は userID の未読の数。
	CountUnread(ctx context.Context, userID uuid.UUID) (int, error)
	// MarkAllRead は userID の未読をすべて既読にする。
	MarkAllRead(ctx context.Context, userID uuid.UUID) error
	// MarkRead は userID の通知のうち ids のものを既読にする（ほかの人の通知には何もしない）。
	MarkRead(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error
}

type pgRepository struct {
	q *notificationdb.Queries
}

// NewRepository は本物の DB を使う Repository。
func NewRepository(db notificationdb.DBTX) Repository {
	return &pgRepository{q: notificationdb.New(db)}
}

func (r *pgRepository) List(ctx context.Context, p ListParams) ([]Record, error) {
	arg := notificationdb.ListNotificationsParams{UserID: p.UserID, RowLimit: int32(p.Limit)} //nolint:gosec // Limit は 51 まで
	if p.Cursor != nil {
		at, id := p.Cursor.CreatedAt, p.Cursor.ID
		arg.CursorAt, arg.CursorID = &at, &id
	}
	rows, err := r.q.ListNotifications(ctx, arg)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, Record{
			ID: row.ID, Type: row.Type, Title: row.Title, Body: row.Body, LinkPath: row.LinkPath,
			Payload: row.Payload, DedupeKey: row.DedupeKey, ReadAt: row.ReadAt, CreatedAt: utc(row.CreatedAt),
			ItemID: row.ItemID, ItemTitle: row.ItemTitle, ActorName: row.ActorName,
		})
	}
	return out, nil
}

func (r *pgRepository) CountUnread(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := r.q.CountUnreadNotifications(ctx, userID)
	return int(n), err
}

func (r *pgRepository) MarkAllRead(ctx context.Context, userID uuid.UUID) error {
	return r.q.MarkAllNotificationsRead(ctx, userID)
}

func (r *pgRepository) MarkRead(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error {
	return r.q.MarkNotificationsReadByIDs(ctx, notificationdb.MarkNotificationsReadByIDsParams{UserID: userID, Ids: ids})
}

func utc(t time.Time) time.Time { return t.UTC() }
