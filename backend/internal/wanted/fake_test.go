package wanted

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// fakeRepo は DB の代わり（メモリの中だけ）。
type fakeRepo struct {
	posts   []Record
	owners  []Owner
	matches []Match
	ownerQ  *OwnerQuery
	matchQ  *MatchQuery
	locked  int
}

func (f *fakeRepo) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (f *fakeRepo) Masters(context.Context) (Masters, error) {
	outer := "outerwear"
	return Masters{
		Categories: map[string]Category{
			"outerwear": {Code: "outerwear", NameJa: "アウター"},
			"jacket":    {Code: "jacket", ParentCode: &outer, NameJa: "ジャケット"},
		},
		Colors: map[string]string{"black": "ブラック", "navy": "ネイビー"},
	}, nil
}

func (f *fakeRepo) LockAuthor(context.Context, uuid.UUID) error { f.locked++; return nil }

func (f *fakeRepo) CountOpen(_ context.Context, author uuid.UUID) (int, error) {
	n := 0
	for _, p := range f.posts {
		if p.AuthorID == author && p.Status == StatusOpen && p.ExpiresAt.After(time.Now()) {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepo) CountCreatedSince(_ context.Context, author uuid.UUID, since time.Time) (int, error) {
	n := 0
	for _, p := range f.posts {
		if p.AuthorID == author && !p.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepo) Create(_ context.Context, r NewRecord) (uuid.UUID, error) {
	id := uuid.New()
	m, _ := f.Masters(context.Background())
	names := []string{}
	for _, c := range r.ColorCodes {
		names = append(names, m.Colors[c])
	}
	f.posts = append(f.posts, Record{
		ID: id, AuthorID: r.AuthorID, CategoryCode: r.CategoryCode, CategoryName: m.Categories[r.CategoryCode].NameJa,
		ColorCodes: r.ColorCodes, ColorNames: names, GenderTarget: r.GenderTarget, HeightCm: r.HeightCm,
		SizeLabel: r.SizeLabel, BudgetMax: r.BudgetMax, Note: r.Note, Status: StatusOpen, ExpiresAt: r.ExpiresAt,
		CreatedAt: time.Now(), Seekers: 1,
	})
	return id, nil
}

func (f *fakeRepo) Get(_ context.Context, id uuid.UUID) (Record, error) {
	for _, p := range f.posts {
		if p.ID == id {
			return p, nil
		}
	}
	return Record{}, ErrNotFound
}

func (f *fakeRepo) ListOpen(_ context.Context, _ *string, _ *Cursor, limit int) ([]Record, error) {
	var out []Record
	for _, p := range slices.Backward(f.posts) {
		if p.Status == StatusOpen && len(out) < limit {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeRepo) ListByAuthor(_ context.Context, author uuid.UUID, _ *Cursor, limit int) ([]Record, error) {
	var out []Record
	for _, p := range slices.Backward(f.posts) {
		if p.AuthorID == author && len(out) < limit {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeRepo) Close(_ context.Context, id, author uuid.UUID) (bool, error) {
	for i, p := range f.posts {
		if p.ID == id && p.AuthorID == author && p.Status == StatusOpen {
			f.posts[i].Status = StatusClosed
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRepo) LikelyOwners(_ context.Context, q OwnerQuery) ([]Owner, error) {
	f.ownerQ = &q
	return f.owners, nil
}

func (f *fakeRepo) MatchingPosts(_ context.Context, q MatchQuery) ([]Match, error) {
	f.matchQ = &q
	return f.matches, nil
}

// fakeUsers は uid → users.id。
type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}

// fakeNotifier は入れた通知を覚えておく（同じ人・同じ種類・同じ DedupeKey は 1 回だけ）。
type fakeNotifier struct {
	sent []notification.New
	seen map[string]bool
}

func (f *fakeNotifier) NotifyEach(_ context.Context, typ string, ns []notification.New) (int, error) {
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	n := 0
	for _, x := range ns {
		k := x.UserID.String() + "|" + typ + "|" + x.DedupeKey
		if f.seen[k] {
			continue
		}
		f.seen[k] = true
		x.Type = typ
		f.sent = append(f.sent, x)
		n++
	}
	return n, nil
}

// fakeRecorder は需要ログを覚えておく。
type fakeRecorder struct{ events []demand.WantedEvent }

func (f *fakeRecorder) RecordWantedPost(_ context.Context, ev demand.WantedEvent) (bool, error) {
	f.events = append(f.events, ev)
	return true, nil
}
