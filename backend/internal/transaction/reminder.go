package transaction

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
	"github.com/uttc-hackathon/backend/internal/shipping"
)

// 受け取り評価の催促のルール（requirements.md「受け取り評価の催促の決定事項」。決めたのはオーナー）。
const (
	maxReminders     = 3              // 1 つの取引で合計 3 回まで
	reminderCooldown = 24 * time.Hour // 前回から 24 時間あける
	fallbackArrival  = 48 * time.Hour // 到着の目安が出せないとき、発送から 2 日後を到着とみなす
)

// 催促が押せない理由（Reminder.BlockedReason）。
const (
	BlockedNotArrived = "not_arrived" // まだ到着の予定日（目安の最大）になっていない
	BlockedCooldown   = "cooldown"    // 前回から 24 時間たっていない
	BlockedLimit      = "limit"       // 3 回送り終えた
)

// Reminder は受け取り評価の催促（api-design.md 4.9）。出品者には押せるか・押せない理由・いつから押せるか、
// 買い手には「催促が届いているか」（Pending）を返す。発送済みで未受取のとき以外は、Pending も CanSend も false。
type Reminder struct {
	Count         int        `json:"count"`
	Max           int        `json:"max"`
	LastSentAt    *time.Time `json:"lastSentAt"`
	Pending       bool       `json:"pending"`       // 買い手向け：催促が届いていて、まだ受け取り評価をしていない
	CanSend       bool       `json:"canSend"`       // 出品者向け：いま押せる
	BlockedReason string     `json:"blockedReason"` // 出品者向け：押せないときだけ。not_arrived / cooldown / limit
	AvailableAt   *time.Time `json:"availableAt"`   // 出品者向け：次に押せる時刻（limit のときは nil）
}

// ReminderAttempt は repository の条件つき UPDATE に渡す値（時刻は usecase が決める。テストで固定できる）。
type ReminderAttempt struct {
	Now        time.Time
	EligibleAt time.Time
}

// reminderEligibleAt は催促ボタンが押せるようになる時刻。到着の目安の最大の日（発送 + MaxDays）。
// 目安が出せなければ、発送の 2 日後。
func reminderEligibleAt(rec Record) time.Time {
	shipped := *rec.Transaction.ShippedAt
	eta := shipping.EstimateDays(rec.SellerPrefecture, rec.BuyerPrefecture)
	if eta.MaxDays > 0 {
		_, latest := eta.Window(shipped)
		return latest
	}
	return shipped.Add(fallbackArrival)
}

// reminderBlock は、いま催促を送れない理由と、次に押せる時刻を返す（送れるなら "", nil）。
// 取引が「発送済み」であることは呼ぶ側が確かめる。
func reminderBlock(rec Record, now time.Time) (string, *time.Time) {
	if rec.ReminderCount >= maxReminders {
		return BlockedLimit, nil
	}
	at := reminderEligibleAt(rec)
	reason := BlockedNotArrived
	if rec.LastReminderAt != nil {
		if next := rec.LastReminderAt.Add(reminderCooldown); next.After(at) {
			at, reason = next, BlockedCooldown
		}
	}
	if now.Before(at) {
		return reason, &at
	}
	return "", nil
}

// reminderView は取引の Reminder（見ている人の立場で変わる）。
func reminderView(rec Record, role string, now time.Time) Reminder {
	rm := Reminder{Count: rec.ReminderCount, Max: maxReminders, LastSentAt: rec.LastReminderAt}
	if rec.Transaction.Status != StatusShipped || rec.Transaction.ShippedAt == nil {
		return rm
	}
	switch role {
	case RoleBuyer:
		rm.Pending = rec.ReminderCount > 0
	case RoleSeller:
		rm.BlockedReason, rm.AvailableAt = reminderBlock(rec, now)
		rm.CanSend = rm.BlockedReason == ""
	}
	return rm
}

// blockedError は理由を、画面に出すエラーに変える。
func blockedError(reason string, at *time.Time) error {
	fields := map[string]string{}
	if at != nil {
		fields["availableAt"] = at.UTC().Format(time.RFC3339)
	}
	switch reason {
	case BlockedLimit:
		return &ConflictError{Code: "REMINDER_LIMIT_REACHED", Message: "お願いは 3 回までです", Fields: fields}
	case BlockedCooldown:
		return &ConflictError{Code: "REMINDER_COOLDOWN", Message: "前回のお願いから 24 時間はあけてください", Status: 429, Fields: fields}
	default:
		return &ConflictError{Code: "REMINDER_TOO_EARLY", Message: "到着の予定日をすぎてから押せます", Fields: fields}
	}
}

// RemindReceive は「受け取り評価をお願いする」（出品者。POST /api/transactions/{txId}/remind-receive）。買い手に通知する。
//
// 連打・同時のリクエストでも 1 回しか通らないのは、repository.RemindReceive が条件つきの UPDATE 1 本だから
// （行がロックされ、待たされた側は最新の回数・時刻で条件を見直して 0 行になる）。通知は同じ DB トランザクションで入れる。
// Cloud Run は応答のあと CPU を絞るので、すべてこのリクエストの中で終わらせる。
func (u *Usecase) RemindReceive(ctx context.Context, uid, txID string) (Transaction, error) {
	me, rec, err := u.load(ctx, uid, txID)
	if err != nil {
		return Transaction{}, err
	}
	t := rec.Transaction
	if roleOf(t, me) != RoleSeller {
		return Transaction{}, ErrForbidden
	}
	if t.Status != StatusShipped || t.ShippedAt == nil {
		return Transaction{}, errInvalidState
	}
	now := u.now()
	if reason, at := reminderBlock(rec, now); reason != "" {
		return Transaction{}, blockedError(reason, at)
	}
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		n, ok, err := u.repo.RemindReceive(ctx, t.ID, ReminderAttempt{Now: now, EligibleAt: reminderEligibleAt(rec)})
		if err != nil {
			return fmt.Errorf("remind receive: %w", err)
		}
		if !ok {
			return errReminderRaced
		}
		return u.notify.Notify(ctx, notification.New{
			UserID:    t.Buyer.ID,
			Type:      notification.TypeReceiveReminder,
			Title:     "受け取り評価のお願いが届いています",
			Body:      fmt.Sprintf("「%s」は届きましたか？届いていたら「受け取り評価」をお願いします。", t.Item.Title),
			LinkPath:  linkPath(t.ID),
			Payload:   map[string]any{"count": n},
			DedupeKey: fmt.Sprintf("tx:%s:receive_reminder:%d", t.ID, n),
		})
	})
	if errors.Is(err, errReminderRaced) {
		// 同時にほかのリクエストが先に通った（または取引が進んだ）。最新の状態で理由を返す。
		return Transaction{}, u.reminderRaceError(ctx, t.ID, now)
	}
	if err != nil {
		return Transaction{}, err
	}
	return u.reload(ctx, t.ID, me)
}

var errReminderRaced = &ConflictError{Code: "INVALID_TRANSACTION_STATE", Message: errInvalidState.Message}

func (u *Usecase) reminderRaceError(ctx context.Context, id uuid.UUID, now time.Time) error {
	rec, err := u.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if rec.Transaction.Status != StatusShipped {
		return errInvalidState
	}
	if reason, at := reminderBlock(rec, now); reason != "" {
		return blockedError(reason, at)
	}
	return errInvalidState
}
