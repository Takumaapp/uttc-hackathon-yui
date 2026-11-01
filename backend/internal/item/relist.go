package item

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/platform/storage"
)

// 買った服・ワンタップ再出品（2026-11-01。api-design.md 4.15、requirements.md「売りどきアラート・ワンタップ再出品の決定事項」）。
//
//   - マイページの「買った服」：このアプリで買って取引が完了した服。服ごとに「探している人」（自分は数えない）
//   - ワンタップ再出品：買った服から、本人の新しい「下書き」（status = standby の商品）を作る。タイトル・説明・カテゴリ・色・
//     素材・ブランド・サイズ・合う身長・状態・写真を写し、items.relisted_from_item_id に元の商品を入れる。
//     画面は下書きの編集（価格は価格の目安の「バランス」、状態は選び直してもらう）から出品する（PATCH で standby → listed）
//   - 写真は「写す」（storage.Copier）。同じファイルを 2 つの商品で指さない（storage.go の Copier の説明）
//   - 守ること：取引が完了した買い手だけが再出品できる。同じ買った服からの再出品が出品中・売り切れなら、もう作れない
//     （下書きがあれば、新しく作らずその下書きを返す）

// sortPurchased は「買った服」の一覧のカーソルに入れる印（Cursor.ListedAt に取引が完了した時刻を入れる）。
const sortPurchased Sort = "purchased"

// PurchasedItem は「買った服」の 1 件（本人にだけ見える）。
type PurchasedItem struct {
	ID           uuid.UUID `json:"id"` // 買った商品（元の出品）の ID
	Title        string    `json:"title"`
	Price        int       `json:"price"` // 買った値段
	ThumbnailURL *string   `json:"thumbnailUrl"`
	CompletedAt  time.Time `json:"completedAt"`
	// DemandPeopleLabel はこの服の条件を探している人（自分は数えない。3 人未満は「少数」、0 人なら null）
	DemandPeopleLabel *string `json:"demandPeopleLabel"`
	// RelistStatus はこの服からの自分の再出品：listed（出品中）/ sold（売れた）/ standby（下書き）/ ""（まだ）
	RelistStatus string `json:"relistStatus"`
}

// PurchasedResult は GET /api/users/me/purchased-items のレスポンス。
type PurchasedResult struct {
	Items      []PurchasedItem `json:"items"`
	NextCursor *string         `json:"nextCursor"`
}

// RelistResult は POST /api/items/{itemId}/relist のレスポンス。
type RelistResult struct {
	Item    Detail `json:"item"`    // 下書き（status = standby、本人の商品）
	Created bool   `json:"created"` // 新しく作ったら true（前の下書きを返したら false）
}

// PurchasedRecord は repository が返す「買った服」の 1 件。
type PurchasedRecord struct {
	ID            uuid.UUID
	Title         string
	Price         int
	CompletedAt   time.Time
	ThumbnailPath string
	RelistStatus  string
}

// RelistSource は再出品の元（買った服）の中身。
type RelistSource struct {
	Fields ItemFields // Status・価格・配送は入らない
	Photos []Media    // 写す元の写真（並び順。StoragePath・ContentType・SizeBytes だけ）
}

// RelistRef はもう作った再出品。
type RelistRef struct {
	ID     uuid.UUID
	Status string
}

// relistRepo は買った服・再出品の DB の頼みごと（PostgresRepository が満たす）。
// Repository に足すとテストの偽物を全部直す必要があるので、priceDropReader と同じく別の小さなインターフェースにしている。
type relistRepo interface {
	ListPurchased(ctx context.Context, buyerID uuid.UUID, cursor *Cursor, limit int) ([]PurchasedRecord, error)
	// RelistSource は buyerID の人が買って取引が完了した itemID の中身。そうでなければ ErrNotFound。
	RelistSource(ctx context.Context, itemID, buyerID uuid.UUID) (RelistSource, error)
	RelistsOf(ctx context.Context, sourceID, sellerID uuid.UUID) ([]RelistRef, error)
	// CreateRelistDraft は下書き（standby）と写した写真の行を 1 つのトランザクションで入れる。同時に押されて
	// もう下書きができていたら、それを返す（created = false）。出品中・売り切れの再出品があれば errRelistAlreadyListed。
	CreateRelistDraft(ctx context.Context, sellerID, sourceID uuid.UUID, f ItemFields, photos []Media) (id uuid.UUID, created bool, err error)
	RelistedFrom(ctx context.Context, itemID uuid.UUID) (*uuid.UUID, error)
}

// ownedSeekerCounter は持ち主本人を数えない「探している人」（demand の PostgresRepository が満たす）。
type ownedSeekerCounter interface {
	CountSeekersForOwnedItems(ctx context.Context, ids []uuid.UUID, ownerID uuid.UUID) (map[uuid.UUID]int, error)
}

var errRelistUnavailable = errors.New("relist is not available")

func (u *Usecase) relistRepo() (relistRepo, error) {
	r, ok := u.repo.(relistRepo)
	if !ok {
		return nil, errRelistUnavailable
	}
	return r, nil
}

// ListPurchased は自分が買って取引が完了した服を新しい順に（GET /api/users/me/purchased-items）。
func (u *Usecase) ListPurchased(ctx context.Context, uid string, cursor *Cursor, limit int) (PurchasedResult, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return PurchasedResult{}, err
	}
	repo, err := u.relistRepo()
	if err != nil {
		return PurchasedResult{}, err
	}
	recs, err := repo.ListPurchased(ctx, me, cursor, limit+1)
	if err != nil {
		return PurchasedResult{}, fmt.Errorf("list purchased: %w", err)
	}
	out := PurchasedResult{Items: make([]PurchasedItem, 0, min(len(recs), limit))}
	if len(recs) > limit {
		last := recs[limit-1]
		c := EncodeCursor(Cursor{Sort: sortPurchased, ListedAt: last.CompletedAt, ID: last.ID})
		out.NextCursor = &c
		recs = recs[:limit]
	}
	ids := make([]uuid.UUID, len(recs))
	for i, r := range recs {
		ids[i] = r.ID
	}
	people := map[uuid.UUID]int{}
	if c, ok := u.demand.Seekers.(ownedSeekerCounter); ok && len(ids) > 0 {
		if people, err = c.CountSeekersForOwnedItems(ctx, ids, me); err != nil {
			return PurchasedResult{}, fmt.Errorf("count seekers: %w", err)
		}
	}
	for _, r := range recs {
		it := PurchasedItem{
			ID: r.ID, Title: r.Title, Price: r.Price, CompletedAt: r.CompletedAt.UTC(),
			DemandPeopleLabel: demand.SeekerLabel(people[r.ID]), RelistStatus: r.RelistStatus,
		}
		if r.ThumbnailPath != "" {
			it.ThumbnailURL = u.publicURL(r.ThumbnailPath)
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

// Relist は買った服からワンタップで下書きを作る（POST /api/items/{itemId}/relist）。
//   - 取引が完了した買い手でなければ 404（ほかの人の買い物があるかどうかも教えない）
//   - 同じ買った服からの再出品が出品中・売り切れなら 409 RELIST_ALREADY_LISTED
//   - 下書きがもうあれば、それを返す（created = false。2 回押しても下書きは増えない）
func (u *Usecase) Relist(ctx context.Context, uid, itemID string) (RelistResult, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return RelistResult{}, err
	}
	sourceID, err := uuid.Parse(itemID)
	if err != nil {
		return RelistResult{}, ErrNotFound
	}
	repo, err := u.relistRepo()
	if err != nil {
		return RelistResult{}, err
	}
	src, err := repo.RelistSource(ctx, sourceID, me)
	if err != nil {
		return RelistResult{}, err
	}
	existing, err := repo.RelistsOf(ctx, sourceID, me)
	if err != nil {
		return RelistResult{}, fmt.Errorf("relists of: %w", err)
	}
	for _, r := range existing {
		if r.Status == StatusListed || r.Status == StatusSold {
			return RelistResult{}, errRelistAlreadyListed
		}
	}
	for _, r := range existing {
		if r.Status == StatusStandby {
			d, err := u.detail(ctx, r.ID, &me)
			return RelistResult{Item: d}, err
		}
	}

	// 写真を新しい持ち主の場所に写す（GCS の中で写すので、サーバーはファイルを読まない）
	copier, ok := u.store.(storage.Copier)
	if !ok && len(src.Photos) > 0 {
		return RelistResult{}, errRelistUnavailable
	}
	photos := make([]Media, 0, len(src.Photos))
	for _, p := range src.Photos {
		id := uuid.New()
		ext := p.StoragePath[strings.LastIndex(p.StoragePath, ".")+1:]
		dst := fmt.Sprintf("media/%s/%s.%s", me, id, ext)
		if err := copier.Copy(ctx, p.StoragePath, dst); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				continue // 元のファイルがない写真は飛ばす（下書きで写真を足せる）
			}
			return RelistResult{}, fmt.Errorf("copy photo: %w", err)
		}
		photos = append(photos, Media{ID: id, OwnerID: me, Type: MediaPhoto, StoragePath: dst,
			ContentType: p.ContentType, SizeBytes: p.SizeBytes, UploadStatus: uploadStatusUploaded})
	}

	f := src.Fields
	f.Status = StatusStandby
	f.Price, f.ShippingMethod, f.SourceAIJobID = nil, nil, nil
	f.PriceNegotiation, f.PriceNegotiationMin = "ok", nil
	newID, created, err := repo.CreateRelistDraft(ctx, me, sourceID, f, photos)
	if errors.Is(err, errRelistAlreadyListed) {
		return RelistResult{}, err
	}
	if err != nil {
		return RelistResult{}, fmt.Errorf("create relist draft: %w", err)
	}
	// 同時に押されてもう下書きがあったときは、写したファイルは使われずに残る（小さく、害はない）
	d, err := u.detail(ctx, newID, &me)
	return RelistResult{Item: d, Created: created}, err
}

var errRelistAlreadyListed = &ConflictError{Code: "RELIST_ALREADY_LISTED",
	Message: "この服はもう出品しています。出品中・売れた再出品があるあいだは、もう一度は出品できません"}

// checkRelistPublish は、再出品の下書きを出品する（standby → listed）とき、同じ買った服からの別の再出品が
// 出品中・売り切れでないかを確かめる（2 つの下書きを続けて出品する抜け道をふさぐ）。
func (u *Usecase) checkRelistPublish(ctx context.Context, itemID, sellerID uuid.UUID) error {
	repo, err := u.relistRepo()
	if err != nil {
		return nil //nolint:nilerr // 再出品の機能がない組み立て（テストの偽物）では確かめない
	}
	src, err := repo.RelistedFrom(ctx, itemID)
	if err != nil || src == nil {
		return err
	}
	others, err := repo.RelistsOf(ctx, *src, sellerID)
	if err != nil {
		return err
	}
	for _, r := range others {
		if r.ID != itemID && (r.Status == StatusListed || r.Status == StatusSold) {
			return errRelistAlreadyListed
		}
	}
	return nil
}
