package dm

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
)

// Repository は usecase が DB に頼むこと（dm_threads・dm_messages）。テストでは偽物に差し替える。
type Repository interface {
	// InTx は fn を 1 つの DB トランザクションの中で動かす（fn に渡す context にトランザクションが入る）。
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// ItemAccess は商品の出品者と「viewerID が見てよいか」を返す。商品がなければ ErrNotFound。
	ItemAccess(ctx context.Context, itemID, viewerID uuid.UUID) (ItemAccess, error)
	// FindThread はこの商品・この買い手のスレッドを探す。
	FindThread(ctx context.Context, itemID, buyerID uuid.UUID) (id uuid.UUID, found bool, err error)
	// CreateThread はスレッドを作る。同時に作られてすでにあれば、それを created=false で返す。
	CreateThread(ctx context.Context, itemID, buyerID, sellerID uuid.UUID) (id uuid.UUID, created bool, err error)
	// GetThread はスレッド 1 件を viewerID から見た形で返す（当事者かどうかは見ない）。なければ ErrNotFound。
	GetThread(ctx context.Context, id, viewerID uuid.UUID) (Record, error)
	// ListThreads は自分が当事者のスレッドを、最後のメッセージの新しい順に最大 p.Limit 件返す。
	ListThreads(ctx context.Context, p ListParams) ([]Record, error)
	// CreateMessage はメッセージを入れ、スレッドの最後のメッセージの時刻と、送った人の既読の時刻を進める。
	CreateMessage(ctx context.Context, threadID, senderID uuid.UUID, body string) (Message, error)
	// ListMessages は mq.After があればそれより新しいものを古い順に、なければ（mq.Before より古いものを）新しい順に、
	// 最大 mq.Limit 件返す。目印のメッセージがそのスレッドになければ ErrCursorNotFound。
	ListMessages(ctx context.Context, threadID uuid.UUID, mq MessageQuery) ([]Message, error)
	// MarkRead は readerID の側の「最後に読んだ時刻」を今にする。
	MarkRead(ctx context.Context, threadID, readerID uuid.UUID) error
}

// UserDirectory は「Firebase の uid → users.id」（user の usecase が満たす。item・transaction と同じ）。
type UserDirectory interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (id uuid.UUID, found bool, err error)
}

// Notifier は通知を入れる・既読にするもの（notification.Writer）。
type Notifier interface {
	Notify(ctx context.Context, n notification.New) error
	MarkReadByLink(ctx context.Context, userID uuid.UUID, typ, linkPath string) error
}

// URLs は保存場所 → 画面に出す URL（platform/storage の Storage が満たす）。
type URLs interface {
	PublicURL(key string) string
}

const (
	lastMessagePreviewLength = 60 // 一覧に出す最後のメッセージの長さ
	notifyPreviewLength      = 80 // 通知の本文に入れるメッセージの長さ
	notifyItemTitleLength    = 40 // 通知の本文に入れる商品名の長さ
)

type Usecase struct {
	repo   Repository
	users  UserDirectory
	notify Notifier
	urls   URLs
	// auto は AI の自動回答（UseAutoAnswer で渡す。nil なら使わない）
	auto AutoAnswerer
	// runAsync は自動回答を応答のあとに回すためのもの（テストではその場で実行する）
	runAsync func(func())
}

func NewUsecase(repo Repository, users UserDirectory, notify Notifier, urls URLs) *Usecase {
	return &Usecase{repo: repo, users: users, notify: notify, urls: urls, runAsync: func(f func()) { go f() }}
}

// Start は商品について DM を始める（POST /api/items/{itemId}/dm-threads）。呼んだ人が必ず買い手になる。
// すでにこの商品・この人のスレッドがあれば、新しく作らずに firstMessage をそこに足して返す（created=false → 200）。
// チェックの順番：商品があるか（404）→ 出品者本人か（403）→ 見てよい商品か（404。スレッドがすでにあれば見ない）→ 本文（400）。
func (u *Usecase) Start(ctx context.Context, uid, itemID string, in StartInput) (Thread, Message, bool, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return Thread{}, Message{}, false, err
	}
	iid, err := uuid.Parse(itemID)
	if err != nil {
		return Thread{}, Message{}, false, ErrNotFound
	}
	access, err := u.repo.ItemAccess(ctx, iid, me)
	if err != nil {
		return Thread{}, Message{}, false, err
	}
	if access.SellerID == me {
		return Thread{}, Message{}, false, ErrSellerCannotStart
	}
	existingID, exists, err := u.repo.FindThread(ctx, iid, me)
	if err != nil {
		return Thread{}, Message{}, false, err
	}
	// 一度始めたスレッドは、商品が売れた・非表示になったあとも続けられる。新しく始めるのは見てよい商品だけ
	if !exists && !access.Visible {
		return Thread{}, Message{}, false, ErrNotFound
	}
	body, err := validateBody(in.FirstMessage, "firstMessage")
	if err != nil {
		return Thread{}, Message{}, false, err
	}

	var (
		threadID = existingID
		created  bool
		msg      Message
	)
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		if !exists {
			if threadID, created, err = u.repo.CreateThread(ctx, iid, me, access.SellerID); err != nil {
				return fmt.Errorf("create thread: %w", err)
			}
		}
		rec, err := u.repo.GetThread(ctx, threadID, me)
		if err != nil {
			return err
		}
		msg, err = u.send(ctx, rec, me, body)
		return err
	})
	if err != nil {
		return Thread{}, Message{}, false, err
	}
	rec, err := u.repo.GetThread(ctx, threadID, me)
	if err == nil {
		u.afterBuyerMessage(rec, me, msg) // Start するのはいつも買い手
	}
	if err != nil {
		return Thread{}, Message{}, false, err
	}
	return u.view(rec, me), msg, created, nil
}

// Get はスレッド 1 件（GET /api/dm-threads/{threadId}。追加。チャット画面の上の商品カード・相手の名前用）。
func (u *Usecase) Get(ctx context.Context, uid, threadID string) (Thread, error) {
	me, rec, err := u.load(ctx, uid, threadID)
	if err != nil {
		return Thread{}, err
	}
	return u.view(rec, me), nil
}

// List は自分のスレッド（GET /api/users/me/dm-threads）。買い手・出品者の両方の立場のものが入る。
func (u *Usecase) List(ctx context.Context, uid string, p ListParams) (ListResult, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return ListResult{}, err
	}
	p.UserID = me
	limit := p.Limit
	p.Limit = limit + 1 // 1 件多く読んで「続きがあるか」を知る
	recs, err := u.repo.ListThreads(ctx, p)
	if err != nil {
		return ListResult{}, err
	}
	res := ListResult{Items: make([]Thread, 0, len(recs))}
	if len(recs) > limit {
		recs = recs[:limit]
		last := recs[len(recs)-1]
		c := EncodeCursor(Cursor{LastMessageAt: last.LastMessageAt, ID: last.ID})
		res.NextCursor = &c
	}
	for _, r := range recs {
		res.Items = append(res.Items, u.view(r, me))
	}
	return res, nil
}

// Messages はスレッドのメッセージ（GET /api/dm-threads/{threadId}/messages）。いつも古い順で返す。
func (u *Usecase) Messages(ctx context.Context, uid, threadID string, mq MessageQuery) (MessagePage, error) {
	_, rec, err := u.load(ctx, uid, threadID)
	if err != nil {
		return MessagePage{}, err
	}
	limit := mq.Limit
	mq.Limit = limit + 1
	msgs, err := u.repo.ListMessages(ctx, rec.ID, mq)
	if errors.Is(err, ErrCursorNotFound) {
		field := "before"
		if mq.After != nil {
			field = "after"
		}
		return MessagePage{}, &ValidationError{Fields: map[string]string{field: "invalid"}}
	}
	if err != nil {
		return MessagePage{}, err
	}
	more := len(msgs) > limit
	if more {
		msgs = msgs[:limit]
	}
	page := MessagePage{Items: msgs}
	if mq.After == nil {
		// 新しい順で読んだので、画面に出す古い順に並べ直す。続きの目印は「いちばん古いもの」
		slices.Reverse(page.Items)
		if more {
			s := page.Items[0].ID.String()
			page.NextCursor = &s
		}
	} else if more {
		s := page.Items[len(page.Items)-1].ID.String()
		page.NextCursor = &s
	}
	if page.Items == nil {
		page.Items = []Message{} // JSON では null ではなく [] にする
	}
	return page, nil
}

// Send はメッセージを送る（POST /api/dm-threads/{threadId}/messages）。相手に通知する。
func (u *Usecase) Send(ctx context.Context, uid, threadID string, in SendInput) (Message, error) {
	me, rec, err := u.load(ctx, uid, threadID)
	if err != nil {
		return Message{}, err
	}
	body, err := validateBody(in.Body, "body")
	if err != nil {
		return Message{}, err
	}
	var msg Message
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		msg, err = u.send(ctx, rec, me, body)
		return err
	})
	if err == nil {
		u.afterBuyerMessage(rec, me, msg)
	}
	return msg, err
}

// MarkRead は既読にする（POST /api/dm-threads/{threadId}/read）。このスレッドの DM 通知も既読にする。
func (u *Usecase) MarkRead(ctx context.Context, uid, threadID string) error {
	me, rec, err := u.load(ctx, uid, threadID)
	if err != nil {
		return err
	}
	return u.repo.InTx(ctx, func(ctx context.Context) error {
		if err := u.repo.MarkRead(ctx, rec.ID, me); err != nil {
			return fmt.Errorf("mark read: %w", err)
		}
		if err := u.notify.MarkReadByLink(ctx, me, notification.TypeDMMessage, LinkPath(rec.ID)); err != nil {
			return err
		}
		return u.notify.MarkReadByLink(ctx, me, notification.TypeDMEscalation, LinkPath(rec.ID))
	})
}

// send はメッセージを入れて、相手に通知する（InTx の中で呼ぶ）。
//
// 通知はスレッドごとに「相手がまだ読んでいない間は 1 件だけ」：dedupe_key に相手の最後に読んだ時刻を入れるので、
// 相手が読む（POST .../read。メッセージを送ったときも読んだことになる）までは同じキーになり、2 件目以降は入らない。
// 続けて 20 件送っても通知は 1 件。相手が読んだあとの次のメッセージで、また 1 件入る。
func (u *Usecase) send(ctx context.Context, rec Record, me uuid.UUID, body string) (Message, error) {
	msg, err := u.repo.CreateMessage(ctx, rec.ID, me, body)
	if err != nil {
		return Message{}, fmt.Errorf("create message: %w", err)
	}
	recipient, recipientReadAt := rec.Seller.ID, rec.SellerLastReadAt
	if me == rec.Seller.ID {
		recipient, recipientReadAt = rec.Buyer.ID, rec.BuyerLastReadAt
	}
	readKey := "never"
	if recipientReadAt != nil {
		readKey = recipientReadAt.UTC().Format(time.RFC3339Nano)
	}
	err = u.notify.Notify(ctx, notification.New{
		UserID:    recipient,
		Type:      notification.TypeDMMessage,
		Title:     "メッセージが届きました",
		Body:      fmt.Sprintf("「%s」について：%s", truncate(rec.Item.Title, notifyItemTitleLength), truncate(body, notifyPreviewLength)),
		LinkPath:  LinkPath(rec.ID),
		Payload:   map[string]any{"threadId": rec.ID.String(), "itemId": rec.Item.ID.String()},
		DedupeKey: "dm:" + rec.ID.String() + ":" + readKey,
	})
	if err != nil {
		return Message{}, fmt.Errorf("notify: %w", err)
	}
	return msg, nil
}

// validateBody は本文を確かめる。前後の空白を取り、空・1000 文字超は 400。
func validateBody(s *string, field string) (string, error) {
	if s == nil {
		return "", &ValidationError{Fields: map[string]string{field: "required"}}
	}
	body := strings.TrimSpace(*s)
	switch {
	case body == "":
		return "", &ValidationError{Fields: map[string]string{field: "required"}}
	case utf8.RuneCountInString(body) > maxBodyLength:
		return "", &ValidationError{Fields: map[string]string{field: "too_long"}}
	}
	return body, nil
}

// load はログイン中の人とスレッドを読む。当事者でなければ ErrNotFound（存在を見せない）。
func (u *Usecase) load(ctx context.Context, uid, threadID string) (uuid.UUID, Record, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return uuid.Nil, Record{}, err
	}
	id, err := uuid.Parse(threadID)
	if err != nil {
		return uuid.Nil, Record{}, ErrNotFound
	}
	rec, err := u.repo.GetThread(ctx, id, me)
	if err != nil {
		return uuid.Nil, Record{}, err
	}
	if roleOf(rec, me) == "" {
		return uuid.Nil, Record{}, ErrNotFound
	}
	return me, rec, nil
}

// view はスレッドを「me から見た形」にする（立場・相手・サムネイルの URL・最後のメッセージ）。
func (u *Usecase) view(rec Record, me uuid.UUID) Thread {
	t := Thread{
		ID: rec.ID, Item: rec.Item, MyRole: roleOf(rec, me),
		LastMessageAt: rec.LastMessageAt, UnreadCount: rec.UnreadCount,
	}
	t.Partner = rec.Seller
	if t.MyRole == RoleSeller {
		t.Partner = rec.Buyer
	}
	if rec.ThumbnailPath != "" {
		s := u.urls.PublicURL(rec.ThumbnailPath)
		t.Item.ThumbnailURL = &s
	}
	if rec.LastMessageBody != "" {
		t.LastMessage = &LastMessage{Body: truncate(rec.LastMessageBody, lastMessagePreviewLength), Mine: rec.LastMessageMine}
	}
	return t
}

// roleOf は me がこのスレッドの買い手か出品者か（どちらでもなければ ""）。
func roleOf(rec Record, me uuid.UUID) string {
	switch me {
	case rec.Buyer.ID:
		return RoleBuyer
	case rec.Seller.ID:
		return RoleSeller
	default:
		return ""
	}
}

// LinkPath は通知を押したときに開く画面（画面の URL と同じ）。
func LinkPath(threadID uuid.UUID) string { return "/dm/" + threadID.String() }

// truncate は s を n 文字までにする（長ければ最後に「…」）。改行は空白にする。
func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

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
