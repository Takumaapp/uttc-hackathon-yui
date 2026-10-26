package item

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeRepository は DB の代わりに、決めておいた商品を返す偽物。
type fakeRepository struct {
	items     []Summary
	total     int
	gotParams SearchParams // usecase から何を頼まれたかを記録する
}

func (f *fakeRepository) Search(_ context.Context, p SearchParams) ([]Summary, int, error) {
	f.gotParams = p
	if len(f.items) > p.Limit {
		return f.items[:p.Limit], f.total, nil
	}
	return f.items, f.total, nil
}

func makeItems(n int) []Summary {
	items := make([]Summary, n)
	for i := range items {
		items[i] = Summary{
			ID:        uuid.New(),
			Title:     "テスト商品",
			Price:     1000 + i*100,
			Status:    "listed",
			LikeCount: i,
			ListedAt:  time.Date(2026, 10, 26, 3, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Hour),
		}
	}
	return items
}

func TestCursorRoundTrip(t *testing.T) {
	want := Cursor{
		Sort:     SortPriceAsc,
		ListedAt: time.Date(2026, 10, 26, 3, 4, 5, 123456000, time.UTC),
		Price:    4800,
		Likes:    3,
		ID:       uuid.New(),
	}

	got, err := DecodeCursor(EncodeCursor(want))
	if err != nil {
		t.Fatalf("DecodeCursor: %v", err)
	}
	if !got.ListedAt.Equal(want.ListedAt) || got.Sort != want.Sort || got.Price != want.Price ||
		got.Likes != want.Likes || got.ID != want.ID {
		t.Errorf("round trip mismatch: got %+v, want %+v", got, want)
	}
}

func TestDecodeCursorRejectsBrokenInput(t *testing.T) {
	for _, s := range []string{"not-base64!!", "e30", "aGVsbG8"} { // e30 = "{}"（ID なし）、aGVsbG8 = "hello"
		if _, err := DecodeCursor(s); err == nil {
			t.Errorf("DecodeCursor(%q): want error, got nil", s)
		}
	}
}

func TestSearchReturnsNextCursorWhenMoreItemsExist(t *testing.T) {
	repo := &fakeRepository{items: makeItems(5), total: 5}
	uc := NewUsecase(repo)

	got, err := uc.Search(context.Background(), SearchParams{Sort: SortNew, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}

	if repo.gotParams.Limit != 3 {
		t.Errorf("usecase should ask for limit+1 rows: got %d", repo.gotParams.Limit)
	}
	if len(got.Items) != 2 {
		t.Fatalf("items: got %d, want 2", len(got.Items))
	}
	if got.NextCursor == nil {
		t.Fatal("nextCursor: got nil, want a cursor")
	}
	c, err := DecodeCursor(*got.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != got.Items[1].ID || c.Sort != SortNew {
		t.Errorf("cursor should point at the last item on the page: got %+v", c)
	}
	if got.TotalApprox != 5 {
		t.Errorf("totalApprox: got %d, want 5", got.TotalApprox)
	}
}

func TestSearchLastPageHasNoCursor(t *testing.T) {
	uc := NewUsecase(&fakeRepository{items: makeItems(2), total: 2})

	got, err := uc.Search(context.Background(), SearchParams{Sort: SortNew, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got.NextCursor != nil {
		t.Errorf("nextCursor: got %q, want nil", *got.NextCursor)
	}
}

func TestSearchEmptyResultIsEmptyListNotNull(t *testing.T) {
	uc := NewUsecase(&fakeRepository{})

	got, err := uc.Search(context.Background(), SearchParams{Sort: SortNew, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if got.Items == nil || len(got.Items) != 0 {
		t.Errorf("items: got %#v, want empty non-nil slice", got.Items)
	}
}

func TestSearchPassesMaterialsToRepository(t *testing.T) {
	repo := &fakeRepository{}
	uc := NewUsecase(repo)

	materials := []string{"leather", "suede"}
	if _, err := uc.Search(context.Background(), SearchParams{Materials: materials, Sort: SortNew, Limit: 20}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repo.gotParams.Materials, materials) {
		t.Errorf("materials: got %v, want %v", repo.gotParams.Materials, materials)
	}
}
