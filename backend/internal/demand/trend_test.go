package demand

import "testing"

func TestWeekTrend(t *testing.T) {
	for _, c := range []struct {
		now, before int
		want        string
	}{
		{0, 2, "nil"}, {2, 2, "nil"}, {4, 1, "nil"}, {5, 1, "up"}, {5, 0, "up"},
		{2, 9, "down"},                                   // いま少数でも、7 日前が 3 人以上なら減った
		{13, 10, "up"}, {12, 10, "up"}, {11, 10, "flat"}, // 1.2 倍がさかい
		{10, 10, "flat"}, {9, 10, "flat"}, {8, 10, "down"},
		{19, 13, "up"},   // 13 → 19（+46%）は増えている。どの画面でも
		{19, 18, "flat"}, // 18 → 19 は横ばい
		{19, 6, "up"},    // +216%
	} {
		got := "nil"
		if p := WeekTrend(c.now, c.before); p != nil {
			got = *p
		}
		if got != c.want {
			t.Errorf("WeekTrend(%d,%d) = %s, want %s", c.now, c.before, got, c.want)
		}
	}
}

// 売りどきアラートが出るなら、画面の増減は必ず up（食い違わない）
func TestSellTimingImpliesUp(t *testing.T) {
	for now := 0; now <= 60; now++ {
		for before := 0; before <= 60; before++ {
			if sellTimingRise(now, before) {
				if p := WeekTrend(now, before); p == nil || *p != "up" {
					t.Errorf("sellTimingRise(%d,%d) but WeekTrend is not up", now, before)
				}
			}
		}
	}
}
