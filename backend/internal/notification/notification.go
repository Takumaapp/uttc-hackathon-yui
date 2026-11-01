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
