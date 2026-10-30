package dm

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/dm/dmdb"
	"github.com/uttc-hackathon/backend/internal/platform/database"
)

// DB は repository が使う DB（*pgxpool.Pool が満たす）。
type DB interface {
	dmdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PostgresRepository は sqlc が作ったコード（dmdb）を包んで、Repository を満たす。
type PostgresRepository struct {
	db DB
	q  *dmdb.Queries
}

func NewRepository(db DB) *PostgresRepository {
	return &PostgresRepository{db: db, q: dmdb.New(db)}
}

func (r *PostgresRepository) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return database.InTx(ctx, r.db, fn)
}

// queries は、context に DB トランザクションが入っていればそれを使う。
func (r *PostgresRepository) queries(ctx context.Context) *dmdb.Queries {
	if tx, ok := database.TxFromContext(ctx); ok {
		return r.q.WithTx(tx)
	}
	return r.q
}

func (r *PostgresRepository) ItemAccess(ctx context.Context, itemID, viewerID uuid.UUID) (ItemAccess, error) {
	row, err := r.queries(ctx).GetItemForDM(ctx, dmdb.GetItemForDMParams{ViewerID: viewerID, ID: itemID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ItemAccess{}, ErrNotFound
	}
	if err != nil {
		return ItemAccess{}, err
	}
	return ItemAccess{SellerID: row.SellerID, Visible: row.Visible}, nil
}

func (r *PostgresRepository) FindThread(ctx context.Context, itemID, buyerID uuid.UUID) (uuid.UUID, bool, error) {
	id, err := r.queries(ctx).FindThreadID(ctx, dmdb.FindThreadIDParams{ItemID: itemID, BuyerID: buyerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}

func (r *PostgresRepository) CreateThread(ctx context.Context, itemID, buyerID, sellerID uuid.UUID) (uuid.UUID, bool, error) {
	q := r.queries(ctx)
	id, err := q.CreateThread(ctx, dmdb.CreateThreadParams{ItemID: itemID, BuyerID: buyerID, SellerID: sellerID})
	if errors.Is(err, pgx.ErrNoRows) {
		// 同時に押されて、もう一方が先に作った → そちらを使う
		id, found, err := r.FindThread(ctx, itemID, buyerID)
		if err == nil && !found {
			err = errors.New("dm thread vanished after conflict")
		}
		return id, false, err
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}

func (r *PostgresRepository) GetThread(ctx context.Context, id, viewerID uuid.UUID) (Record, error) {
	row, err := r.queries(ctx).GetThread(ctx, dmdb.GetThreadParams{ViewerID: viewerID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	// GetThread と ListThreads は同じ列なので、同じ形にそろえて変換する
	return toRecord(dmdb.ListThreadsRow(row)), nil
}

func (r *PostgresRepository) ListThreads(ctx context.Context, p ListParams) ([]Record, error) {
	arg := dmdb.ListThreadsParams{
		ViewerID: p.UserID,
		ItemID:   p.ItemID,
		RowLimit: int32(p.Limit), //nolint:gosec // 上限 51
	}
	if p.Cursor != nil {
		at, id := p.Cursor.LastMessageAt, p.Cursor.ID
		arg.CursorAt, arg.CursorID = &at, &id
	}
	rows, err := r.queries(ctx).ListThreads(ctx, arg)
	if err != nil {
		return nil, err
	}
	recs := make([]Record, 0, len(rows))
	for _, row := range rows {
		recs = append(recs, toRecord(row))
	}
	return recs, nil
}

func toRecord(row dmdb.ListThreadsRow) Record {
	var price *int
	if row.ItemPrice != nil {
		p := int(*row.ItemPrice)
		price = &p
	}
	return Record{
		ID: row.ID,
		Item: ItemSummary{
			ID: row.ItemID, Title: row.ItemTitle, Price: price, Status: row.ItemStatus, ListedAt: utc(row.ItemListedAt),
		},
		ThumbnailPath:    row.ThumbnailPath,
		Buyer:            Party{ID: row.BuyerID, DisplayName: row.BuyerDisplayName},
		Seller:           Party{ID: row.SellerID, DisplayName: row.SellerDisplayName},
		BuyerLastReadAt:  utc(row.BuyerLastReadAt),
		SellerLastReadAt: utc(row.SellerLastReadAt),
		LastMessageAt:    row.LastMessageAt.UTC(),
		LastMessageBody:  row.LastMessageBody,
		LastMessageMine:  row.LastMessageMine,
		UnreadCount:      int(row.UnreadCount),
	}
}

// CreateMessage はメッセージを入れ、スレッドの last_message_at と送った人の既読の時刻を進める。
// 2 つの書き込みなので、呼ぶ側が InTx の中で呼ぶ。
func (r *PostgresRepository) CreateMessage(ctx context.Context, threadID, senderID uuid.UUID, body string) (Message, error) {
	q := r.queries(ctx)
	row, err := q.CreateMessage(ctx, dmdb.CreateMessageParams{ThreadID: threadID, SenderID: senderID, Body: body})
	if err != nil {
		return Message{}, err
	}
	if err := q.TouchThread(ctx, dmdb.TouchThreadParams{At: row.CreatedAt, SenderID: senderID, ID: threadID}); err != nil {
		return Message{}, err
	}
	return toMessage(row.ID, row.SenderID, row.Body, row.CreatedAt, row.SenderKind, row.EscalatedAt), nil
}

func (r *PostgresRepository) ListMessages(ctx context.Context, threadID uuid.UUID, mq MessageQuery) ([]Message, error) {
	q := r.queries(ctx)
	limit := int32(mq.Limit) //nolint:gosec // 上限 101
	cursorID := mq.Before
	if mq.After != nil {
		cursorID = mq.After
	}
	var cursorAt *time.Time
	if cursorID != nil {
		at, err := q.GetMessageTime(ctx, dmdb.GetMessageTimeParams{ID: *cursorID, ThreadID: threadID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrCursorNotFound
		}
		if err != nil {
			return nil, err
		}
		cursorAt = &at
	}

	var out []Message
	if mq.After != nil {
		rows, err := q.ListMessagesAfter(ctx, dmdb.ListMessagesAfterParams{
			ThreadID: threadID, CursorAt: *cursorAt, CursorID: *mq.After, RowLimit: limit,
		})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			out = append(out, toMessage(row.ID, row.SenderID, row.Body, row.CreatedAt, row.SenderKind, row.EscalatedAt))
		}
		return out, nil
	}
	rows, err := q.ListMessagesBefore(ctx, dmdb.ListMessagesBeforeParams{
		ThreadID: threadID, CursorAt: cursorAt, CursorID: mq.Before, RowLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out = append(out, toMessage(row.ID, row.SenderID, row.Body, row.CreatedAt, row.SenderKind, row.EscalatedAt))
	}
	return out, nil
}

func (r *PostgresRepository) MarkRead(ctx context.Context, threadID, readerID uuid.UUID) error {
	return r.queries(ctx).MarkThreadRead(ctx, dmdb.MarkThreadReadParams{ReaderID: readerID, ID: threadID})
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

func toMessage(id, sender uuid.UUID, body string, created time.Time, kind string, escalated *time.Time) Message {
	m := Message{ID: id, SenderID: sender, Body: body, CreatedAt: created.UTC(), SenderKind: kind}
	if escalated != nil {
		t := escalated.UTC()
		m.EscalatedAt = &t
	}
	return m
}

// CreateAIMessage は AI の自動回答を入れる（sender_id = 出品者・sender_kind = 'ai'）。既読の時刻は進めない。
func (r *PostgresRepository) CreateAIMessage(ctx context.Context, threadID, sellerID uuid.UUID, body string) (Message, error) {
	q := r.queries(ctx)
	row, err := q.CreateAIMessage(ctx, dmdb.CreateAIMessageParams{ThreadID: threadID, SenderID: sellerID, Body: body})
	if err != nil {
		return Message{}, err
	}
	if err := q.TouchThreadTime(ctx, dmdb.TouchThreadTimeParams{At: row.CreatedAt, ID: threadID}); err != nil {
		return Message{}, err
	}
	return toMessage(row.ID, row.SenderID, row.Body, row.CreatedAt, row.SenderKind, row.EscalatedAt), nil
}

// GetMessage はスレッドのメッセージ 1 件。なければ ErrNotFound。
func (r *PostgresRepository) GetMessage(ctx context.Context, threadID, messageID uuid.UUID) (Message, error) {
	row, err := r.queries(ctx).GetThreadMessage(ctx, dmdb.GetThreadMessageParams{ID: messageID, ThreadID: threadID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, err
	}
	return toMessage(row.ID, row.SenderID, row.Body, row.CreatedAt, row.SenderKind, row.EscalatedAt), nil
}

// EscalateMessage は AI のメッセージに「出品者本人にも聞いた」時刻を入れる（最初の時刻のまま）。AI のメッセージでなければ ErrNotFound。
func (r *PostgresRepository) EscalateMessage(ctx context.Context, threadID, messageID uuid.UUID) (Message, error) {
	row, err := r.queries(ctx).EscalateAIMessage(ctx, dmdb.EscalateAIMessageParams{ID: messageID, ThreadID: threadID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, err
	}
	return toMessage(row.ID, row.SenderID, row.Body, row.CreatedAt, row.SenderKind, row.EscalatedAt), nil
}

// ItemFacts は AI が答えるための商品のデータ。なければ ErrNotFound。
func (r *PostgresRepository) ItemFacts(ctx context.Context, itemID uuid.UUID) (ItemFacts, error) {
	row, err := r.queries(ctx).GetItemForAIAnswer(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ItemFacts{}, ErrNotFound
	}
	if err != nil {
		return ItemFacts{}, err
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
	return f, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
