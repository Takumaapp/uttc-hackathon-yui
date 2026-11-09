package insight

import "testing"

func ip(n int) *int { return &n }

func codes(a []Advice) []string {
	out := make([]string, len(a))
	for i, x := range a {
		out[i] = x.Code
	}
	return out
}

func TestAdvise(t *testing.T) {
	cases := []struct {
		name string
		in   AdviceInput
		want []string
	}{
		{"何もなければ ok", AdviceInput{Price: 3000}, []string{"ok"}},
		{"探す人 3 人以上＋予算内は売り時", AdviceInput{Price: 3000, Seekers: 3, BudgetCenter: ip(3500)}, []string{"sell_now"}},
		{"探す人 2 人では売り時にしない", AdviceInput{Price: 3000, Seekers: 2, BudgetCenter: ip(3500)}, []string{"ok"}},
		{"予算ちょうどは予算内", AdviceInput{Price: 3500, Seekers: 5, BudgetCenter: ip(3500)}, []string{"sell_now"}},
		{"予算の 1.3 倍で高め", AdviceInput{Price: 4550, Seekers: 3, BudgetCenter: ip(3500)}, []string{"price_high"}},
		{"予算の 1.29 倍は高めにしない", AdviceInput{Price: 4500, BudgetCenter: ip(3500)}, []string{"ok"}},
		{"予算が分からず探す人 3 人は seekers", AdviceInput{Price: 3000, Seekers: 3}, []string{"seekers"}},
		{"見られているのに反応なし", AdviceInput{Price: 3000, Views7: 10, ViewsPrev7: 10}, []string{"views_no_react"}},
		{"閲覧 9 回では言わない", AdviceInput{Price: 3000, Views7: 9, ViewsPrev7: 9}, []string{"ok"}},
		{"いいねがあれば反応なしにしない", AdviceInput{Price: 3000, Views7: 20, ViewsPrev7: 20, Likes7: 1}, []string{"ok"}},
		{"14 日たって閲覧が少ない", AdviceInput{Price: 3000, ListedDays: 14, Views14: 9}, []string{"stale"}},
		{"13 日ではまだ言わない", AdviceInput{Price: 3000, ListedDays: 13, Views14: 0}, []string{"ok"}},
		{"閲覧が減った", AdviceInput{Price: 3000, Views7: 4, ViewsPrev7: 8, Views14: 12, Likes7: 1}, []string{"views_down"}},
		{"前の週が少ないと減ったとは言わない", AdviceInput{Price: 3000, Views7: 1, ViewsPrev7: 4, Views14: 5}, []string{"ok"}},
		{"閲覧が伸びた", AdviceInput{Price: 3000, Views7: 13, ViewsPrev7: 10, Likes7: 1}, []string{"views_up"}},
		{"前の週が 0 でも 5 回以上なら伸びた", AdviceInput{Price: 3000, Views7: 5, Likes7: 1}, []string{"views_up"}},
		{"伸びが 1.3 倍に届かない", AdviceInput{Price: 3000, Views7: 12, ViewsPrev7: 10, Likes7: 1}, []string{"ok"}},
		{"新品の 80% 以上", AdviceInput{Price: 8000, ReferencePrice: ip(10000)}, []string{"near_reference"}},
		{"新品の 79%", AdviceInput{Price: 7900, ReferencePrice: ip(10000)}, []string{"ok"}},
		{"最大 3 つ（優先順位順）", AdviceInput{Price: 9000, Seekers: 4, BudgetCenter: ip(5000), Views7: 12, ViewsPrev7: 30,
			ListedDays: 20, Views14: 5, ReferencePrice: ip(10000)}, []string{"price_high", "views_no_react", "stale"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := codes(Advise(c.in))
			if len(got) != len(c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("got %v, want %v", got, c.want)
				}
			}
		})
	}
}

func TestAdviseTexts(t *testing.T) {
	a := Advise(AdviceInput{Price: 9000, BudgetCenter: ip(5000)})
	if a[0].Text != "探している人の予算より高めです（予算の中心 ¥5,000）" {
		t.Fatalf("unexpected text: %s", a[0].Text)
	}
	if got := yenText(1234567); got != "¥1,234,567" {
		t.Fatalf("yenText = %s", got)
	}
}

func TestSeekerChange(t *testing.T) {
	str := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	cases := []struct {
		now, before  int
		label, trend string
		count        bool
	}{
		{0, 0, "<nil>", "<nil>", false},
		{2, 1, "少数", "<nil>", false}, // 両方 3 人未満：人数も増減も出さない
		{4, 1, "4人", "<nil>", true},  // 7 日前が少数で、いま 5 人未満：言わない
		{5, 1, "5人", "up", true},
		{19, 13, "19人", "up", true}, // +46%：増えている（分析画面で「先週と同じくらい」と言わない）
		{19, 18, "19人", "flat", true},
		{8, 8, "8人", "flat", true},
		{12, 8, "12人", "up", true}, // 1.5 倍
		{5, 9, "5人", "down", true},
		{2, 6, "少数", "down", false},
	}
	for _, c := range cases {
		got := seekerChange(c.now, c.before)
		if str(got.Label) != c.label || str(got.Trend) != c.trend || (got.Count != nil) != c.count {
			t.Errorf("seekerChange(%d,%d) = label %s trend %s count %v", c.now, c.before, str(got.Label), str(got.Trend), got.Count != nil)
		}
	}
}
