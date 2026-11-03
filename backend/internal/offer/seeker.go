package offer

// 探している人にオファーを送る（出品者 → 探している人。requirements.md「探している人へのオファーの決定事項」。決めたのはオーナー）。
//
//   - 受け取る人 ＝ その商品の「探している人」（demand の SeekerIDsForItem。数え方は CountSeekersForItems と同じ 1 つの定義）
//     から、出品者本人・需要の共有をやめた人（SQL 側）、すでに有効なオファーを持っている人を除いた人（最大 100 人）。
//   - 出品者には人数だけを見せる（だれに届いたかは、どの API にも出さない）。3 人（k = 3）未満なら送れない。
//   - 1 つの商品に 24 時間に 1 回・合計 3 回まで。送るたびに前回より安い値段にする。
//   - 受け取った人ごとに price_offers を作る（はじめから approved ＝ すぐ買える。48 時間）。通知は出品者の名前を入れない。
//   - 連打・同時でも 1 回しか通らないのは、商品の行を FOR UPDATE でロックして、履歴を読み直してから入れるから。
//   - Cloud Run は応答のあと CPU を絞るので、挿入も通知も、このリクエストの中で 1 回の SQL ずつまとめて行う。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/notification"
)

const (
	MinRecipients  = 3              // k = 3：これより少ない人数には送れない（特定の 1〜2 人を狙えないように）
	MaxRecipients  = 100            // 1 回に届ける人数の上限
	MaxSeekerSends = 3              // 1 つの商品に合計 3 回まで
	SeekerCooldown = 24 * time.Hour // 前回の送信から 24 時間あける
	notifyTitleMax = 40             // 通知の見出しに入れる商品名の長さ（文字数）
)

// 送れない理由（SeekerOfferState.BlockedReason）。
const (
	BlockedUnavailable = "unavailable" // 非表示・スタンバイ・売り切れ・停止中
	BlockedLimit       = "limit"       // 3 回送り終えた
	BlockedCooldown    = "cooldown"    // 前回から 24 時間たっていない
	BlockedNoRoom      = "no_room"     // もう下げられる値段がない（前回の値段が下限）
	BlockedFewSeekers  = "few_seekers" // 届く人が 3 人未満
)

var (
	errSeekerUnavailable = &ConflictError{Code: "ITEM_NOT_AVAILABLE", Message: "この商品は今はオファーを送れません"}
	errSeekerLimit       = &ConflictError{Code: "SEEKER_OFFER_LIMIT_REACHED", Message: "この商品へのオファーは 3 回までです"}
	errSeekerNoRoom      = &ConflictError{Code: "SEEKER_OFFER_NO_ROOM", Message: "前回より安くできる値段がありません"}
	errFewSeekers        = &ConflictError{Code: "NOT_ENOUGH_SEEKERS", Message: "届く人が 3 人未満のときは送れません"}
	errSeekersNotWired   = errors.New("seeker offers are not wired")
)

// SeekerItem は送る前に読む商品（行をロックして読む）。
type SeekerItem struct {
	ID       uuid.UUID
	SellerID uuid.UUID
	Status   string
	Hidden   bool
	Title    string
	Price    *int
}

// Recipient は受け取る人（内部だけ。API には出さない）。Holder ＝ 前の送信のオファーがまだ有効な人。
type Recipient struct {
	ID     uuid.UUID
	Holder bool
}

// SendRecord は送信の履歴 1 件（人数だけ。受け取った人は持たない）。
type SendRecord struct {
	ID             uuid.UUID
	ListingPrice   int
	Price          int
	Message        string
	RecipientCount int
	PurchasedCount int
	SentAt         time.Time
}

// SeekerRepository は「探している人にオファーを送る」が DB に頼むこと（PostgresRepository が満たす）。
type SeekerRepository interface {
	// LockSeekerItem は商品の行を FOR UPDATE でロックして読む（トランザクションの中で呼ぶ）。なければ ErrNotFound。
	LockSeekerItem(ctx context.Context, id uuid.UUID) (SeekerItem, error)
	Sends(ctx context.Context, itemID uuid.UUID) ([]SendRecord, error)
	// Recipients は候補のうち、ランダムな順に max 人まで（Holder ＝ すでに有効なオファーを持つ人）。
	Recipients(ctx context.Context, itemID uuid.UUID, candidates []uuid.UUID, max int) ([]Recipient, error)
	UpdateSeekerOffers(ctx context.Context, itemID, sendID uuid.UUID, listingPrice, price int, message string, buyers []uuid.UUID) (int, error)
	InsertSend(ctx context.Context, itemID, sellerID uuid.UUID, listingPrice, price int, message string, recipients int) (uuid.UUID, time.Time, error)
	InsertSeekerOffers(ctx context.Context, itemID, sellerID, sendID uuid.UUID, listingPrice, price int, message string, buyers []uuid.UUID) (int, error)
}

// SeekerSendInput は POST /api/items/{itemId}/seeker-offers の入力。
type SeekerSendInput struct {
	Price   *int    `json:"price"`
	Message *string `json:"message"`
}

// SeekerSendView は送信の履歴 1 件（API）。
type SeekerSendView struct {
	ID             uuid.UUID `json:"id"`
	Price          int       `json:"price"`
	ListingPrice   int       `json:"listingPrice"`
	Message        string    `json:"message"`
	RecipientCount int       `json:"recipientCount"`
	PurchasedCount int       `json:"purchasedCount"` // そのうち買った人の数（人数だけ）
	SentAt         time.Time `json:"sentAt"`
}

// SeekerOfferState は GET / POST /api/items/{itemId}/seeker-offers の中身。
type SeekerOfferState struct {
	ListingPrice int `json:"listingPrice"`
	MinPrice     int `json:"minPrice"` // 出せる値段の下限（半額以上・300 円以上）
	MaxPrice     int `json:"maxPrice"` // 出せる値段の上限（出品価格より安く、前回より安く）。出せなければ 0
	// RecipientCount は届く人数。3 人未満は null（正確な人数を出さない。「探している人」と同じ）
	RecipientCount *int   `json:"recipientCount"`
	RecipientLabel string `json:"recipientLabel"` // "12人" / "少数"。0 人なら ""
	MinRecipients  int    `json:"minRecipients"`
	MaxRecipients  int    `json:"maxRecipients"`
	ValidHours     int    `json:"validHours"`
	SendsUsed      int    `json:"sendsUsed"`
	MaxSends       int    `json:"maxSends"`
	CanSend        bool   `json:"canSend"`
	// BlockedReason は送れないときだけ：unavailable / limit / cooldown / no_room / few_seekers
	BlockedReason string           `json:"blockedReason"`
	AvailableAt   *time.Time       `json:"availableAt"` // cooldown のとき、次に送れる時刻
	Sends         []SeekerSendView `json:"sends"`       // 新しい順
}

// seekerBlock は、送る商品と履歴から「いま送れない理由」を決める（人数は見ない）。送れるなら ""。
func seekerBlock(it SeekerItem, sends []SendRecord, now time.Time) (string, *time.Time) {
	switch {
	case it.Hidden || it.Status != "listed" || it.Price == nil:
		return BlockedUnavailable, nil
	case len(sends) >= MaxSeekerSends:
		return BlockedLimit, nil
	}
	if len(sends) > 0 {
		if next := sends[0].SentAt.Add(SeekerCooldown); now.Before(next) {
			return BlockedCooldown, &next
		}
	}
	return "", nil
}

// seekerPriceRange は出せる値段の範囲 [lo, hi]（hi が lo より小さければ出せない）。
func seekerPriceRange(listing int, sends []SendRecord) (lo, hi int) {
	lo, _ = MinOfferPrice(listing)
	hi = listing - 1
	if len(sends) > 0 && sends[0].Price-1 < hi {
		hi = sends[0].Price - 1 // 前回より安く
	}
	return lo, hi
}

func seekerBlockError(reason string, at *time.Time) error {
	switch reason {
	case BlockedLimit:
		return errSeekerLimit
	case BlockedCooldown:
		fields := map[string]string{}
		if at != nil {
			fields["availableAt"] = at.UTC().Format(time.RFC3339)
		}
		return &ConflictError{Code: "SEEKER_OFFER_COOLDOWN", Message: "前回のオファーから 24 時間はあけてください", Status: 429, Fields: fields}
	default:
		return errSeekerUnavailable
	}
}

// sellerItem は商品を読み、出品者本人でなければ ErrNotFound にする（存在を見せない）。
func (u *Usecase) sellerItem(ctx context.Context, uid, itemID string) (uuid.UUID, ItemRecord, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return uuid.Nil, ItemRecord{}, err
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return uuid.Nil, ItemRecord{}, ErrNotFound
	}
	it, err := u.repo.Item(ctx, id)
	if err != nil {
		return uuid.Nil, ItemRecord{}, err
	}
	if it.SellerID != me {
		return uuid.Nil, ItemRecord{}, ErrNotFound
	}
	return me, it, nil
}

// candidates は受け取る人の候補（探している人。ID は外に出さない）。
func (u *Usecase) candidates(ctx context.Context, itemID uuid.UUID) ([]uuid.UUID, error) {
	if u.seekers == nil {
		return nil, errSeekersNotWired
	}
	ids, err := u.seekers.SeekerIDsForItem(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("find seekers: %w", err)
	}
	return ids, nil
}

// SeekerOffers は送る前の画面と履歴（GET /api/items/{itemId}/seeker-offers）。出品者以外は 404。
func (u *Usecase) SeekerOffers(ctx context.Context, uid, itemID string) (SeekerOfferState, error) {
	_, it, err := u.sellerItem(ctx, uid, itemID)
	if err != nil {
		return SeekerOfferState{}, err
	}
	sends, err := u.repo.Sends(ctx, it.ID)
	if err != nil {
		return SeekerOfferState{}, fmt.Errorf("list sends: %w", err)
	}
	state := u.seekerState(it, sends)
	if state.BlockedReason == BlockedUnavailable {
		return state, nil
	}
	cands, err := u.candidates(ctx, it.ID)
	if err != nil {
		return SeekerOfferState{}, err
	}
	rec, err := u.repo.Recipients(ctx, it.ID, cands, MaxRecipients)
	if err != nil {
		return SeekerOfferState{}, fmt.Errorf("filter recipients: %w", err)
	}
	applyRecipients(&state, len(rec))
	return state, nil
}

// seekerState は人数をまだ入れない画面の状態。
func (u *Usecase) seekerState(it ItemRecord, sends []SendRecord) SeekerOfferState {
	st := SeekerOfferState{
		MinRecipients: MinRecipients, MaxRecipients: MaxRecipients, ValidHours: ValidHours,
		SendsUsed: len(sends), MaxSends: MaxSeekerSends, Sends: make([]SeekerSendView, 0, len(sends)),
	}
	for _, s := range sends {
		st.Sends = append(st.Sends, SeekerSendView{
			ID: s.ID, Price: s.Price, ListingPrice: s.ListingPrice, Message: s.Message,
			RecipientCount: s.RecipientCount, PurchasedCount: s.PurchasedCount, SentAt: s.SentAt,
		})
	}
	si := SeekerItem{ID: it.ID, SellerID: it.SellerID, Status: it.Status, Hidden: it.Hidden, Title: it.Title, Price: it.Price}
	st.BlockedReason, st.AvailableAt = seekerBlock(si, sends, u.now())
	if it.Price != nil {
		st.ListingPrice = *it.Price
		lo, hi := seekerPriceRange(*it.Price, sends)
		st.MinPrice = lo
		if hi >= lo {
			st.MaxPrice = hi
		} else if st.BlockedReason == "" {
			st.BlockedReason = BlockedNoRoom
		}
	}
	st.CanSend = st.BlockedReason == ""
	return st
}

// applyRecipients は人数を入れ、3 人未満なら送れないことにする（正確な人数は出さず「少数」）。
func applyRecipients(st *SeekerOfferState, n int) {
	if n > 0 {
		st.RecipientLabel = demand.PeopleLabel(n)
	}
	if n >= MinRecipients {
		st.RecipientCount = &n
	} else if st.BlockedReason == "" {
		st.BlockedReason = BlockedFewSeekers
	}
	st.CanSend = st.BlockedReason == ""
}

// SendSeekerOffer は探している人にオファーを送る（POST /api/items/{itemId}/seeker-offers）。出品者だけ（ほかは 404）。
// 商品が非表示・スタンバイ・売り切れなら 409。24 時間に 1 回・3 回まで・前回より安く・届く人が 3 人以上、を DB のロックの中で確かめる。
func (u *Usecase) SendSeekerOffer(ctx context.Context, uid, itemID string, in SeekerSendInput) (SeekerOfferState, error) {
	me, it, err := u.sellerItem(ctx, uid, itemID)
	if err != nil {
		return SeekerOfferState{}, err
	}
	if in.Price == nil {
		return SeekerOfferState{}, &ValidationError{Fields: map[string]string{"price": "required"}}
	}
	message := ""
	if in.Message != nil {
		message = strings.TrimSpace(*in.Message)
	}
	if utf8.RuneCountInString(message) > MaxMessageLen {
		return SeekerOfferState{}, &ValidationError{Fields: map[string]string{"message": "too_long"}}
	}
	if u.batch == nil {
		return SeekerOfferState{}, errSeekersNotWired
	}
	// 候補は（ロックの外で）先に読む。ロックの中では「有効なオファーを持つ人を除く」だけを同じ接続で行う。
	cands, err := u.candidates(ctx, it.ID)
	if err != nil {
		return SeekerOfferState{}, err
	}

	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		locked, err := u.repo.LockSeekerItem(ctx, it.ID)
		if err != nil {
			return err
		}
		sends, err := u.repo.Sends(ctx, it.ID)
		if err != nil {
			return fmt.Errorf("list sends: %w", err)
		}
		if reason, at := seekerBlock(locked, sends, u.now()); reason != "" {
			return seekerBlockError(reason, at)
		}
		listing := *locked.Price
		lo, hi := seekerPriceRange(listing, sends)
		if hi < lo {
			return errSeekerNoRoom
		}
		switch p := *in.Price; {
		case p >= listing:
			return &ValidationError{Fields: map[string]string{"price": "too_high"}}
		case p < lo:
			return &ValidationError{Fields: map[string]string{"price": "too_low"}}
		case p > hi:
			return &ValidationError{Fields: map[string]string{"price": "not_lower_than_previous"}}
		}
		recipients, err := u.repo.Recipients(ctx, it.ID, cands, MaxRecipients)
		if err != nil {
			return fmt.Errorf("filter recipients: %w", err)
		}
		if len(recipients) < MinRecipients {
			return errFewSeekers
		}
		sendID, _, err := u.repo.InsertSend(ctx, it.ID, me, listing, *in.Price, message, len(recipients))
		if err != nil {
			return fmt.Errorf("insert send: %w", err)
		}
		var fresh, holders []uuid.UUID
		for _, rc := range recipients {
			if rc.Holder {
				holders = append(holders, rc.ID)
			} else {
				fresh = append(fresh, rc.ID)
			}
		}
		if _, err := u.repo.UpdateSeekerOffers(ctx, it.ID, sendID, listing, *in.Price, message, holders); err != nil {
			return fmt.Errorf("update offers: %w", err)
		}
		if _, err := u.repo.InsertSeekerOffers(ctx, it.ID, me, sendID, listing, *in.Price, message, fresh); err != nil {
			return fmt.Errorf("insert offers: %w", err)
		}
		_, err = u.batch.NotifyEach(ctx, notification.TypeSeekerOffer, seekerNotifications(locked.Title, it.ID, sendID, *in.Price, message, recipients))
		return err
	})
	if err != nil {
		return SeekerOfferState{}, err
	}
	// 送ったあとの画面（履歴つき）。人数は読み直さない（送った人は「有効なオファーを持つ人」になり、いま届く人は別の数になる）。
	sends, err := u.repo.Sends(ctx, it.ID)
	if err != nil {
		return SeekerOfferState{}, fmt.Errorf("list sends: %w", err)
	}
	return u.seekerState(it, sends), nil
}

// seekerNotifications は受け取る人ぜんいんぶんの通知（出品者の名前は入れない）。同じ送信で同じ人に同じ通知は 2 回入らない。
func seekerNotifications(title string, itemID, sendID uuid.UUID, price int, message string, buyers []Recipient) []notification.New {
	short := title
	if utf8.RuneCountInString(short) > notifyTitleMax {
		short = string([]rune(short)[:notifyTitleMax]) + "…"
	}
	body := fmt.Sprintf("「%s」を ¥%s で買えます。%d時間以内に、商品の画面から購入してください。先に買った人のものになります。", title, yen(price), ValidHours)
	if message != "" {
		body += "\n出品者からのひとこと：" + message
	}
	out := make([]notification.New, len(buyers))
	for i, b := range buyers {
		out[i] = notification.New{
			UserID:    b.ID,
			Type:      notification.TypeSeekerOffer,
			Title:     seekerTitle(b.Holder, short, price),
			Body:      body,
			LinkPath:  "/items/" + itemID.String(),
			Payload:   map[string]any{"itemId": itemID.String(), "price": price},
			DedupeKey: "seekeroffer:" + sendID.String(),
		}
	}
	return out
}

// seekerTitle は通知の見出し。前の送信のオファーを持っていた人には「さらに値下げ」（出品者の名前は入れない）。
func seekerTitle(holder bool, short string, price int) string {
	if holder {
		return fmt.Sprintf("さらに値下げ：「%s」が ¥%s で買えます（%d時間限定）", short, yen(price), ValidHours)
	}
	return fmt.Sprintf("あなたが探していた「%s」が ¥%s で買えます（%d時間限定）", short, yen(price), ValidHours)
}
