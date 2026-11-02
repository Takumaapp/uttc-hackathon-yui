package item

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func intp(n int) *int { return &n }

func TestDiscountPercent(t *testing.T) {
	cases := []struct {
		name  string
		price int
		ref   *int
		want  *int
	}{
		{"安いと切り捨てで出す（12000 に対し 8000 = 33.3%）", 8000, intp(12000), intp(33)},
		{"安いと切り捨てで出す（66.6% は 66）", 4000, intp(12000), intp(66)},
		{"ちょうど 50%", 6000, intp(12000), intp(50)},
		{"1% ちょうどは出す", 9900, intp(10000), intp(1)},
		{"1% 未満は出さない（0.5%）", 9950, intp(10000), nil},
		{"同じ値段は出さない", 12000, intp(12000), nil},
		{"高いときは出さない（マイナスの言葉も出さない）", 15000, intp(12000), nil},
		{"参考価格なしは出さない", 8000, nil, nil},
		{"参考価格 0 は出さない", 8000, intp(0), nil},
		{"90% ちょうどは出す", 1000, intp(10000), intp(90)},
		{"90% 超の値引きは取り違えの疑いで出さない", 500, intp(10000), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := DiscountPercent(c.price, c.ref)
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Fatalf("DiscountPercent(%d, %v) = %v, want %v", c.price, c.ref, got, c.want)
			}
		})
	}
}

func TestCreateItemSavesReferencePriceFromOwnJob(t *testing.T) {
	e := newTestEnv()
	jobID := uuid.New()
	at := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	e.aiJobs.refs = map[uuid.UUID]fakeRef{jobID: {owner: e.alice,
		ref: ReferencePrice{Price: 12000, SourceTitle: "uniqlo.com", SourceURL: "https://example.com/x", At: at}}}

	in := validListing(e)
	id := jobID.String()
	in.ReferencePriceJobID = &id
	if _, err := e.uc.CreateItem(context.Background(), "uid-alice", in); err != nil {
		t.Fatal(err)
	}
	got := e.repo.created[len(e.repo.created)-1].Reference
	if got == nil || got.Price != 12000 || got.SourceTitle != "uniqlo.com" {
		t.Fatalf("reference = %+v", got)
	}
}

func TestCreateItemIgnoresOthersOrUnusableReferenceJob(t *testing.T) {
	e := newTestEnv()
	jobID := uuid.New()
	e.aiJobs.refs = map[uuid.UUID]fakeRef{jobID: {owner: e.bob, ref: ReferencePrice{Price: 12000}}}

	// 他人のジョブ・ない ID は、出品を止めずに参考価格なしで保存する
	for _, id := range []string{jobID.String(), uuid.NewString()} {
		in := validListing(e)
		in.ReferencePriceJobID = &id
		if _, err := e.uc.CreateItem(context.Background(), "uid-alice", in); err != nil {
			t.Fatal(err)
		}
		if got := e.repo.created[len(e.repo.created)-1].Reference; got != nil {
			t.Fatalf("reference should be nil, got %+v", got)
		}
	}

	// ID の形が壊れているときだけ 400
	bad := "not-a-uuid"
	in := validListing(e)
	in.ReferencePriceJobID = &bad
	_, err := e.uc.CreateItem(context.Background(), "uid-alice", in)
	var verr *ValidationError
	if !errors.As(err, &verr) || verr.Fields["referencePriceJobId"] != "invalid" {
		t.Fatalf("err = %v", err)
	}
}
