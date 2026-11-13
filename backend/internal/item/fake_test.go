package item

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/storage"
)

// fakeRepository は DB の代わりに、メモリ上に商品・メディアを持つ偽物。
type fakeRepository struct {
	// 検索（Search）用：決めておいた結果をそのまま返す
	items     []Summary
	total     int
	gotParams SearchParams // usecase から何を頼まれたかを記録する

	masters Masters
	media   map[uuid.UUID]Media
	records map[uuid.UUID]*ItemRecord
	history map[uuid.UUID]ItemHistory
	deleted []uuid.UUID
	hidden  []uuid.UUID
	created []ItemFields         // CreateItem に渡された中身（AI ジョブの紐づけを確かめるため）
	sellers map[uuid.UUID]string // ユーザー ID → 表示名
	react   *fakeReactions       // いいね・保存・閲覧（fake_demand_test.go）
	// dropRecipients は値下げの通知の送り先（PriceDropRecipients が返す）
	dropRecipients []PriceDropRecipient
	dropLimit      int // PriceDropRecipients に渡された上限
	// 動画フィード（VideoFeed）用：返す行と、頼まれた条件
	feed     []feedRow
	lastFeed FeedParams
	// おすすめ（recommend_test.go）：返す行と、検索の条件ごとの結果（nil ならいつも items）
	coViewed    []Summary
	similar     []Summary
	searchFn    func(SearchParams) []Summary
	searchCalls []SearchParams
}

func newFakeRepository() *fakeRepository {
	parent := "outerwear"
	return &fakeRepository{
		masters: Masters{
			Categories: []Category{
				{Code: "outerwear", NameJa: "アウター"},
				{Code: "jacket", NameJa: "ジャケット", ParentCode: &parent},
			},
			Colors:    []ColorRef{{Code: "black", NameJa: "ブラック", Hex: "#000000"}},
			Materials: []CodeName{{Code: "leather", NameJa: "レザー"}},
		},
		media:   map[uuid.UUID]Media{},
		records: map[uuid.UUID]*ItemRecord{},
		history: map[uuid.UUID]ItemHistory{},
		sellers: map[uuid.UUID]string{},
	}
}

func (f *fakeRepository) Search(_ context.Context, p SearchParams) ([]Summary, int, error) {
	f.gotParams = p
	f.searchCalls = append(f.searchCalls, p)
	if f.searchFn != nil {
		res := f.searchFn(p)
		return res, len(res), nil
	}
	if len(f.items) > p.Limit {
		return f.items[:p.Limit], f.total, nil
	}
	return f.items, f.total, nil
}

func (f *fakeRepository) Masters(context.Context) (Masters, error) { return f.masters, nil }

func (f *fakeRepository) CreateMedia(_ context.Context, media []Media) error {
	for _, m := range media {
		f.media[m.ID] = m
	}
	return nil
}

func (f *fakeRepository) MediaByIDs(_ context.Context, ids []uuid.UUID) ([]Media, error) {
	var out []Media
	for _, id := range ids {
		if m, ok := f.media[id]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeRepository) MarkMediaUploaded(_ context.Context, id uuid.UUID, size int64) (Media, error) {
	m, ok := f.media[id]
	if !ok {
		return Media{}, ErrNotFound
	}
	m.UploadStatus, m.SizeBytes = uploadStatusUploaded, size
	f.media[id] = m
	return m, nil
}

// addUploadedMedia はテスト用に、アップロード済みのメディアを 1 つ置く。
func (f *fakeRepository) addUploadedMedia(owner uuid.UUID, mediaType string) uuid.UUID {
	id := uuid.New()
	f.media[id] = Media{ID: id, OwnerID: owner, Type: mediaType, StoragePath: "media/" + owner.String() + "/" + id.String() + ".jpg",
		UploadStatus: uploadStatusUploaded, SizeBytes: 100}
	return id
}

func (f *fakeRepository) attach(itemID, owner uuid.UUID, ids []uuid.UUID) error {
	for _, id := range ids {
		m := f.media[id]
		if m.OwnerID != owner || m.UploadStatus != uploadStatusUploaded || (m.ItemID != nil && *m.ItemID != itemID) {
			return ErrMediaChanged
		}
	}
	for i, id := range ids {
		m := f.media[id]
		m.ItemID = &itemID
		f.media[id] = m
		f.records[itemID].Media = append(f.records[itemID].Media, StoredMedia{ID: id, Type: m.Type, StoragePath: m.StoragePath, Position: i})
	}
	return nil
}

func (f *fakeRepository) CreateItem(_ context.Context, sellerID uuid.UUID, fl ItemFields, mediaIDs []uuid.UUID) (uuid.UUID, error) {
	id := uuid.New()
	f.created = append(f.created, fl)
	f.records[id] = &ItemRecord{SellerID: sellerID, Detail: f.detailFrom(id, sellerID, fl)}
	if err := f.attach(id, sellerID, mediaIDs); err != nil {
		delete(f.records, id)
		return uuid.Nil, err
	}
	return id, nil
}

func (f *fakeRepository) detailFrom(id, sellerID uuid.UUID, fl ItemFields) Detail {
	d := Detail{
		ID: id, Title: fl.Title, Description: fl.Description, Status: fl.Status, Price: fl.Price,
		Category: CodeName{Code: fl.CategoryCode}, Brand: fl.Brand, SizeLabel: fl.SizeLabel, Condition: fl.Condition,
		GenderTarget: fl.GenderTarget, FitHeight: fl.FitHeight, ShippingMethod: fl.ShippingMethod,
		PriceNegotiation: fl.PriceNegotiation, PriceNegotiationMin: fl.PriceNegotiationMin,
		Seller: Seller{ID: sellerID, DisplayName: f.sellers[sellerID]}, CreatedAt: time.Now(),
	}
	if fl.ColorCode != nil {
		d.Color = &ColorRef{Code: *fl.ColorCode}
	}
	if fl.MaterialCode != nil {
		d.Material = &CodeName{Code: *fl.MaterialCode}
	}
	if fl.Status == StatusListed {
		now := time.Now()
		d.ListedAt = &now
	}
	return d
}

func (f *fakeRepository) GetItem(_ context.Context, id uuid.UUID, _ *uuid.UUID) (ItemRecord, error) {
	rec, ok := f.records[id]
	if !ok {
		return ItemRecord{}, ErrNotFound
	}
	return *rec, nil
}

func (f *fakeRepository) UpdateItem(_ context.Context, id, sellerID uuid.UUID, fl ItemFields, mediaIDs []uuid.UUID) error {
	rec := f.records[id]
	old := *rec
	rec.Detail = f.detailFrom(id, sellerID, fl)
	if mediaIDs == nil {
		rec.Media = old.Media
		return nil
	}
	for _, m := range old.Media {
		mm := f.media[m.ID]
		mm.ItemID = nil
		f.media[m.ID] = mm
	}
	rec.Media = nil
	return f.attach(id, sellerID, mediaIDs)
}

func (f *fakeRepository) ItemHistory(_ context.Context, id uuid.UUID) (ItemHistory, error) {
	return f.history[id], nil
}

func (f *fakeRepository) DeleteItem(_ context.Context, id uuid.UUID) error {
	f.deleted = append(f.deleted, id)
	delete(f.records, id)
	return nil
}

func (f *fakeRepository) HideItem(_ context.Context, id uuid.UUID) error {
	f.hidden = append(f.hidden, id)
	f.records[id].Hidden = true
	return nil
}

func (f *fakeRepository) ListSellerItems(_ context.Context, sellerID uuid.UUID, status *string, _ *Cursor, limit int) ([]MySummary, error) {
	var out []MySummary
	for id, rec := range f.records {
		if rec.SellerID != sellerID || rec.Hidden || (status != nil && rec.Detail.Status != *status) {
			continue
		}
		out = append(out, MySummary{ID: id, Title: rec.Detail.Title, Status: rec.Detail.Status, CreatedAt: rec.Detail.CreatedAt})
	}
	slices.SortFunc(out, func(a, b MySummary) int { return b.CreatedAt.Compare(a.CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// fakeUsers は「Firebase の uid → ユーザー ID」の偽物。登録していない uid は found = false。
type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}

// fakeStorage はファイル置き場の偽物。uploaded に入れた key だけ「ファイルがある」ことにする。
type fakeStorage struct {
	uploaded map[string]int64
}

func (s *fakeStorage) UploadURL(_ context.Context, key, contentType string, _ int64, ttl time.Duration) (storage.UploadTarget, error) {
	return storage.UploadTarget{URL: "https://upload.example/" + key, Headers: map[string]string{"Content-Type": contentType},
		ExpiresAt: time.Now().Add(ttl)}, nil
}

func (s *fakeStorage) Stat(_ context.Context, key string) (storage.ObjectInfo, error) {
	size, ok := s.uploaded[key]
	if !ok {
		return storage.ObjectInfo{}, storage.ErrNotFound
	}
	return storage.ObjectInfo{Size: size}, nil
}

func (s *fakeStorage) PublicURL(key string) string { return "https://cdn.example/" + key }

func (s *fakeStorage) Read(context.Context, string, int64) ([]byte, error) {
	return nil, storage.ErrNotFound
}

// fakeAIJobs は AI ジョブの偽物。usable に入れた「ユーザー ID → 使ってよいジョブ ID」だけが通る。
type fakeAIJobs struct {
	usable    map[uuid.UUID]uuid.UUID // ジョブ ID → 持ち主
	refs      map[uuid.UUID]fakeRef
	blocked   map[uuid.UUID]uuid.UUID // 安全チェックが block のジョブ ID → 持ち主
	blockNote string
}

func (f *fakeAIJobs) ListingDraftUsable(_ context.Context, userID, jobID uuid.UUID) (bool, error) {
	owner, ok := f.usable[jobID]
	return ok && owner == userID, nil
}

// testEnv はテストでよく使う部品一式（出品者 alice・別の人 bob・未登録の nobody）。
type testEnv struct {
	repo   *fakeRepository
	store  *fakeStorage
	aiJobs *fakeAIJobs
	uc     *Usecase
	alice  uuid.UUID
	bob    uuid.UUID
}

func newTestEnv() *testEnv {
	e := &testEnv{repo: newFakeRepository(), store: &fakeStorage{uploaded: map[string]int64{}},
		aiJobs: &fakeAIJobs{usable: map[uuid.UUID]uuid.UUID{}}, alice: uuid.New(), bob: uuid.New()}
	e.repo.sellers[e.alice] = "alice"
	e.repo.sellers[e.bob] = "bob"
	e.uc = NewUsecase(e.repo, fakeUsers{"uid-alice": e.alice, "uid-bob": e.bob}, e.store, e.aiJobs)
	return e
}

func (f *fakeRepository) ListFromMySearches(_ context.Context, _ uuid.UUID, _ int) ([]Summary, error) {
	return nil, nil
}

func (f *fakeRepository) ListCoViewed(_ context.Context, _ uuid.UUID, _ *uuid.UUID, _, limit int) ([]Summary, error) {
	if len(f.coViewed) > limit {
		return f.coViewed[:limit], nil
	}
	return f.coViewed, nil
}

func (f *fakeRepository) ListSimilar(_ context.Context, _ uuid.UUID, _ *uuid.UUID, limit int) ([]Summary, error) {
	if len(f.similar) > limit {
		return f.similar[:limit], nil
	}
	return f.similar, nil
}

// ReferencePriceFor は参考価格のジョブの偽物。refs に入れた「ジョブ ID → 持ち主・価格」だけが通る。
func (f *fakeAIJobs) ReferencePriceFor(_ context.Context, userID, jobID uuid.UUID) (ReferencePrice, bool, error) {
	r, ok := f.refs[jobID]
	if !ok || r.owner != userID {
		return ReferencePrice{}, false, nil
	}
	return r.ref, true, nil
}

type fakeRef struct {
	owner uuid.UUID
	ref   ReferencePrice
}

// ListingBlocked は安全チェックの偽物。blocked に入れた「ジョブ ID → 持ち主」は block、説明は blockNote。
func (f *fakeAIJobs) ListingBlocked(_ context.Context, userID, jobID uuid.UUID) (bool, string, error) {
	owner, ok := f.blocked[jobID]
	return ok && owner == userID, f.blockNote, nil
}
