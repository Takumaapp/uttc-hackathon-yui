package demand

// 「探している人の増減」を言葉にするきまり（アプリ中でこの 1 か所だけ）。
// 見張りカード・出品の分析・需要チェックの売りどき・ランキングの伸びは、全部これで決める。
//
// 比べるもの：いまの人数（過去 30 日）と、7 日前の時点の人数（その日から遡った 30 日間）。どちらも k = 3 で隠す前の正確な値。
//   - どちらも 3 人未満 → 言わない（nil）
//   - 7 日前が 3 人未満 → いま 5 人以上なら up（「少数」から、はっきり増えた）。それ以外は言わない（少ない人数を推測されないように）
//   - どちらも 3 人以上 → いまが 7 日前の 1.2 倍以上なら up、0.8 倍以下なら down、その間は flat
//
// 売りどきアラート（sellTimingRise。1.5 倍以上）は通知しすぎないための、これより厳しい別のきまり。
// アラートが出るときは必ず up になる（逆は成り立たない）ので、画面どうしで食い違わない。
const (
	trendUpPct   = 120 // いま ÷ 7 日前 がこの % 以上なら up
	trendDownPct = 80  // この % 以下なら down
)

// WeekTrend は 7 日前と比べた動き（up / flat / down）。言えないときは nil。
func WeekTrend(now, before int) *string {
	var t string
	switch {
	case now < minPeopleToShow && before < minPeopleToShow:
		return nil
	case before < minPeopleToShow:
		if now < sellTimingFromFewPeople {
			return nil
		}
		t = "up"
	case now*100 >= before*trendUpPct:
		t = "up"
	case now*100 <= before*trendDownPct:
		t = "down"
	default:
		t = "flat"
	}
	return &t
}
