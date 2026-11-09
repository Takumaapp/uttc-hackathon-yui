package pickup

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// 「ピックアップに載せる」（出品者の PR 枠。デモのため無料）：
//   - 載せられるのは自分の出品中の商品だけ。1 回で 30 日。出品者ごとに掲載中は 3 件まで
//   - 売れた・非表示にした商品は、ホームの行に出なくなる（ホームの SQL が出品中だけを読む。掲載の行は残ってよい）
//   - やめるのはいつでも（行を消す）。期限が切れたら、また「載せる」で 30 日

const (
	reasonNotListed    = "not_listed"
	reasonLimitReached = "limit_reached"
)

// owned は商品が本人のものだと確かめる。他人の商品・ない商品は ErrNotFound（他人の商品があることも教えない）。
func (u *Usecase) owned(ctx context.Context, uid, itemID string) (uuid.UUID, uuid.UUID, PromotionTarget, error) {
	seller, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return uuid.Nil, uuid.Nil, PromotionTarget{}, fmt.Errorf("find seller: %w", err)
	}
	if !found {
		return uuid.Nil, uuid.Nil, PromotionTarget{}, ErrNotRegistered
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return uuid.Nil, uuid.Nil, PromotionTarget{}, ErrNotFound
	}
	t, ok, err := u.repo.PromotionTarget(ctx, id)
	if err != nil {
		return uuid.Nil, uuid.Nil, PromotionTarget{}, fmt.Errorf("promotion target: %w", err)
	}
	if !ok || t.SellerID != seller {
		return uuid.Nil, uuid.Nil, PromotionTarget{}, ErrNotFound
	}
	return seller, id, t, nil
}

// Promotion は商品の掲載の状態を返す（GET /api/items/{itemId}/promotion）。
func (u *Usecase) Promotion(ctx context.Context, uid, itemID string) (PromotionStatus, error) {
	seller, id, t, err := u.owned(ctx, uid, itemID)
	if err != nil {
		return PromotionStatus{}, err
	}
	return u.status(ctx, seller, id, t)
}

// StartPromotion は掲載を始める（PUT /api/items/{itemId}/promotion）。すでに掲載中なら何もせず今の状態を返す。
func (u *Usecase) StartPromotion(ctx context.Context, uid, itemID string) (PromotionStatus, error) {
	seller, id, t, err := u.owned(ctx, uid, itemID)
	if err != nil {
		return PromotionStatus{}, err
	}
	if t.Status != "listed" || t.Hidden {
		return PromotionStatus{}, ErrNotListed
	}
	cur, found, err := u.repo.Promotion(ctx, id)
	if err != nil {
		return PromotionStatus{}, fmt.Errorf("get promotion: %w", err)
	}
	if !found || !cur.EndsAt.After(u.now()) {
		_, ok, err := u.repo.StartPromotion(ctx, id, seller, PromotionDays, MaxActivePromotions)
		if err != nil {
			return PromotionStatus{}, fmt.Errorf("start promotion: %w", err)
		}
		if !ok {
			return PromotionStatus{}, ErrLimitReached
		}
	}
	return u.status(ctx, seller, id, t)
}

// StopPromotion は掲載をやめる（DELETE /api/items/{itemId}/promotion）。掲載していなくてもエラーにしない。
func (u *Usecase) StopPromotion(ctx context.Context, uid, itemID string) (PromotionStatus, error) {
	seller, id, t, err := u.owned(ctx, uid, itemID)
	if err != nil {
		return PromotionStatus{}, err
	}
	if err := u.repo.StopPromotion(ctx, id, seller); err != nil {
		return PromotionStatus{}, fmt.Errorf("stop promotion: %w", err)
	}
	return u.status(ctx, seller, id, t)
}

func (u *Usecase) status(ctx context.Context, seller, id uuid.UUID, t PromotionTarget) (PromotionStatus, error) {
	count, err := u.repo.CountActivePromotions(ctx, seller)
	if err != nil {
		return PromotionStatus{}, fmt.Errorf("count promotions: %w", err)
	}
	p, found, err := u.repo.Promotion(ctx, id)
	if err != nil {
		return PromotionStatus{}, fmt.Errorf("get promotion: %w", err)
	}
	return buildStatus(u.now(), t, p, found, count), nil
}

// buildStatus は掲載の状態を画面に出す形にする（DB には触らない）。
func buildStatus(now time.Time, t PromotionTarget, p Promotion, found bool, activeCount int) PromotionStatus {
	st := PromotionStatus{ActiveCount: activeCount, Limit: MaxActivePromotions, DurationDays: PromotionDays}
	listed := t.Status == "listed" && !t.Hidden
	if found && listed && p.EndsAt.After(now) {
		days := int(p.EndsAt.Sub(now) / (24 * time.Hour)) // 切り捨て（30 日の掲載の直後は 29 日と 23 時間 → 29）
		started, ends := p.StartedAt.UTC(), p.EndsAt.UTC()
		st.Active, st.StartedAt, st.EndsAt, st.DaysLeft = true, &started, &ends, &days
		return st
	}
	switch {
	case !listed:
		r := reasonNotListed
		st.Reason = &r
	case activeCount >= MaxActivePromotions:
		r := reasonLimitReached
		st.Reason = &r
	default:
		st.CanStart = true
	}
	return st
}
