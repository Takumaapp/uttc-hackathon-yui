package notification

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
)

// fakeRepository はメモリの上の notifications の偽物。
type fakeRepository struct {
	rows  []fakeRow
	clock time.Time
}

type fakeRow struct {
	owner uuid.UUID
	rec   Record
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{clock: time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)}
}

// add は owner あての通知を 1 件足す（1 件ごとに 1 秒新しくする）。
func (f *fakeRepository) add(owner uuid.UUID, r Record) Record {
	f.clock = f.clock.Add(time.Second)
	r.ID = uuid.New()
	r.CreatedAt = f.clock
	f.rows = append(f.rows, fakeRow{owner: owner, rec: r})
	return r
}

func (f *fakeRepository) List(_ context.Context, p ListParams) ([]Record, error) {
	var out []Record
	for _, row := range slices.Backward(f.rows) { // 新しい順（同じ時刻はない）
		r := row.rec
		if row.owner != p.UserID {
			continue
		}
		if p.Cursor != nil && !r.CreatedAt.Before(p.Cursor.CreatedAt) {
			continue
		}
		out = append(out, r)
		if len(out) == p.Limit {
			break
		}
	}
	return out, nil
}

func (f *fakeRepository) CountUnread(_ context.Context, userID uuid.UUID) (int, error) {
	n := 0
	for _, row := range f.rows {
		if row.owner == userID && row.rec.ReadAt == nil {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepository) MarkAllRead(_ context.Context, userID uuid.UUID) error {
	for i := range f.rows {
		if f.rows[i].owner == userID && f.rows[i].rec.ReadAt == nil {
			t := f.clock
			f.rows[i].rec.ReadAt = &t
		}
	}
	return nil
}

func (f *fakeRepository) MarkRead(_ context.Context, userID uuid.UUID, ids []uuid.UUID) error {
	for i := range f.rows {
		if f.rows[i].owner == userID && slices.Contains(ids, f.rows[i].rec.ID) && f.rows[i].rec.ReadAt == nil {
			t := f.clock
			f.rows[i].rec.ReadAt = &t
		}
	}
	return nil
}

// fakeUsers は Firebase の UID → ユーザー ID の偽物。
type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}
