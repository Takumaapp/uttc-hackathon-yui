package dm

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
)

// fakeRepository は DB の代わりに、メモリ上にスレッド・メッセージを持つ偽物。
type fakeRepository struct {
	items    map[uuid.UUID]*fakeItem
	threads  map[uuid.UUID]*fakeThread
	messages []fakeMessage
	names    map[uuid.UUID]string
	clock    time.Time // メッセージごとに 1 秒ずつ進める（並び順をはっきりさせるため）
}

type fakeItem struct {
	sellerID uuid.UUID
	title    string
	status   string
	hidden   bool
	soldTo   uuid.UUID // 売り切れのときの買い手
}

type fakeThread struct {
	id, itemID, buyerID, sellerID uuid.UUID
	buyerReadAt, sellerReadAt     *time.Time
	lastMessageAt                 time.Time
}

type fakeMessage struct {
	threadID uuid.UUID
	msg      Message
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{
		items: map[uuid.UUID]*fakeItem{}, threads: map[uuid.UUID]*fakeThread{}, names: map[uuid.UUID]string{},
		clock: time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC),
	}
}

func (f *fakeRepository) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (f *fakeRepository) ItemAccess(_ context.Context, itemID, viewerID uuid.UUID) (ItemAccess, error) {
	it, ok := f.items[itemID]
	if !ok {
		return ItemAccess{}, ErrNotFound
	}
	visible := (it.status == "listed" && !it.hidden) || (it.status == "sold" && it.soldTo == viewerID)
	return ItemAccess{SellerID: it.sellerID, Visible: visible}, nil
}

func (f *fakeRepository) FindThread(_ context.Context, itemID, buyerID uuid.UUID) (uuid.UUID, bool, error) {
	for _, t := range f.threads {
		if t.itemID == itemID && t.buyerID == buyerID {
			return t.id, true, nil
		}
	}
	return uuid.Nil, false, nil
}

func (f *fakeRepository) CreateThread(ctx context.Context, itemID, buyerID, sellerID uuid.UUID) (uuid.UUID, bool, error) {
	if id, ok, _ := f.FindThread(ctx, itemID, buyerID); ok {
		return id, false, nil
	}
	id := uuid.New()
	f.threads[id] = &fakeThread{id: id, itemID: itemID, buyerID: buyerID, sellerID: sellerID, lastMessageAt: f.clock}
	return id, true, nil
}

func (f *fakeRepository) GetThread(_ context.Context, id, viewerID uuid.UUID) (Record, error) {
	t, ok := f.threads[id]
	if !ok {
		return Record{}, ErrNotFound
	}
	return f.record(t, viewerID), nil
}

func (f *fakeRepository) record(t *fakeThread, viewer uuid.UUID) Record {
	it := f.items[t.itemID]
	rec := Record{
		ID:              t.id,
		Item:            ItemSummary{ID: t.itemID, Title: it.title, Status: it.status},
		ThumbnailPath:   "media/x.jpg",
		Buyer:           Party{ID: t.buyerID, DisplayName: f.names[t.buyerID]},
		Seller:          Party{ID: t.sellerID, DisplayName: f.names[t.sellerID]},
		BuyerLastReadAt: t.buyerReadAt, SellerLastReadAt: t.sellerReadAt,
		LastMessageAt: t.lastMessageAt,
	}
	readAt := t.sellerReadAt
	if viewer == t.buyerID {
		readAt = t.buyerReadAt
	}
	for _, m := range f.messages {
		if m.threadID != t.id {
			continue
		}
		rec.LastMessageBody, rec.LastMessageMine = m.msg.Body, m.msg.SenderID == viewer && m.msg.SenderKind != SenderAI
		if m.msg.SenderID != viewer && (readAt == nil || m.msg.CreatedAt.After(*readAt)) {
			rec.UnreadCount++
		}
	}
	return rec
}

func (f *fakeRepository) ListThreads(_ context.Context, p ListParams) ([]Record, error) {
	var out []Record
	for _, t := range f.threads {
		if t.buyerID != p.UserID && t.sellerID != p.UserID {
			continue
		}
		if p.ItemID != nil && *p.ItemID != t.itemID {
			continue
		}
		out = append(out, f.record(t, p.UserID))
	}
	slices.SortFunc(out, func(a, b Record) int { return b.LastMessageAt.Compare(a.LastMessageAt) })
	if len(out) > p.Limit {
		out = out[:p.Limit]
	}
	return out, nil
}

func (f *fakeRepository) CreateMessage(_ context.Context, threadID, senderID uuid.UUID, body string) (Message, error) {
	f.clock = f.clock.Add(time.Second)
	m := Message{ID: uuid.New(), SenderID: senderID, Body: body, CreatedAt: f.clock, SenderKind: SenderUser}
	f.messages = append(f.messages, fakeMessage{threadID: threadID, msg: m})
	t := f.threads[threadID]
	t.lastMessageAt = f.clock
	at := f.clock
	if senderID == t.buyerID {
		t.buyerReadAt = &at
	} else {
		t.sellerReadAt = &at
	}
	return m, nil
}

func (f *fakeRepository) ListMessages(_ context.Context, threadID uuid.UUID, mq MessageQuery) ([]Message, error) {
	var all []Message // 古い順
	for _, m := range f.messages {
		if m.threadID == threadID {
			all = append(all, m.msg)
		}
	}
	cursor := mq.Before
	if mq.After != nil {
		cursor = mq.After
	}
	idx := -1
	if cursor != nil {
		idx = slices.IndexFunc(all, func(m Message) bool { return m.ID == *cursor })
		if idx < 0 {
			return nil, ErrCursorNotFound
		}
	}
	if mq.After != nil {
		out := all[idx+1:]
		if len(out) > mq.Limit {
			out = out[:mq.Limit]
		}
		return slices.Clone(out), nil
	}
	if mq.Before != nil {
		all = all[:idx]
	}
	out := slices.Clone(all)
	slices.Reverse(out) // 新しい順
	if len(out) > mq.Limit {
		out = out[:mq.Limit]
	}
	return out, nil
}

func (f *fakeRepository) MarkRead(_ context.Context, threadID, readerID uuid.UUID) error {
	t := f.threads[threadID]
	f.clock = f.clock.Add(time.Second)
	at := f.clock
	if readerID == t.buyerID {
		t.buyerReadAt = &at
	} else {
		t.sellerReadAt = &at
	}
	return nil
}

// fakeUsers は uid → ユーザー ID。
type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}

// fakeNotifier は入れた通知を覚えておく。dedupe_key が同じものは入れない（DB の UNIQUE 制約のまね）。
type fakeNotifier struct {
	sent     []notification.New
	keys     map[string]bool
	readLink []string
}

func (f *fakeNotifier) Notify(_ context.Context, n notification.New) error {
	if f.keys == nil {
		f.keys = map[string]bool{}
	}
	k := n.UserID.String() + "/" + n.Type + "/" + n.DedupeKey
	if f.keys[k] {
		return nil
	}
	f.keys[k] = true
	f.sent = append(f.sent, n)
	return nil
}

func (f *fakeNotifier) MarkReadByLink(_ context.Context, userID uuid.UUID, typ, linkPath string) error {
	f.readLink = append(f.readLink, userID.String()+" "+typ+" "+linkPath)
	return nil
}

type fakeURLs struct{}

func (fakeURLs) PublicURL(key string) string { return "http://test/" + key }

// world は「出品者 seller・買い手 buyer・他人 other と、出品中の商品 1 つ」がある状態。
type world struct {
	uc                       *Usecase
	repo                     *fakeRepository
	notes                    *fakeNotifier
	itemID                   uuid.UUID
	sellerID, buyerID, other uuid.UUID
}

func newWorld() *world {
	seller, buyer, other := uuid.New(), uuid.New(), uuid.New()
	itemID := uuid.New()
	repo := newFakeRepository()
	repo.names[seller], repo.names[buyer], repo.names[other] = "たくま", "はなこ", "じろう"
	repo.items[itemID] = &fakeItem{sellerID: seller, title: "黒のジャケット", status: "listed"}
	notes := &fakeNotifier{}
	users := fakeUsers{"seller": seller, "buyer": buyer, "other": other}
	return &world{
		uc:   NewUsecase(repo, users, notes, fakeURLs{}),
		repo: repo, notes: notes, itemID: itemID, sellerID: seller, buyerID: buyer, other: other,
	}
}

func ptr(s string) *string { return &s }
