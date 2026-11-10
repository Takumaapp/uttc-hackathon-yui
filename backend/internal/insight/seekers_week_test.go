package insight

import (
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
)

// 同じ条件（ランキングの 1 行）なら、出品の分析の「1 週間前」と % が、ホット・ホームと同じになる
// （2026-11-10：ホットは 19 人 / 1 週間前 6 人（+216%）なのに、分析は「1 週間前は 14 人」（+36%）と食い違っていた）。
func TestMergeWeekUsesRankingSnapshot(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	ids := []uuid.UUID{a, b}
	live := map[uuid.UUID]int{a: 19, b: 8}
	liveBefore := map[uuid.UUID]int{a: 14, b: 7}
	genre := map[uuid.UUID]demand.GenreWeek{a: {Now: 19, Before: 6}} // b はランキングに行がない

	now, before := mergeWeek(ids, live, liveBefore, genre)
	if now[a] != 19 || before[a] != 6 {
		t.Fatalf("a: now=%d before=%d, want 19 / 6 (ranking snapshot)", now[a], before[a])
	}
	if now[b] != 8 || before[b] != 7 {
		t.Fatalf("b: now=%d before=%d, want live 8 / 7", now[b], before[b])
	}

	sc := seekerChange(now[a], before[a])
	if sc.PreviousLabel == nil || *sc.PreviousLabel != "6人" {
		t.Fatalf("previousLabel = %v, want 6人", sc.PreviousLabel)
	}
	if sc.Trend == nil || *sc.Trend != "up" {
		t.Fatalf("trend = %v, want up", sc.Trend)
	}
	// ランキングの growthOf と同じ % になる
	if p := (now[a] - before[a]) * 100 / before[a]; p != 216 {
		t.Fatalf("percent = %d, want 216", p)
	}
}
