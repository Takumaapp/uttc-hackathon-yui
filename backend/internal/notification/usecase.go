package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// maxReadIDs は POST /api/notifications/read で 1 回に渡せる ID の数。
const maxReadIDs = 100

// UserDirectory は Firebase の UID → ユーザー ID（user モジュールが満たす）。
type UserDirectory interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (id uuid.UUID, found bool, err error)
}

// Usecase は通知の一覧・未読数・既読（api-design.md 4.8）。どれも自分の通知だけを扱う。
type Usecase struct {
	repo  Repository
	users UserDirectory
}

func NewUsecase(repo Repository, users UserDirectory) *Usecase {
	return &Usecase{repo: repo, users: users}
}

// List は自分の通知（GET /api/notifications）。新しい順。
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
	res := ListResult{Items: make([]Notification, 0, len(recs))}
	if len(recs) > limit {
		recs = recs[:limit]
		last := recs[len(recs)-1]
		c := EncodeCursor(Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
		res.NextCursor = &c
	}
	for _, r := range recs {
		res.Items = append(res.Items, view(r))
	}
	return res, nil
}

// UnreadCount は自分の未読の数（GET /api/notifications/unread-count）。
func (u *Usecase) UnreadCount(ctx context.Context, uid string) (int, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return 0, err
	}
	return u.repo.CountUnread(ctx, me)
}

// MarkRead は既読にする（POST /api/notifications/read）。all なら自分の未読すべて、ids ならそのうち自分のものだけ。
// ほかの人の通知・ない ID は黙って飛ばす（あるかどうかを教えない）。返り値は既読にしたあとの未読の数。
func (u *Usecase) MarkRead(ctx context.Context, uid string, in ReadInput) (int, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return 0, err
	}
	ids, err := validateRead(in)
	if err != nil {
		return 0, err
	}
	if in.All {
		err = u.repo.MarkAllRead(ctx, me)
	} else {
		err = u.repo.MarkRead(ctx, me, ids)
	}
	if err != nil {
		return 0, fmt.Errorf("mark read: %w", err)
	}
	return u.repo.CountUnread(ctx, me)
}

// validateRead は ids と all のどちらか 1 つだけが来ているかを確かめる。
func validateRead(in ReadInput) ([]uuid.UUID, error) {
	switch {
	case in.All && len(in.IDs) > 0:
		return nil, &ValidationError{Fields: map[string]string{"ids": "not_allowed_with_all"}}
	case in.All:
		return nil, nil
	case len(in.IDs) == 0:
		return nil, &ValidationError{Fields: map[string]string{"ids": "required"}}
	case len(in.IDs) > maxReadIDs:
		return nil, &ValidationError{Fields: map[string]string{"ids": "too_many"}}
	}
	ids := make([]uuid.UUID, 0, len(in.IDs))
	for _, s := range in.IDs {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, &ValidationError{Fields: map[string]string{"ids": "invalid"}}
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// view は DB の 1 件を画面に返す形にする。
func view(r Record) Notification {
	n := Notification{
		ID: r.ID, Type: r.Type, Title: r.Title, Body: r.Body, LinkPath: r.LinkPath,
		Payload: json.RawMessage(r.Payload), ActorName: r.ActorName, Read: r.ReadAt != nil, CreatedAt: r.CreatedAt,
	}
	if len(n.Payload) == 0 {
		n.Payload = json.RawMessage(`{}`)
	}
	if r.ItemID != "" {
		n.Item = &ItemRef{ID: r.ItemID, Title: r.ItemTitle}
	}
	if (r.Type == TypeTransaction || r.Type == TypeReview) && r.DedupeKey != nil {
		n.Event = txEvent(*r.DedupeKey)
	}
	return n
}

// txEvent は取引の通知の dedupe_key（tx:{id}:purchased など）から段階を取り出す。知らない形なら ""。
func txEvent(key string) string {
	i := strings.LastIndex(key, ":")
	if !strings.HasPrefix(key, "tx:") || i < 0 {
		return ""
	}
	switch ev := key[i+1:]; ev {
	case "purchased", "shipped", "tracking", "received", "completed":
		return ev
	}
	return ""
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
