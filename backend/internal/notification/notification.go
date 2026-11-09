// Package notification は通知（notifications テーブル）の持ち主。
// 他のモジュールからは Writer で「通知を 1 件入れる」「同じ画面への通知をまとめて既読にする」ことができ、
// 本人には一覧・未読数・既読の API（handler.go。api-design.md 4.8）を出す。
package notification

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification/notificationdb"
	"github.com/uttc-hackathon/backend/internal/platform/database"
)

// 通知の種類（db-design.md 1.11。DB の CHECK 制約と同じ）。
const (
	TypeTransaction = "transaction" // 取引の進み
	TypeReview      = "review"      // 評価が届いた
	TypeDMMessage   = "dm_message"  // DM が届いた
	TypePriceDrop   = "price_drop"  // いいね・保存した商品が値下げされた（008）
	// TypeDMEscalation は DM で買い手が「出品者本人にも聞く」を押した（AI の自動回答のあと。008）
	TypeDMEscalation = "dm_escalation"
	// TypeItemComment は出品者へ：自分の商品に公開の質問・コメントが届いた（010）
	TypeItemComment = "item_comment"
	// TypeCommentReply は質問した人へ：出品者が質問に返信した（010）
	TypeCommentReply = "comment_reply"
	// TypeWantedOwner は「前に買った服に似た物を探している人がいます」（だれかが探してますを投稿したとき。012）
	TypeWantedOwner = "wanted_owner"
	// TypeWantedMatch は探してますを書いた人へ：探していた条件の服が出品された（012）
	TypeWantedMatch = "wanted_match"
	// TypeSellTiming は売りどきアラート：前に買った服を探している人が増えた（012）
	TypeSellTiming = "sell_timing"
	// TypeOfferReceived は出品者へ：値下げ交渉が届いた（買い手の名前は入れない。016）
	TypeOfferReceived = "offer_received"
	// TypeOfferAnswered は買い手へ：値下げ交渉に返事が来た（承認・お断り。016）
	TypeOfferAnswered = "offer_answered"
	// TypeReceiveReminder は買い手へ：出品者から「受け取り評価をお願いします」が届いた（017）
	TypeReceiveReminder = "receive_reminder"
	// TypeSeekerOffer は探している人へ：出品者から値下げのオファーが届いた（出品者の名前は入れない。018）
	TypeSeekerOffer = "seeker_offer"
	// TypeClosetWatch は見張りの売りどき：撮っておいた服を探す人が増えた（020）
	TypeClosetWatch = "closet_watch"
	// TypePriceHint は出品者へ：探している人はいるのに売れていない。値下げの提案（020）
	TypePriceHint = "price_hint"
)

// New は入れる通知 1 件。
type New struct {
	UserID   uuid.UUID      // 受け取る人
	Type     string         // TypeTransaction など
	Title    string         // 見出し（100 文字まで）
	Body     string         // 本文（500 文字まで）
	LinkPath string         // 押したときに開く画面（例：/transactions/{id}）。空なら null
	Payload  map[string]any // 画面で使う追加データ。nil なら {}
	// DedupeKey が同じ通知は 2 回入らない（同じ人・同じ種類の中で）。空なら重複を気にしない
	DedupeKey string
}

// Writer は通知を DB に入れる。
type Writer struct {
	q *notificationdb.Queries
}

func NewWriter(db notificationdb.DBTX) *Writer {
	return &Writer{q: notificationdb.New(db)}
}

// Notify は通知を 1 件入れる。context に DB トランザクションが入っていれば（database.InTx の中なら）その中で入れる。
// こうすると、取引の更新が取り消されたときに通知も一緒に取り消される。
func (w *Writer) Notify(ctx context.Context, n New) error {
	payload := n.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}
	q := w.q
	if tx, ok := database.TxFromContext(ctx); ok {
		q = q.WithTx(tx)
	}
	return q.CreateNotification(ctx, notificationdb.CreateNotificationParams{
		UserID:    n.UserID,
		Type:      n.Type,
		Title:     n.Title,
		Body:      n.Body,
		LinkPath:  emptyToNil(n.LinkPath),
		Payload:   b,
		DedupeKey: emptyToNil(n.DedupeKey),
	})
}

// Batch は、同じ内容の通知をたくさんの人にまとめて入れるときの中身（値下げの通知など）。
// 見出し（Title）だけは人ごとに変えられる。
type Batch struct {
	Type       string
	Recipients []Recipient
	Body       string
	LinkPath   string
	Payload    map[string]any
	DedupeKey  string // 同じ人・同じ種類・同じ DedupeKey の通知がすでにあれば、その人には入れない
}

// Recipient は Batch の受け取る人 1 人。
type Recipient struct {
	UserID uuid.UUID
	Title  string
}

// NotifyMany は Batch を 1 回の SQL でまとめて入れ、実際に入った件数を返す（重複で入らなかった人は数えない）。
// DB トランザクションの扱いは Notify と同じ。
func (w *Writer) NotifyMany(ctx context.Context, b Batch) (int, error) {
	if len(b.Recipients) == 0 {
		return 0, nil
	}
	payload := b.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("marshal payload: %w", err)
	}
	ids := make([]uuid.UUID, len(b.Recipients))
	titles := make([]string, len(b.Recipients))
	for i, r := range b.Recipients {
		ids[i], titles[i] = r.UserID, r.Title
	}
	q := w.q
	if tx, ok := database.TxFromContext(ctx); ok {
		q = q.WithTx(tx)
	}
	n, err := q.CreateNotificationsBatch(ctx, notificationdb.CreateNotificationsBatchParams{
		Type:      b.Type,
		Body:      b.Body,
		LinkPath:  emptyToNil(b.LinkPath),
		Payload:   raw,
		DedupeKey: emptyToNil(b.DedupeKey),
		UserIds:   ids,
		Titles:    titles,
	})
	return int(n), err
}

// NotifyEach は、中身（見出し・本文・開く画面・追加データ・DedupeKey）が人ごとに違う通知を、1 回の SQL でまとめて入れる
// （探してます・売りどきアラート）。種類 typ はすべて同じ（ns の Type は見ない）。
// 実際に入った件数を返す（同じ人・同じ種類・同じ DedupeKey がすでにあれば入らない）。DB トランザクションの扱いは Notify と同じ。
func (w *Writer) NotifyEach(ctx context.Context, typ string, ns []New) (int, error) {
	if len(ns) == 0 {
		return 0, nil
	}
	arg := notificationdb.CreateNotificationsEachParams{Type: typ}
	for _, n := range ns {
		payload := n.Payload
		if payload == nil {
			payload = map[string]any{}
		}
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, fmt.Errorf("marshal payload: %w", err)
		}
		arg.UserIds = append(arg.UserIds, n.UserID)
		arg.Titles = append(arg.Titles, n.Title)
		arg.Bodies = append(arg.Bodies, n.Body)
		arg.LinkPaths = append(arg.LinkPaths, n.LinkPath)
		arg.Payloads = append(arg.Payloads, string(b))
		arg.DedupeKeys = append(arg.DedupeKeys, n.DedupeKey)
	}
	q := w.q
	if tx, ok := database.TxFromContext(ctx); ok {
		q = q.WithTx(tx)
	}
	n, err := q.CreateNotificationsEach(ctx, arg)
	return int(n), err
}

// MarkReadByLink は userID の、種類が typ で linkPath が同じ未読の通知をすべて既読にする
// （例：DM のスレッドを開いたら、そのスレッドの DM 通知を既読にする）。DB トランザクションの扱いは Notify と同じ。
func (w *Writer) MarkReadByLink(ctx context.Context, userID uuid.UUID, typ, linkPath string) error {
	q := w.q
	if tx, ok := database.TxFromContext(ctx); ok {
		q = q.WithTx(tx)
	}
	return q.MarkReadByLink(ctx, notificationdb.MarkReadByLinkParams{UserID: userID, Type: typ, LinkPath: &linkPath})
}

func emptyToNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
