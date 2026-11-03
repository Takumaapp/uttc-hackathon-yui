package offer

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// Repository は usecase が DB に頼むこと（price_offers。商品は読むだけ）。テストでは本物の DB を使う。
type Repository interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	Item(ctx context.Context, id uuid.UUID) (ItemRecord, error)
	Upsert(ctx context.Context, itemID, buyerID, sellerID uuid.UUID, listingPrice, price int, message string) (uuid.UUID, error)
	Get(ctx context.Context, id uuid.UUID) (Record, error)
	Mine(ctx context.Context, itemID, buyerID uuid.UUID) (Record, bool, error)
	ListForSeller(ctx context.Context, sellerID uuid.UUID, itemID *uuid.UUID) ([]Record, error)
	Answer(ctx context.Context, id, sellerID uuid.UUID, status string) (bool, error)
	SeekerRepository
}

// UserDirectory は「Firebase の uid → users.id」（user の usecase が満たす。ほかのモジュールと同じ）。
type UserDirectory interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (id uuid.UUID, found bool, err error)
}

// Notifier は通知を入れるもの（notification.Writer）。
type Notifier interface {
	Notify(ctx context.Context, n notification.New) error
}

// SeekerFinder は「この商品を探している人」の ID（demand の PostgresRepository.SeekerIDsForItem。数え方は CountSeekersForItems と同じ）。
// ID は出品者には見せない。
type SeekerFinder interface {
	SeekerIDsForItem(ctx context.Context, itemID uuid.UUID) ([]uuid.UUID, error)
}

// BatchNotifier は通知を人ごとにまとめて 1 回の SQL で入れるもの（notification.Writer.NotifyEach）。
type BatchNotifier interface {
	NotifyEach(ctx context.Context, typ string, ns []notification.New) (int, error)
}

// DemandRecorder は需要ログを書くもの（demand の Recorder）。
type DemandRecorder interface {
	RecordItemEvent(ctx context.Context, ev demand.ItemEvent) (bool, error)
}

// URLs は保存場所 → 画面に出す URL（platform/storage の Storage が満たす）。
type URLs interface {
	PublicURL(key string) string
}

const recordTimeout = 3 * time.Second // 需要ログを書く上限（comment と同じ）

type Usecase struct {
	repo    Repository
	users   UserDirectory
	notify  Notifier
	urls    URLs
	demand  DemandRecorder // なければ需要ログは書かない
	seekers SeekerFinder   // 探している人へのオファー（UseSeekers でつなぐ）
	batch   BatchNotifier
	now     func() time.Time
}

func NewUsecase(repo Repository, users UserDirectory, notify Notifier, urls URLs) *Usecase {
	return &Usecase{repo: repo, users: users, notify: notify, urls: urls, now: time.Now}
}

// UseDemand は需要ログの書き込み先をつなぐ（main.go）。
func (u *Usecase) UseDemand(d DemandRecorder) { u.demand = d }

// UseSeekers は「探している人にオファーを送る」をつなぐ（main.go）。
func (u *Usecase) UseSeekers(f SeekerFinder, b BatchNotifier) { u.seekers, u.batch = f, b }

// Post は値下げ交渉を出す（POST /api/items/{itemId}/offers）。同じ人・同じ商品の古い提案は置きかわる。
// 「提案を入れる」「出品者に通知する」を 1 つの DB トランザクションで行う（需要ログは外で、失敗しても提案は成功させる）。
func (u *Usecase) Post(ctx context.Context, uid, itemID string, in PostInput) (Offer, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return Offer{}, err
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return Offer{}, ErrNotFound
	}
	if in.Price == nil {
		return Offer{}, &ValidationError{Fields: map[string]string{"price": "required"}}
	}
	message := ""
	if in.Message != nil {
		message = strings.TrimSpace(*in.Message)
	}
	if utf8.RuneCountInString(message) > MaxMessageLen {
		return Offer{}, &ValidationError{Fields: map[string]string{"message": "too_long"}}
	}

	var it ItemRecord
	var offerID uuid.UUID
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		var err error
		if it, err = u.repo.Item(ctx, id); err != nil {
			return err
		}
		switch {
		case it.SellerID == me:
			return errOwnItem
		case it.Hidden || it.Status != "listed" || it.Price == nil:
			return errNotAvailable // 非表示・スタンバイ・売り切れ・停止中
		case !it.Negotiable:
			return errNotAccepting
		}
		if verr := checkPrice(*in.Price, *it.Price); verr != nil {
			return verr
		}
		if offerID, err = u.repo.Upsert(ctx, id, me, it.SellerID, *it.Price, *in.Price, message); err != nil {
			return fmt.Errorf("upsert offer: %w", err)
		}
		// 買い手の名前は通知に入れない（出品者は提案の画面で見る。DM と同じ）
		return u.notify.Notify(ctx, notification.New{
			UserID:    it.SellerID,
			Type:      notification.TypeOfferReceived,
			Title:     fmt.Sprintf("¥%sで買いたい人がいます", yen(*in.Price)),
			Body:      fmt.Sprintf("「%s」に値下げ交渉が届きました。承認かお断りを選んでください。", it.Title),
			LinkPath:  "/offers",
			Payload:   map[string]any{"offerId": offerID.String(), "itemId": id.String(), "price": *in.Price},
			DedupeKey: "offer:" + offerID.String() + ":" + strconv.FormatInt(u.now().UnixMicro(), 10) + ":received",
		})
	})
	if err != nil {
		return Offer{}, err
	}
	u.recordDemand(ctx, me, it)

	rec, err := u.repo.Get(ctx, offerID)
	if err != nil {
		return Offer{}, err
	}
	return u.view(rec, me), nil
}

// checkPrice は「出品価格より安く、半額以上（かつ 300 円以上）」を確かめる。
func checkPrice(price, listing int) error {
	min, ok := MinOfferPrice(listing)
	if !ok {
		return errCannotNegotiate
	}
	switch {
	case price >= listing:
		return &ValidationError{Fields: map[string]string{"price": "too_high"}}
	case price < min:
		return &ValidationError{Fields: map[string]string{"price": "too_low"}}
	}
	return nil
}

// Mine は買い手が自分の提案を見る（GET /api/items/{itemId}/offers/mine）。なければ nil。
// 見えるのは自分の提案だけなので、商品が見えない・ない場合も同じく nil を返す（存在を見せない）。
func (u *Usecase) Mine(ctx context.Context, uid, itemID string) (*Offer, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return nil, ErrNotFound
	}
	rec, ok, err := u.repo.Mine(ctx, id, me)
	if err != nil || !ok {
		return nil, err
	}
	o := u.view(rec, me)
	return &o, nil
}

// ListForItem は出品者がその商品に届いた交渉を見る（GET /api/items/{itemId}/offers）。出品者以外は 404。
func (u *Usecase) ListForItem(ctx context.Context, uid, itemID string) ([]Offer, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return nil, ErrNotFound
	}
	it, err := u.repo.Item(ctx, id)
	if err != nil {
		return nil, err
	}
	if it.SellerID != me {
		return nil, ErrNotFound
	}
	return u.listFor(ctx, me, &id)
}

// ListReceived は出品者の「届いた交渉」（GET /api/users/me/offers/received）。
func (u *Usecase) ListReceived(ctx context.Context, uid string) ([]Offer, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return nil, err
	}
	return u.listFor(ctx, me, nil)
}

func (u *Usecase) listFor(ctx context.Context, me uuid.UUID, itemID *uuid.UUID) ([]Offer, error) {
	recs, err := u.repo.ListForSeller(ctx, me, itemID)
	if err != nil {
		return nil, err
	}
	out := make([]Offer, 0, len(recs)) // JSON では null ではなく [] にする
	for _, r := range recs {
		o := u.view(r, me)
		if o.Status == StatusExpired {
			continue // 期限が切れた承認済みは「届いた交渉」から外す
		}
		out = append(out, o)
	}
	return out, nil
}

// Get は提案 1 件（GET /api/offers/{offerId}）。買い手と出品者以外は 404。
func (u *Usecase) Get(ctx context.Context, uid, offerID string) (Offer, error) {
	me, rec, err := u.load(ctx, uid, offerID)
	if err != nil {
		return Offer{}, err
	}
	return u.view(rec, me), nil
}

// Approve は承認（POST /api/offers/{offerId}/approve）。出品者だけ。買い手に通知する。
func (u *Usecase) Approve(ctx context.Context, uid, offerID string) (Offer, error) {
	return u.answer(ctx, uid, offerID, StatusApproved)
}

// Decline はお断り（POST /api/offers/{offerId}/decline）。出品者だけ。買い手に丁寧に知らせる。
func (u *Usecase) Decline(ctx context.Context, uid, offerID string) (Offer, error) {
	return u.answer(ctx, uid, offerID, StatusDeclined)
}

func (u *Usecase) answer(ctx context.Context, uid, offerID, status string) (Offer, error) {
	me, rec, err := u.load(ctx, uid, offerID)
	if err != nil {
		return Offer{}, err
	}
	if rec.SellerID != me {
		return Offer{}, ErrForbidden // 買い手が呼んだ
	}
	if rec.Status != StatusPending {
		return Offer{}, errNotPending
	}
	if status == StatusApproved && (rec.ItemStatus != "listed" || u.itemHidden(ctx, rec.ItemID)) {
		return Offer{}, errNotAvailable
	}
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		ok, err := u.repo.Answer(ctx, rec.ID, me, status)
		if err != nil {
			return fmt.Errorf("answer offer: %w", err)
		}
		if !ok {
			return errNotPending // 同時に別の操作が先に返事をした
		}
		return u.notify.Notify(ctx, answerNotification(rec, status))
	})
	if err != nil {
		return Offer{}, err
	}
	rec, err = u.repo.Get(ctx, rec.ID)
	if err != nil {
		return Offer{}, err
	}
	return u.view(rec, me), nil
}

// itemHidden は商品が非表示かどうか（読めなければ false。承認の本当のチェックは購入のときにもう一度ある）。
func (u *Usecase) itemHidden(ctx context.Context, itemID uuid.UUID) bool {
	it, err := u.repo.Item(ctx, itemID)
	return err == nil && it.Hidden
}

// answerNotification は買い手への通知。承認は期限（48 時間）つき。
func answerNotification(rec Record, status string) notification.New {
	n := notification.New{
		UserID:    rec.BuyerID,
		Type:      notification.TypeOfferAnswered,
		LinkPath:  "/items/" + rec.ItemID.String(),
		Payload:   map[string]any{"offerId": rec.ID.String(), "itemId": rec.ItemID.String(), "price": rec.Price, "result": status},
		DedupeKey: "offer:" + rec.ID.String() + ":" + strconv.FormatInt(rec.UpdatedAt.UnixMicro(), 10) + ":" + status,
	}
	if status == StatusApproved {
		n.Title = fmt.Sprintf("¥%sで買えるようになりました（%d時間）", yen(rec.Price), ValidHours)
		n.Body = fmt.Sprintf("「%s」の値下げ交渉が成立しました。%d時間以内に、商品の画面から交渉成立価格で購入できます。", rec.ItemTitle, ValidHours)
	} else {
		n.Title = "値下げ交渉のお返事が届きました"
		n.Body = fmt.Sprintf("「%s」は、今回はご希望の価格での取引が難しいとのことでした。ご提案ありがとうございました。元の価格での購入や、別の金額での再提案もできます。", rec.ItemTitle)
	}
	return n
}

// load は提案を読み、当事者（買い手か出品者）でなければ ErrNotFound にする（存在を見せない）。
func (u *Usecase) load(ctx context.Context, uid, offerID string) (uuid.UUID, Record, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return uuid.Nil, Record{}, err
	}
	id, err := uuid.Parse(offerID)
	if err != nil {
		return uuid.Nil, Record{}, ErrNotFound
	}
	rec, err := u.repo.Get(ctx, id)
	if err != nil {
		return uuid.Nil, Record{}, err
	}
	if rec.BuyerID != me && (rec.SellerID != me || rec.Direction == DirectionSellerToSeekers) {
		// 「探している人」へのオファーは、出品者にも見せない（だれが受け取ったかが分かってしまうため）
		return uuid.Nil, Record{}, ErrNotFound
	}
	return me, rec, nil
}

// view は API の形にする。買い手の名前は出品者にだけ見せる。状態は期限を今と比べて決める（遅延評価）。
func (u *Usecase) view(r Record, me uuid.UUID) Offer {
	o := Offer{
		ID: r.ID, ItemID: r.ItemID, ItemTitle: r.ItemTitle,
		Status: EffectiveStatus(r.Status, r.ExpiresAt, u.now()),
		Price:  r.Price, ListingPrice: r.ListingPrice, Message: r.Message, MyRole: "buyer", Direction: r.Direction,
		RespondedAt: r.RespondedAt, ExpiresAt: r.ExpiresAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.ThumbnailPath != "" {
		url := u.urls.PublicURL(r.ThumbnailPath)
		o.ThumbnailURL = &url
	}
	if r.SellerID == me {
		o.MyRole = "seller"
		o.Buyer = &Party{ID: r.BuyerID, DisplayName: r.BuyerName}
	}
	return o
}

// recordDemand は需要ログに price_offer を書く。失敗はログだけ（提案は成功させる）。
func (u *Usecase) recordDemand(ctx context.Context, me uuid.UUID, it ItemRecord) {
	if u.demand == nil {
		return
	}
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	_, err := u.demand.RecordItemEvent(c, demand.ItemEvent{
		UserID: me, Type: demand.EventPriceOffer, Source: demand.SourceDetail, ItemID: it.ID,
		CategoryCode: it.CategoryCode, ColorCode: it.ColorCode, MaterialCode: it.MaterialCode,
		GenderTarget: it.GenderTarget, FitHeightMin: it.FitHeightMin, FitHeightMax: it.FitHeightMax,
	})
	if err != nil {
		slog.WarnContext(c, "demand log failed", "what", "price_offer", "err", err)
	}
}

func (u *Usecase) userID(ctx context.Context, uid string) (uuid.UUID, error) {
	id, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return uuid.Nil, fmt.Errorf("find user: %w", err)
	}
	if !found {
		return uuid.Nil, ErrNotRegistered
	}
	return id, nil
}

// yen は 4800 → "4,800"。
func yen(n int) string {
	s := strconv.Itoa(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}
