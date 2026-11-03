package transaction

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
	"github.com/uttc-hackathon/backend/internal/shipping"
)

// Repository は usecase が DB に頼むこと（transactions・reviews）。テストでは偽物に差し替える。
type Repository interface {
	// InTx は fn を 1 つの DB トランザクションの中で動かす（fn に渡す context にトランザクションが入る）。
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// Create は取引を作り、その ID を返す。
	Create(ctx context.Context, sold item.SoldItem, buyerID uuid.UUID, paymentMethod string) (uuid.UUID, error)
	// LockBalance は買い手の行をロックする（売上金払いの残高チェックの前に呼ぶ。InTx の中で）。
	LockBalance(ctx context.Context, userID uuid.UUID) error
	// Balance は売上金（完了した売上 − 売上金で払った購入）。
	Balance(ctx context.Context, userID uuid.UUID) (int, error)
	// BalanceHistory は売上金の出入りを新しい順に最大 limit 件返す。
	BalanceHistory(ctx context.Context, userID uuid.UUID, limit int) ([]BalanceEntry, error)
	// Get は取引 1 件を返す。なければ ErrNotFound。
	Get(ctx context.Context, id uuid.UUID) (Record, error)
	// List は自分の取引を新しい順に最大 p.Limit 件返す。
	List(ctx context.Context, p ListParams) ([]Record, error)
	// Advance は取引の状態が from のときだけ、次の状態に進める。進めたら true（ほかの人が先に進めていたら false）。
	Advance(ctx context.Context, id uuid.UUID, from string) (bool, error)
	// SetTracking は運送会社と追跡番号を入れる・直す。発送のあとだけ。まだ発送されていなければ false。
	SetTracking(ctx context.Context, id uuid.UUID, carrier, number string) (bool, error)
	// RemindReceive は条件つきの UPDATE 1 本で催促を 1 回進める。条件に合えば（新しい回数, true）、合わなければ（0, false）。
	RemindReceive(ctx context.Context, id uuid.UUID, a ReminderAttempt) (int, bool, error)
	// CreateReview は評価を入れる。同じ取引・同じ立場の評価がすでにあれば ErrAlreadyReviewed。
	CreateReview(ctx context.Context, r NewReview) (uuid.UUID, error)
	// Reviews は取引の評価を古い順に返す。
	Reviews(ctx context.Context, txID uuid.UUID) ([]Review, error)
}

// Items は商品を売り切れにするもの（item の PostgresRepository.SellTo）。
// context に DB トランザクションが入っていれば、その中で動く。
type Items interface {
	SellTo(ctx context.Context, itemID, buyerID uuid.UUID) (item.SoldItem, error)
}

// Offers は値下げ交渉の承認済みの提案を使うもの（offer の PostgresRepository.Redeem）。
// 商品を sold にしたあと、同じ DB トランザクションの中で呼ぶ。買い手に期限内の承認済みの提案があれば、その値段を返す
// （提案を「買われた」にして、その商品の残りの提案を終わりにする。承認済みがなくても、残りの提案は終わりにする）。
type Offers interface {
	Redeem(ctx context.Context, itemID, buyerID uuid.UUID) (price int, ok bool, err error)
}

// UserDirectory は「Firebase の uid → users.id」（user の usecase が満たす。item と同じ）。
type UserDirectory interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (id uuid.UUID, found bool, err error)
}

// Notifier は通知を入れるもの（notification.Writer）。
type Notifier interface {
	Notify(ctx context.Context, n notification.New) error
}

// URLs は保存場所 → 画面に出す URL（platform/storage の Storage が満たす）。
type URLs interface {
	PublicURL(key string) string
}

type Usecase struct {
	repo   Repository
	items  Items
	users  UserDirectory
	notify Notifier
	urls   URLs
	offers Offers           // 値下げ交渉。なければ（テスト）提案は使わない
	now    func() time.Time // テストでは固定の時刻に差し替える
}

func NewUsecase(repo Repository, items Items, users UserDirectory, notify Notifier, urls URLs) *Usecase {
	return &Usecase{repo: repo, items: items, users: users, notify: notify, urls: urls, now: time.Now}
}

// UseOffers は値下げ交渉（承認済みの提案の値段で買う）をつなぐ（main.go）。
func (u *Usecase) UseOffers(o Offers) { u.offers = o }

// Purchase は商品を買う（POST /api/items/{itemId}/purchase。疑似決済）。
// 「商品を sold にする」「取引を作る」「出品者に通知する」を 1 つの DB トランザクションで行う。
func (u *Usecase) Purchase(ctx context.Context, uid, itemID string, in PurchaseInput) (Transaction, error) {
	method, err := paymentMethodOf(in)
	if err != nil {
		return Transaction{}, err
	}
	buyerID, err := u.userID(ctx, uid)
	if err != nil {
		return Transaction{}, err
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return Transaction{}, ErrNotFound
	}

	var rec Record
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		if method == PaymentBalance {
			// 買い手の行をロックしてから残高を調べる。同じ人の購入は 1 つずつになるので、同時に買っても使いすぎない。
			if err := u.repo.LockBalance(ctx, buyerID); err != nil {
				return fmt.Errorf("lock balance: %w", err)
			}
		}
		sold, err := u.items.SellTo(ctx, id, buyerID)
		switch {
		case errors.Is(err, item.ErrNotFound):
			return ErrNotFound
		case errors.Is(err, item.ErrOwnItem):
			return errCannotBuyOwnItem
		case errors.Is(err, item.ErrNotAvailable):
			return errItemNotAvailable
		case err != nil:
			return fmt.Errorf("sell item: %w", err)
		}
		// 値下げ交渉：買い手に期限内の承認済みの提案があれば、その値段で買う（値段は DB の提案から。クライアントの値は見ない）。
		// 商品を sold にしたあとなので、同時に 2 人が来ても勝つのは 1 人だけで、負けた方はここまで来ない。
		// 取引には実際に払う値段を残す（売上金・残高はそこから計算する）。出品価格がその後さらに下がっていたら安い方。
		if u.offers != nil {
			offerPrice, ok, err := u.offers.Redeem(ctx, id, buyerID)
			if err != nil {
				return fmt.Errorf("redeem offer: %w", err)
			}
			if ok && offerPrice < sold.Price {
				sold.Price = offerPrice
			}
		}
		if method == PaymentBalance {
			bal, err := u.repo.Balance(ctx, buyerID)
			if err != nil {
				return fmt.Errorf("balance: %w", err)
			}
			if bal < sold.Price {
				return errInsufficientBalance
			}
		}
		txID, err := u.repo.Create(ctx, sold, buyerID, method)
		if err != nil {
			return fmt.Errorf("create transaction: %w", err)
		}
		if rec, err = u.repo.Get(ctx, txID); err != nil {
			return err
		}
		return u.notify.Notify(ctx, notification.New{
			UserID:    sold.SellerID,
			Type:      notification.TypeTransaction,
			Title:     "商品が購入されました",
			Body:      fmt.Sprintf("「%s」が購入されました。発送の準備をして、発送したら取引画面で知らせてください。", rec.Transaction.Item.Title),
			LinkPath:  linkPath(txID),
			DedupeKey: "tx:" + txID.String() + ":purchased",
		})
	})
	if err != nil {
		return Transaction{}, err
	}
	return u.view(rec, buyerID), nil
}

// Get は取引画面（GET /api/transactions/{txId}）。当事者以外には 404。
func (u *Usecase) Get(ctx context.Context, uid, txID string) (Transaction, []Review, error) {
	me, rec, err := u.load(ctx, uid, txID)
	if err != nil {
		return Transaction{}, nil, err
	}
	reviews, err := u.repo.Reviews(ctx, rec.Transaction.ID)
	if err != nil {
		return Transaction{}, nil, err
	}
	if reviews == nil {
		reviews = []Review{} // JSON では null ではなく [] にする
	}
	return u.view(rec, me), reviews, nil
}

// List は自分の取引（GET /api/users/me/transactions）。
func (u *Usecase) List(ctx context.Context, uid string, p ListParams) (ListResult, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return ListResult{}, err
	}
	p.UserID = me
	limit := p.Limit
	p.Limit = limit + 1 // 1 件多く読んで「続きがあるか」を知る
	recs, err := u.repo.List(ctx, p)
	if err != nil {
		return ListResult{}, err
	}
	res := ListResult{Items: make([]Transaction, 0, len(recs))}
	if len(recs) > limit {
		recs = recs[:limit]
		last := recs[len(recs)-1].Transaction
		c := EncodeCursor(Cursor{PurchasedAt: last.PurchasedAt, ID: last.ID})
		res.NextCursor = &c
	}
	for _, r := range recs {
		res.Items = append(res.Items, u.view(r, me))
	}
	return res, nil
}

// Ship は「発送しました」（出品者。POST /api/transactions/{txId}/ship）。買い手に通知する。
// 運送会社と追跡番号は、あれば一緒に入れる（なければあとから SetTracking で入れられる）。
func (u *Usecase) Ship(ctx context.Context, uid, txID string, in ShipInput) (Transaction, error) {
	me, rec, err := u.load(ctx, uid, txID)
	if err != nil {
		return Transaction{}, err
	}
	t := rec.Transaction
	if roleOf(t, me) != RoleSeller {
		return Transaction{}, ErrForbidden
	}
	carrier, number, err := validateTracking(in.Carrier, in.TrackingNumber, false)
	if err != nil {
		return Transaction{}, err
	}
	if t.Status != StatusPurchased {
		return Transaction{}, errInvalidState
	}
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		if err := u.advance(ctx, t.ID, StatusPurchased); err != nil {
			return err
		}
		if carrier != "" {
			if err := u.setTracking(ctx, t.ID, carrier, number); err != nil {
				return err
			}
		}
		return u.notify.Notify(ctx, notification.New{
			UserID:    t.Buyer.ID,
			Type:      notification.TypeTransaction,
			Title:     "商品が発送されました",
			Body:      shippedBody(t.Item.Title, carrier, number),
			LinkPath:  linkPath(t.ID),
			Payload:   carrierPayload(carrier),
			DedupeKey: "tx:" + t.ID.String() + ":shipped",
		})
	})
	if err != nil {
		return Transaction{}, err
	}
	return u.reload(ctx, t.ID, me)
}

// Receive は「受け取りました」＋ 出品者の評価（買い手。POST /api/transactions/{txId}/receive）。出品者に通知する。
func (u *Usecase) Receive(ctx context.Context, uid, txID string, in ReviewInput) (Transaction, Review, error) {
	return u.review(ctx, uid, txID, in, reviewStep{
		role: RoleBuyer, from: StatusShipped,
		notifyTitle: "購入者から評価が届きました",
		notifyBody:  "「%s」の受け取りの評価が届きました。購入者を評価すると取引が完了します。",
		dedupe:      "received",
	})
}

// SellerReview は買い手を評価して取引完了（出品者。POST /api/transactions/{txId}/seller-review）。買い手に通知する。
func (u *Usecase) SellerReview(ctx context.Context, uid, txID string, in ReviewInput) (Transaction, Review, error) {
	return u.review(ctx, uid, txID, in, reviewStep{
		role: RoleSeller, from: StatusReceived,
		notifyTitle: "出品者から評価が届きました",
		notifyBody:  "「%s」の取引が完了しました。ありがとうございました。",
		dedupe:      "completed",
	})
}

// reviewStep は「評価して状態を進める」2 つの手順（受取評価・出品者評価）の違い。
type reviewStep struct {
	role        string // 評価できる立場
	from        string // この状態のときだけできる
	notifyTitle string
	notifyBody  string // %s に商品名が入る
	dedupe      string
}

func (u *Usecase) review(ctx context.Context, uid, txID string, in ReviewInput, step reviewStep) (Transaction, Review, error) {
	me, rec, err := u.load(ctx, uid, txID)
	if err != nil {
		return Transaction{}, Review{}, err
	}
	t := rec.Transaction
	if roleOf(t, me) != step.role {
		return Transaction{}, Review{}, ErrForbidden
	}
	rating, comment, err := validateReview(in)
	if err != nil {
		return Transaction{}, Review{}, err
	}
	if t.Status != step.from {
		return Transaction{}, Review{}, errInvalidState
	}

	reviewer, reviewee := t.Buyer, t.Seller
	if step.role == RoleSeller {
		reviewer, reviewee = t.Seller, t.Buyer
	}
	var review Review
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		if err := u.advance(ctx, t.ID, step.from); err != nil {
			return err
		}
		id, err := u.repo.CreateReview(ctx, NewReview{
			TransactionID: t.ID, ReviewerID: reviewer.ID, RevieweeID: reviewee.ID,
			ReviewerRole: step.role, Rating: rating, Comment: comment,
		})
		if errors.Is(err, ErrAlreadyReviewed) {
			return errInvalidState
		}
		if err != nil {
			return fmt.Errorf("create review: %w", err)
		}
		reviews, err := u.repo.Reviews(ctx, t.ID)
		if err != nil {
			return err
		}
		for _, r := range reviews {
			if r.ID == id {
				review = r
			}
		}
		if err := u.notify.Notify(ctx, notification.New{
			UserID:    reviewee.ID,
			Type:      notification.TypeReview,
			Title:     step.notifyTitle,
			Body:      fmt.Sprintf(step.notifyBody, t.Item.Title),
			LinkPath:  linkPath(t.ID),
			Payload:   map[string]any{"rating": rating},
			DedupeKey: "tx:" + t.ID.String() + ":" + step.dedupe,
		}); err != nil {
			return err
		}
		if step.role != RoleSeller {
			return nil
		}
		// 取引が完了した。出品者の売上金に入る（売上金は取引から計算するので、ここは知らせるだけ）。
		return u.notify.Notify(ctx, notification.New{
			UserID:    t.Seller.ID,
			Type:      notification.TypeTransaction,
			Title:     "売上金が入りました",
			Body:      fmt.Sprintf("「%s」の売上金に¥%sが入りました。デモのため、振込はできません。", t.Item.Title, formatYen(t.Price)),
			LinkPath:  "/mypage",
			DedupeKey: "tx:" + t.ID.String() + ":balance",
		})
	})
	if err != nil {
		return Transaction{}, Review{}, err
	}
	tx, err := u.reload(ctx, t.ID, me)
	return tx, review, err
}

// validateReview は評価の入力を確かめる。コメントは前後の空白を取り、省略なら ""。
func validateReview(in ReviewInput) (rating, comment string, err error) {
	errs := map[string]string{}
	switch {
	case in.Rating == nil:
		errs["rating"] = "required"
	case !slices.Contains(ratings, *in.Rating):
		errs["rating"] = "invalid"
	default:
		rating = *in.Rating
	}
	if in.Comment != nil {
		comment = strings.TrimSpace(*in.Comment)
		if utf8.RuneCountInString(comment) > maxCommentLength {
			errs["comment"] = "too_long"
		}
	}
	if len(errs) > 0 {
		return "", "", &ValidationError{Fields: errs}
	}
	return rating, comment, nil
}

// advance は状態を from から次へ進める。ほかのリクエストが先に進めていたら 409。
func (u *Usecase) advance(ctx context.Context, id uuid.UUID, from string) error {
	ok, err := u.repo.Advance(ctx, id, from)
	if err != nil {
		return fmt.Errorf("advance transaction: %w", err)
	}
	if !ok {
		return errInvalidState
	}
	return nil
}

// load はログイン中の人と取引を読む。当事者でなければ ErrNotFound（存在を見せない）。
func (u *Usecase) load(ctx context.Context, uid, txID string) (uuid.UUID, Record, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return uuid.Nil, Record{}, err
	}
	id, err := uuid.Parse(txID)
	if err != nil {
		return uuid.Nil, Record{}, ErrNotFound
	}
	rec, err := u.repo.Get(ctx, id)
	if err != nil {
		return uuid.Nil, Record{}, err
	}
	if roleOf(rec.Transaction, me) == "" {
		return uuid.Nil, Record{}, ErrNotFound
	}
	return me, rec, nil
}

func (u *Usecase) reload(ctx context.Context, id, me uuid.UUID) (Transaction, error) {
	rec, err := u.repo.Get(ctx, id)
	if err != nil {
		return Transaction{}, err
	}
	return u.view(rec, me), nil
}

// view は取引を「me から見た形」にする（立場・次にすること・サムネイルの URL）。
func (u *Usecase) view(rec Record, me uuid.UUID) Transaction {
	t := rec.Transaction
	t.MyRole = roleOf(t, me)
	t.NextAction = NextAction(t.Status, t.MyRole)
	t.Shipping = u.shippingView(rec, t.MyRole)
	t.Reminder = reminderView(rec, t.MyRole, u.now())
	if rec.ThumbnailPath != "" {
		s := u.urls.PublicURL(rec.ThumbnailPath)
		t.Item.ThumbnailURL = &s
	}
	return t
}

// roleOf は me がこの取引の買い手か出品者か（どちらでもなければ ""）。
func roleOf(t Transaction, me uuid.UUID) string {
	switch me {
	case t.Buyer.ID:
		return RoleBuyer
	case t.Seller.ID:
		return RoleSeller
	default:
		return ""
	}
}

// NextAction は、その立場の人が次にすること（api-design.md 4.9）。
func NextAction(status, role string) string {
	seller := role == RoleSeller
	switch status {
	case StatusPurchased:
		if seller {
			return ActionShip
		}
		return ActionWaitForShipping
	case StatusShipped:
		if seller {
			return ActionWaitForReceive
		}
		return ActionReceiveAndReview
	case StatusReceived:
		if seller {
			return ActionSellerReview
		}
		return ActionWaitForSellerReview
	default:
		return ActionNone
	}
}

func linkPath(txID uuid.UUID) string { return "/transactions/" + txID.String() }

// userID はログイン中の人のユーザー ID。まだ登録していなければ ErrNotRegistered。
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

// shippedBody は「発送しました」の通知の本文。運送会社が分かっていれば入れる。
func shippedBody(title, carrier, number string) string {
	if carrier == "" {
		return fmt.Sprintf("「%s」が発送されました。届いたら取引画面で受け取りの評価をしてください。", title)
	}
	return fmt.Sprintf("「%s」が%sで発送されました（追跡番号 %s）。届いたら取引画面で受け取りの評価をしてください。",
		title, shipping.CarrierNames[carrier], number)
}

// SetTracking は運送会社と追跡番号を入れる・直す（出品者だけ。PUT /api/transactions/{txId}/tracking）。
// 発送のあとだけできる。はじめて入れたときだけ買い手に通知する（直したときは通知しない）。
func (u *Usecase) SetTracking(ctx context.Context, uid, txID string, in TrackingInput) (Transaction, error) {
	me, rec, err := u.load(ctx, uid, txID)
	if err != nil {
		return Transaction{}, err
	}
	t := rec.Transaction
	if roleOf(t, me) != RoleSeller {
		return Transaction{}, ErrForbidden
	}
	carrier, number, err := validateTracking(in.Carrier, in.TrackingNumber, true)
	if err != nil {
		return Transaction{}, err
	}
	if t.Status == StatusPurchased {
		return Transaction{}, errInvalidState
	}
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		if err := u.setTracking(ctx, t.ID, carrier, number); err != nil {
			return err
		}
		return u.notify.Notify(ctx, notification.New{
			UserID:    t.Buyer.ID,
			Type:      notification.TypeTransaction,
			Title:     "追跡番号が登録されました",
			Body:      fmt.Sprintf("「%s」の追跡番号が登録されました（%s %s）。取引画面から配送状況を確認できます。", t.Item.Title, shipping.CarrierNames[carrier], number),
			LinkPath:  linkPath(t.ID),
			Payload:   carrierPayload(carrier),
			DedupeKey: "tx:" + t.ID.String() + ":tracking",
		})
	})
	if err != nil {
		return Transaction{}, err
	}
	return u.reload(ctx, t.ID, me)
}

func (u *Usecase) setTracking(ctx context.Context, id uuid.UUID, carrier, number string) error {
	ok, err := u.repo.SetTracking(ctx, id, carrier, number)
	if err != nil {
		return fmt.Errorf("set tracking: %w", err)
	}
	if !ok {
		return errInvalidState
	}
	return nil
}

// validateTracking は運送会社と追跡番号の入力を確かめる（番号は整えて返す）。
// required が false で両方とも送られていなければ、何も入れない（"" を返す）。片方だけは 400。
func validateTracking(carrier, number *string, required bool) (string, string, error) {
	errs := map[string]string{}
	if !required && carrier == nil && number == nil {
		return "", "", nil
	}
	var c, n string
	switch {
	case carrier == nil:
		errs["carrier"] = "required"
	case !shipping.ValidCarrier(*carrier):
		errs["carrier"] = "invalid"
	default:
		c = *carrier
	}
	switch {
	case number == nil:
		errs["trackingNumber"] = "required"
	default:
		n = shipping.NormalizeTracking(*number)
		if !shipping.ValidTracking(n) {
			errs["trackingNumber"] = "invalid"
		}
	}
	if len(errs) > 0 {
		return "", "", &ValidationError{Fields: errs}
	}
	return c, n, nil
}

// shippingView は取引の配送情報（運送会社・追跡番号・到着の目安・目安のタイムライン）。
// 日数は出品者 → 買い手の都道府県から決める。どちらかが未設定なら一般的な目安にする。
func (u *Usecase) shippingView(rec Record, role string) Shipping {
	t := rec.Transaction
	eta := shipping.EstimateDays(rec.SellerPrefecture, rec.BuyerPrefecture)
	info := ETAInfo{MinDays: eta.MinDays, MaxDays: eta.MaxDays, Basis: "generic"}
	if eta.Known {
		info.Basis = "prefecture"
	}
	mine := rec.BuyerPrefecture
	if role == RoleSeller {
		mine = rec.SellerPrefecture
	}
	info.MyPrefectureMissing = mine == nil
	if t.ShippedAt != nil {
		e, l := eta.Window(*t.ShippedAt)
		info.EarliestAt, info.LatestAt = &e, &l
	}
	received := t.Status == StatusReceived || t.Status == StatusCompleted
	s := Shipping{ETA: info, Timeline: shipping.Timeline(t.ShippedAt, eta, received, u.now())}
	if rec.Carrier != nil && rec.TrackingNumber != nil {
		c, n := *rec.Carrier, *rec.TrackingNumber
		name := shipping.CarrierNames[c]
		s.Carrier, s.CarrierName, s.TrackingNumber = &c, &name, &n
		if link, prefilled := shipping.TrackingLink(c, n); link != "" {
			s.TrackingURL, s.TrackingPrefilled = &link, prefilled
		}
	}
	return s
}

// carrierPayload は通知の payload（画面が「ヤマト運輸で発送」と出すため）。運送会社がなければ nil。
func carrierPayload(carrier string) map[string]any {
	if carrier == "" {
		return nil
	}
	return map[string]any{"carrier": carrier, "carrierName": shipping.CarrierNames[carrier]}
}

// paymentMethodOf は入力の支払い方法を確かめる。省略か "mock"（古い画面）なら card。
func paymentMethodOf(in PurchaseInput) (string, error) {
	if in.PaymentMethod == nil {
		return PaymentCard, nil
	}
	switch m := *in.PaymentMethod; m {
	case PaymentMock:
		return PaymentCard, nil
	case PaymentCard, PaymentKonbini, PaymentBalance:
		return m, nil
	}
	return "", &ValidationError{Fields: map[string]string{"paymentMethod": "invalid"}}
}

// Balance は売上金と出入りの履歴（GET /api/users/me/balance）。
func (u *Usecase) Balance(ctx context.Context, uid string) (Balance, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return Balance{}, err
	}
	var res Balance
	if res.Balance, err = u.repo.Balance(ctx, me); err != nil {
		return Balance{}, err
	}
	if res.History, err = u.repo.BalanceHistory(ctx, me, balanceHistoryLimit); err != nil {
		return Balance{}, err
	}
	return res, nil
}

// formatYen は 12345 → "12,345"。
func formatYen(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
