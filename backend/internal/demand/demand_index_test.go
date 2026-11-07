package demand

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeIndexSource は需要インデックスの材料の偽物。
type fakeIndexSource struct {
	people, prev int
	daily        []DailyPeople
	calls        int
}

func (f *fakeIndexSource) DemandIndexWeeks(context.Context) (int, int, error) {
	f.calls++
	return f.people, f.prev, nil
}
func (f *fakeIndexSource) DemandIndexDaily(context.Context) ([]DailyPeople, error) {
	return f.daily, nil
}

func indexEnv(people, prev int) (*Usecase, *fakeIndexSource, *time.Time) {
	repo := &fakeRepository{
		latestAt: time.Date(2026, 11, 7, 3, 0, 0, 0, time.UTC), hasSnapshot: true,
		snapshot: []Genre{blackJacket(12), blackJacket(2)},
	}
	uc := NewUsecase(repo, nil)
	src := &fakeIndexSource{people: people, prev: prev, daily: []DailyPeople{{"2026-11-06", 1}, {"2026-11-07", 4}}}
	uc.UseDemandIndex(src)
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	uc.now = func() time.Time { return now }
	return uc, src, &now
}

func TestDemandIndex(t *testing.T) {
	uc, _, _ := indexEnv(1284, 1146)
	got, err := uc.DemandIndex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Collecting || got.People == nil || *got.People != 1284 {
		t.Fatalf("people = %+v", got.People)
	}
	if got.PrevPeople == nil || *got.PrevPeople != 1146 || got.ChangeRate == nil || *got.ChangeRate != 12 {
		t.Errorf("prev/rate = %v / %v, want 1146 / 12", got.PrevPeople, got.ChangeRate)
	}
	if len(got.Series) != 2 {
		t.Errorf("series = %v", got.Series)
	}
	// 3 人未満のジャンル（blackJacket(2) も同じラベル）は出ない。3 人以上の 1 件だけ
	if len(got.TopGenres) != 1 || got.TopGenres[0].PeopleLabel != "12人" {
		t.Errorf("topGenres = %+v", got.TopGenres)
	}
}

func TestDemandIndexFewPeople(t *testing.T) {
	uc, _, _ := indexEnv(2, 0)
	got, err := uc.DemandIndex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Collecting || got.People != nil || got.ChangeRate != nil || got.PrevPeople != nil {
		t.Errorf("2 人なら数字を出さない: %+v", got)
	}
	if len(got.TopGenres) != 0 {
		t.Errorf("集計中はジャンルも出さない: %+v", got.TopGenres)
	}
	if len(got.Series) != 2 {
		t.Errorf("日ごとの合計は出してよい: %+v", got.Series)
	}
}

func TestDemandIndexNoBaseline(t *testing.T) {
	uc, _, _ := indexEnv(10, 2) // 前の週が 3 人未満 → 伸び率は出さない
	got, _ := uc.DemandIndex(context.Background())
	if got.People == nil || *got.People != 10 || got.ChangeRate != nil || got.PrevPeople != nil {
		t.Errorf("前の週が少ないと伸び率なし: %+v", got)
	}
}

func TestDemandIndexDownIsRounded(t *testing.T) {
	uc, _, _ := indexEnv(90, 100)
	got, _ := uc.DemandIndex(context.Background())
	if got.ChangeRate == nil || *got.ChangeRate != -10 {
		t.Errorf("rate = %v, want -10", got.ChangeRate)
	}
}

func TestDemandIndexCache(t *testing.T) {
	uc, src, now := indexEnv(50, 40)
	for i := 0; i < 3; i++ {
		if _, err := uc.DemandIndex(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if src.calls != 1 {
		t.Fatalf("60 秒以内は DB を 1 回しか読まない: %d", src.calls)
	}
	*now = now.Add(61 * time.Second)
	src.people = 60
	got, _ := uc.DemandIndex(context.Background())
	if src.calls != 2 || *got.People != 60 {
		t.Errorf("61 秒後は読み直す: calls=%d people=%v", src.calls, got.People)
	}
}

func TestDemandIndexHandler(t *testing.T) {
	uc, _, _ := indexEnv(1284, 1146)
	rec := httptest.NewRecorder()
	NewHandler(uc).Index(rec, httptest.NewRequest(http.MethodGet, "/api/demand/index", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"people", "prevPeople", "changeRate", "series", "topGenres", "asOf", "collecting"} {
		if _, ok := body[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
}
