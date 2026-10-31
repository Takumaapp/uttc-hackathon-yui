package comment

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// fakeRepository はメモリの上の item_comments の偽物。
type fakeRepository struct {
	items    map[uuid.UUID]ItemRecord
	comments []Record
	names    map[uuid.UUID]string
	reports  map[[2]uuid.UUID]*string
	likes    map[[2]uuid.UUID]bool
	recent   int // CountRecentByAuthor が返す数
	clock    time.Time
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{items: map[uuid.UUID]ItemRecord{}, names: map[uuid.UUID]string{}, reports: map[[2]uuid.UUID]*string{}, likes: map[[2]uuid.UUID]bool{},
		clock: time.Date(2026, 10, 31, 3, 0, 0, 0, time.UTC)}
}

func (f *fakeRepository) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	saved := slices.Clone(f.comments)
	if err := fn(ctx); err != nil {
		f.comments = saved // 取り消し
		return err
	}
	return nil
}

func (f *fakeRepository) Item(_ context.Context, id uuid.UUID) (ItemRecord, error) {
	it, ok := f.items[id]
	if !ok {
		return ItemRecord{}, ErrNotFound
	}
	return it, nil
}

func (f *fakeRepository) CountRecentByAuthor(context.Context, uuid.UUID, time.Time) (int, error) {
	return f.recent, nil
}

func (f *fakeRepository) Create(_ context.Context, n NewRecord) (Record, error) {
	f.clock = f.clock.Add(time.Second)
	r := Record{ID: uuid.New(), ItemID: n.ItemID, ParentID: n.ParentID, AuthorKind: n.AuthorKind, AuthorID: n.AuthorID,
		Body: n.Body, CreatedAt: f.clock}
	if n.AuthorID != nil {
		r.AuthorName = f.names[*n.AuthorID]
	}
	f.comments = append(f.comments, r)
	return r, nil
}

func (f *fakeRepository) Get(_ context.Context, id uuid.UUID) (Record, error) {
	for _, c := range f.comments {
		if c.ID == id {
			return c, nil
		}
	}
	return Record{}, ErrNotFound
}

func (f *fakeRepository) SoftDelete(_ context.Context, id uuid.UUID) error {
	for i := range f.comments {
		if f.comments[i].ID == id && f.comments[i].DeletedAt == nil {
			t := f.clock
			f.comments[i].DeletedAt = &t
		}
	}
	return nil
}

func (f *fakeRepository) SoftDeleteAIReplies(_ context.Context, parentID uuid.UUID) error {
	for i := range f.comments {
		c := &f.comments[i]
		if c.ParentID != nil && *c.ParentID == parentID && c.AuthorKind == authorAI && c.DeletedAt == nil {
			t := f.clock
			c.DeletedAt = &t
		}
	}
	return nil
}

func (f *fakeRepository) hasLiveReply(id uuid.UUID) bool {
	for _, c := range f.comments {
		if c.ParentID != nil && *c.ParentID == id && c.DeletedAt == nil {
			return true
		}
	}
	return false
}

func (f *fakeRepository) ListTop(_ context.Context, itemID uuid.UUID, viewer *uuid.UUID, cursor *Cursor, limit int) ([]Record, error) {
	var out []Record
	for i := len(f.comments) - 1; i >= 0; i-- { // 新しい順（時刻は入れた順に進む）
		c := f.comments[i]
		if c.ItemID != itemID || c.ParentID != nil || (c.DeletedAt != nil && !f.hasLiveReply(c.ID)) {
			continue
		}
		if cursor != nil && !c.CreatedAt.Before(cursor.CreatedAt) {
			continue
		}
		out = append(out, f.withLikes(c, viewer))
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (f *fakeRepository) ListReplies(_ context.Context, parentIDs []uuid.UUID, viewer *uuid.UUID) ([]Record, error) {
	var out []Record
	for _, c := range f.comments {
		if c.ParentID != nil && slices.Contains(parentIDs, *c.ParentID) && c.DeletedAt == nil {
			out = append(out, f.withLikes(c, viewer))
		}
	}
	return out, nil
}

func (f *fakeRepository) Count(_ context.Context, itemID uuid.UUID) (int, error) {
	n := 0
	for _, c := range f.comments {
		if c.ItemID == itemID && c.DeletedAt == nil && c.AuthorKind == authorUser {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepository) AddReport(_ context.Context, commentID, reporterID uuid.UUID, reason *string) error {
	k := [2]uuid.UUID{commentID, reporterID}
	if _, ok := f.reports[k]; !ok {
		f.reports[k] = reason
	}
	return nil
}

type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}

type fakeNotifier struct {
	sent []notification.New
	read []string // "userID type link"
}

func (f *fakeNotifier) Notify(_ context.Context, n notification.New) error {
	f.sent = append(f.sent, n)
	return nil
}

func (f *fakeNotifier) MarkReadByLink(_ context.Context, userID uuid.UUID, typ, link string) error {
	f.read = append(f.read, userID.String()+" "+typ+" "+link)
	return nil
}

type fakeDemand struct{ events []demand.ItemEvent }

func (f *fakeDemand) RecordItemEvent(_ context.Context, ev demand.ItemEvent) (bool, error) {
	f.events = append(f.events, ev)
	return true, nil
}

// fakeAI は AI のチェックと回答の偽物。
type fakeAI struct {
	review AIReview
	err    error
	calls  []AIRequest
}

func (f *fakeAI) Review(_ context.Context, req AIRequest) (AIReview, error) {
	f.calls = append(f.calls, req)
	return f.review, f.err
}

func (f *fakeRepository) withLikes(c Record, viewer *uuid.UUID) Record {
	for k := range f.likes {
		if k[0] == c.ID {
			c.LikeCount++
			if viewer != nil && k[1] == *viewer {
				c.LikedByMe = true
			}
		}
	}
	return c
}

func (f *fakeRepository) AddLike(_ context.Context, commentID, userID uuid.UUID) error {
	f.likes[[2]uuid.UUID{commentID, userID}] = true
	return nil
}

func (f *fakeRepository) RemoveLike(_ context.Context, commentID, userID uuid.UUID) error {
	delete(f.likes, [2]uuid.UUID{commentID, userID})
	return nil
}

func (f *fakeRepository) CountLikes(_ context.Context, commentID uuid.UUID) (int, error) {
	n := 0
	for k := range f.likes {
		if k[0] == commentID {
			n++
		}
	}
	return n, nil
}
