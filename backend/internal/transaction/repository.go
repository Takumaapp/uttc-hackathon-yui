package transaction

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/database"
	"github.com/uttc-hackathon/backend/internal/transaction/transactiondb"
)

// DB は repository が使う DB（*pgxpool.Pool が満たす）。
type DB interface {
	transactiondb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository は sqlc が作ったコード（transactiondb）を包んで、Repository を満たす。
type PostgresRepository struct {
	db DB
	q  *transactiondb.Queries
}

func NewRepository(db DB) *PostgresRepository {
	return &PostgresRepository{db: db, q: transactiondb.New(db)}
}

func (r *PostgresRepository) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return database.InTx(ctx, r.db, fn)
}

// queries は、context に DB トランザクションが入っていればそれを使う。
func (r *PostgresRepository) queries(ctx context.Context) *transactiondb.Queries {
	if tx, ok := database.TxFromContext(ctx); ok {
		return r.q.WithTx(tx)
	}
	return r.q
}

func (r *PostgresRepository) Create(ctx context.Context, sold item.SoldItem, buyerID uuid.UUID, paymentMethod string) (uuid.UUID, error) {
	return r.queries(ctx).CreateTransaction(ctx, transactiondb.CreateTransactionParams{
		ItemID:         sold.ID,
		BuyerID:        buyerID,
		SellerID:       sold.SellerID,
		Price:          int32(sold.Price), //nolint:gosec // 価格は 9,999,999 以下（DB の CHECK 制約）
		ShippingMethod: sold.ShippingMethod,
		PaymentMethod:  paymentMethod,
	})
}

func (r *PostgresRepository) Get(ctx context.Context, id uuid.UUID) (Record, error) {
	row, err := r.queries(ctx).GetTransaction(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	// GetTransaction と ListUserTransactions は同じ列なので、同じ形にそろえて変換する
	return toRecord(transactiondb.ListUserTransactionsRow(row)), nil
}

func (r *PostgresRepository) List(ctx context.Context, p ListParams) ([]Record, error) {
	arg := transactiondb.ListUserTransactionsParams{
		Role:      p.Role,
		UserID:    p.UserID,
		Completed: p.Completed,
		RowLimit:  int32(p.Limit), //nolint:gosec // 上限 51
	}
	if p.Cursor != nil {
		at, id := p.Cursor.PurchasedAt, p.Cursor.ID
		arg.CursorAt, arg.CursorID = &at, &id
	}
	rows, err := r.queries(ctx).ListUserTransactions(ctx, arg)
	if err != nil {
		return nil, err
	}
	recs := make([]Record, 0, len(rows))
	for _, row := range rows {
		recs = append(recs, toRecord(row))
	}
	return recs, nil
}

func toRecord(row transactiondb.ListUserTransactionsRow) Record {
	return Record{
		Transaction: Transaction{
			ID:             row.ID,
			Status:         row.Status,
			Price:          int(row.Price),
			ShippingMethod: row.ShippingMethod,
			PaymentMethod:  row.PaymentMethod,
			Item: ItemSummary{
				ID: row.ItemID, Title: row.ItemTitle, Price: int(row.Price), Status: row.ItemStatus,
				ListedAt: utc(row.ItemListedAt),
			},
			Buyer:            Party{ID: row.BuyerID, DisplayName: row.BuyerDisplayName},
			Seller:           Party{ID: row.SellerID, DisplayName: row.SellerDisplayName},
			PurchasedAt:      row.PurchasedAt.UTC(),
			ShippedAt:        utc(row.ShippedAt),
			ReceivedAt:       utc(row.ReceivedAt),
			SellerReviewedAt: utc(row.SellerReviewedAt),
			CompletedAt:      utc(row.CompletedAt),
		},
		ThumbnailPath: row.ThumbnailPath,
		Carrier:       row.Carrier, TrackingNumber: row.TrackingNumber,
		BuyerPrefecture: row.BuyerPrefecture, SellerPrefecture: row.SellerPrefecture,
		ReminderCount: int(row.ReceiveReminderCount), LastReminderAt: utc(row.LastReceiveReminderAt),
	}
}

func (r *PostgresRepository) Advance(ctx context.Context, id uuid.UUID, from string) (bool, error) {
	q := r.queries(ctx)
	var n int64
	var err error
	switch from {
	case StatusPurchased:
		n, err = q.MarkShipped(ctx, id)
	case StatusShipped:
		n, err = q.MarkReceived(ctx, id)
	case StatusReceived:
		n, err = q.MarkCompleted(ctx, id)
	default:
		return false, fmt.Errorf("cannot advance from %q", from)
	}
	return n == 1, err
}

func (r *PostgresRepository) CreateReview(ctx context.Context, rv NewReview) (uuid.UUID, error) {
	row, err := r.queries(ctx).CreateReview(ctx, transactiondb.CreateReviewParams{
		TransactionID: rv.TransactionID,
		ReviewerID:    rv.ReviewerID,
		RevieweeID:    rv.RevieweeID,
		ReviewerRole:  rv.ReviewerRole,
		Rating:        rv.Rating,
		Comment:       rv.Comment,
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "reviews_one_per_role" {
		return uuid.Nil, ErrAlreadyReviewed
	}
	if err != nil {
		return uuid.Nil, err
	}
	return row.ID, nil
}

func (r *PostgresRepository) Reviews(ctx context.Context, txID uuid.UUID) ([]Review, error) {
	rows, err := r.queries(ctx).ListTransactionReviews(ctx, txID)
	if err != nil {
		return nil, err
	}
	out := make([]Review, 0, len(rows))
	for _, row := range rows {
		out = append(out, Review{
			ID: row.ID, Rating: row.Rating, Comment: row.Comment, ReviewerRole: row.ReviewerRole,
			Reviewer:  Party{ID: row.ReviewerID, DisplayName: row.ReviewerDisplayName},
			CreatedAt: row.CreatedAt.UTC(),
		})
	}
	return out, nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

func (r *PostgresRepository) SetTracking(ctx context.Context, id uuid.UUID, carrier, number string) (bool, error) {
	n, err := r.queries(ctx).SetTracking(ctx, transactiondb.SetTrackingParams{ID: id, Carrier: &carrier, TrackingNumber: &number})
	return n == 1, err
}

// LockBalance は買い手の users の行をロックする（同じ人の売上金払いを 1 つずつにする）。InTx の中で呼ぶ。
func (r *PostgresRepository) LockBalance(ctx context.Context, userID uuid.UUID) error {
	_, err := r.queries(ctx).LockUserForBalance(ctx, userID)
	return err
}

func (r *PostgresRepository) Balance(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := r.queries(ctx).GetBalance(ctx, userID)
	return int(n), err
}

func (r *PostgresRepository) BalanceHistory(ctx context.Context, userID uuid.UUID, limit int) ([]BalanceEntry, error) {
	rows, err := r.queries(ctx).ListBalanceHistory(ctx, transactiondb.ListBalanceHistoryParams{UserID: userID, RowLimit: int32(limit)}) //nolint:gosec // 小さい上限
	if err != nil {
		return nil, err
	}
	out := make([]BalanceEntry, 0, len(rows))
	for _, row := range rows {
		at := time.Time{}
		if row.HappenedAt != nil {
			at = row.HappenedAt.UTC()
		}
		out = append(out, BalanceEntry{
			TransactionID: row.TransactionID, Kind: row.Kind, Amount: int(row.Amount),
			ItemTitle: row.ItemTitle, At: at,
		})
	}
	return out, nil
}

// RemindReceive は条件つきの UPDATE 1 本で催促を 1 回進める。条件に合わなければ (0, false)。
func (r *PostgresRepository) RemindReceive(ctx context.Context, id uuid.UUID, a ReminderAttempt) (int, bool, error) {
	n, err := r.queries(ctx).RemindReceive(ctx, transactiondb.RemindReceiveParams{
		ID: id, Now: a.Now, EligibleAt: a.EligibleAt,
		MaxCount: int16(maxReminders), CooldownSecs: reminderCooldown.Seconds(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return int(n), err == nil, err
}
