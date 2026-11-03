package transaction

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// fakeRepository は DB の代わりに、メモリ上に取引・評価を持つ偽物。
// InTx は「fn がエラーなら変更を捨てる」を、取引と評価の写しを戻すことでまねる。
type fakeRepository struct {
	txs     map[uuid.UUID]*Record
	reviews []Review
	revRole map[string]bool // "取引ID/立場" → 評価済み（DB の UNIQUE 制約のまね）
	names   map[uuid.UUID]string
	itemsOf map[uuid.UUID]string // 商品 ID → 商品名
	prefs   map[uuid.UUID]string // ユーザー ID → 都道府県
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{
		txs: map[uuid.UUID]*Record{}, revRole: map[string]bool{},
		names: map[uuid.UUID]string{}, itemsOf: map[uuid.UUID]string{}, prefs: map[uuid.UUID]string{},
	}
}

func (f *fakeRepository) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	saved := map[uuid.UUID]Record{}
	for id, r := range f.txs {
		saved[id] = *r
	}
	savedReviews := append([]Review(nil), f.reviews...)
	savedRoles := map[string]bool{}
	for k, v := range f.revRole {
		savedRoles[k] = v
	}
	if err := fn(ctx); err != nil {
		f.txs = map[uuid.UUID]*Record{}
		for id, r := range saved {
			f.txs[id] = &r
		}
		f.reviews, f.revRole = savedReviews, savedRoles
		return err
	}
	return nil
}

func (f *fakeRepository) Create(_ context.Context, sold item.SoldItem, buyerID uuid.UUID, paymentMethod string) (uuid.UUID, error) {
	id := uuid.New()
	f.txs[id] = &Record{Transaction: Transaction{
		ID: id, Status: StatusPurchased, Price: sold.Price, ShippingMethod: sold.ShippingMethod, PaymentMethod: paymentMethod,
		Item:        ItemSummary{ID: sold.ID, Title: f.itemsOf[sold.ID], Price: sold.Price, Status: "sold"},
		Buyer:       Party{ID: buyerID, DisplayName: f.names[buyerID]},
		Seller:      Party{ID: sold.SellerID, DisplayName: f.names[sold.SellerID]},
		PurchasedAt: time.Now(),
	}, ThumbnailPath: "media/x.jpg"}
	if p, ok := f.prefs[buyerID]; ok {
		f.txs[id].BuyerPrefecture = &p
	}
	if p, ok := f.prefs[sold.SellerID]; ok {
		f.txs[id].SellerPrefecture = &p
	}
	return id, nil
}

func (f *fakeRepository) Get(_ context.Context, id uuid.UUID) (Record, error) {
	r, ok := f.txs[id]
	if !ok {
		return Record{}, ErrNotFound
	}
	return *r, nil
}

func (f *fakeRepository) List(_ context.Context, p ListParams) ([]Record, error) {
	var out []Record
	for _, r := range f.txs {
		t := r.Transaction
		party := t.Seller.ID
		if p.Role == RoleBuyer {
			party = t.Buyer.ID
		}
		if party != p.UserID {
			continue
		}
		if p.Completed != nil && (t.Status == StatusCompleted) != *p.Completed {
			continue
		}
		out = append(out, *r)
	}
	if len(out) > p.Limit {
		out = out[:p.Limit]
	}
	return out, nil
}

func (f *fakeRepository) Advance(_ context.Context, id uuid.UUID, from string) (bool, error) {
	r, ok := f.txs[id]
	if !ok || r.Transaction.Status != from {
		return false, nil
	}
	now := time.Now()
	switch from {
	case StatusPurchased:
		r.Transaction.Status, r.Transaction.ShippedAt = StatusShipped, &now
	case StatusShipped:
		r.Transaction.Status, r.Transaction.ReceivedAt = StatusReceived, &now
	case StatusReceived:
		r.Transaction.Status, r.Transaction.SellerReviewedAt, r.Transaction.CompletedAt = StatusCompleted, &now, &now
	}
	return true, nil
}

func (f *fakeRepository) CreateReview(_ context.Context, rv NewReview) (uuid.UUID, error) {
	key := rv.TransactionID.String() + "/" + rv.ReviewerRole
	if f.revRole[key] {
		return uuid.Nil, ErrAlreadyReviewed
	}
	f.revRole[key] = true
	id := uuid.New()
	f.reviews = append(f.reviews, Review{
		ID: id, Rating: rv.Rating, Comment: rv.Comment, ReviewerRole: rv.ReviewerRole,
		Reviewer: Party{ID: rv.ReviewerID, DisplayName: f.names[rv.ReviewerID]}, CreatedAt: time.Now(),
	})
	return id, nil
}

func (f *fakeRepository) Reviews(_ context.Context, _ uuid.UUID) ([]Review, error) {
	return append([]Review(nil), f.reviews...), nil
}

// fakeItems は商品の偽物。SellTo は item.PostgresRepository と同じ判断をする。
type fakeItems struct {
	items map[uuid.UUID]*fakeItem
}

type fakeItem struct {
	sellerID uuid.UUID
	status   string
	hidden   bool
	price    int
}

func (f *fakeItems) SellTo(_ context.Context, itemID, buyerID uuid.UUID) (item.SoldItem, error) {
	it, ok := f.items[itemID]
	switch {
	case !ok || it.hidden:
		return item.SoldItem{}, item.ErrNotFound
	case it.sellerID == buyerID:
		return item.SoldItem{}, item.ErrOwnItem
	case it.status == item.StatusSold:
		return item.SoldItem{}, item.ErrNotAvailable
	case it.status != item.StatusListed:
		return item.SoldItem{}, item.ErrNotFound
	}
	it.status = item.StatusSold
	return item.SoldItem{ID: itemID, SellerID: it.sellerID, Price: it.price, ShippingMethod: "anonymous_small"}, nil
}

// fakeUsers は uid → ユーザー ID。
type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}

// fakeNotifier は入れた通知を覚えておく。
type fakeNotifier struct {
	sent []notification.New
}

func (f *fakeNotifier) Notify(_ context.Context, n notification.New) error {
	f.sent = append(f.sent, n)
	return nil
}

type fakeURLs struct{}

func (fakeURLs) PublicURL(key string) string { return "http://test/" + key }

// world は「出品者 seller・買い手 buyer・他人 other と、出品中の商品 1 つ」がある状態。
type world struct {
	uc                    *Usecase
	repo                  *fakeRepository
	items                 *fakeItems
	notes                 *fakeNotifier
	itemID                uuid.UUID
	sellerID, buyerID, me uuid.UUID
}

func newWorld() *world {
	seller, buyer, other := uuid.New(), uuid.New(), uuid.New()
	itemID := uuid.New()
	repo := newFakeRepository()
	repo.names[seller], repo.names[buyer] = "たくま", "はなこ"
	repo.itemsOf[itemID] = "黒のジャケット"
	items := &fakeItems{items: map[uuid.UUID]*fakeItem{
		itemID: {sellerID: seller, status: item.StatusListed, price: 4800},
	}}
	notes := &fakeNotifier{}
	users := fakeUsers{"seller": seller, "buyer": buyer, "other": other}
	return &world{
		uc:   NewUsecase(repo, items, users, notes, fakeURLs{}),
		repo: repo, items: items, notes: notes, itemID: itemID, sellerID: seller, buyerID: buyer, me: other,
	}
}

func (f *fakeRepository) SetTracking(_ context.Context, id uuid.UUID, carrier, number string) (bool, error) {
	r, ok := f.txs[id]
	if !ok || r.Transaction.ShippedAt == nil {
		return false, nil
	}
	r.Carrier, r.TrackingNumber = &carrier, &number
	return true, nil
}

func (f *fakeRepository) LockBalance(context.Context, uuid.UUID) error { return nil }

func (f *fakeRepository) Balance(_ context.Context, userID uuid.UUID) (int, error) {
	n := 0
	for _, r := range f.txs {
		t := r.Transaction
		if t.Seller.ID == userID && t.Status == StatusCompleted {
			n += t.Price
		}
		if t.Buyer.ID == userID && t.PaymentMethod == PaymentBalance {
			n -= t.Price
		}
	}
	return n, nil
}

func (f *fakeRepository) BalanceHistory(context.Context, uuid.UUID, int) ([]BalanceEntry, error) {
	return nil, nil
}

// RemindReceive は repository.RemindReceive の条件つき UPDATE と同じ判断をする。
func (f *fakeRepository) RemindReceive(_ context.Context, id uuid.UUID, a ReminderAttempt) (int, bool, error) {
	r, ok := f.txs[id]
	if !ok || r.Transaction.Status != StatusShipped || r.ReminderCount >= maxReminders || a.EligibleAt.After(a.Now) ||
		(r.LastReminderAt != nil && r.LastReminderAt.After(a.Now.Add(-reminderCooldown))) {
		return 0, false, nil
	}
	r.ReminderCount++
	now := a.Now
	r.LastReminderAt = &now
	return r.ReminderCount, true, nil
}
