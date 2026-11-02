package insight

// ひとことアドバイス（AI は使わない。きまりは下の定数と Advise だけ。単体テストは advice_test.go）。
//
// 優先順位（上にあるものほど先に出す。商品の画面は最大 3 つ、一覧のチップは先頭の 1 つ）：
//   1. sell_now        探している人が 3 人以上、かつ 価格が予算の中心以下        → 「今が売り時です」
//   2. price_high      価格が予算の中心より 30% 以上高い                         → 「予算より高めです」
//   3. views_no_react  直近 7 日の閲覧が 10 回以上なのに、保存もいいねも 0        → 「写真か値段を見直す」
//   4. stale           出品して 14 日以上で、直近 14 日の閲覧が 10 回未満          → 「値下げか写真の撮り直し」
//   5. views_down      直近 7 日の閲覧が、その前の 7 日の半分以下（前の週が 5 回以上）→ 「見られる回数が減っています」
//   6. views_up        直近 7 日の閲覧が 5 回以上で、その前の 7 日の 1.3 倍以上      → 「見られる回数が伸びています」
//   7. near_reference  価格が新品の参考価格の 80% 以上                            → 「新品に近い価格です」
//   8. seekers         探している人が 3 人以上（予算の中心がまだ分からないとき）    → 「探している人がいます」
//   9. ok              どれにも当てはまらない                                      → 「いまのところ大きな問題はありません」
// しきい値は少ない数のゆれに振り回されないための最低ライン（データが少ない商品に断定しない）。

import (
	"fmt"
	"strings"
)

const (
	adviceSeekersMin    = 3  // 「探している人がいる」の最低人数（demand の k = 3 と同じ）
	advicePriceHighPct  = 30 // 予算の中心よりこの % 以上高ければ「高め」
	adviceNoReactViews  = 10 // 「見られているのに」と言う最低の閲覧数（直近 7 日）
	adviceStaleDays     = 14 // 出品してからの日数
	adviceStaleViews    = 10 // 14 日の閲覧がこれ未満なら「少なめ」
	adviceTrendMinViews = 5  // 増減を言う最低の閲覧数
	adviceUpRatioPct    = 130
	adviceDownRatioPct  = 50
	adviceNearRefPct    = 80 // 新品の参考価格のこの % 以上なら「近い」
	MaxItemAdvice       = 3
)

// Advice の level（画面の色）。
const (
	LevelGood = "good" // うまくいっている・動くと良いこと
	LevelWarn = "warn" // 見直したほうが良いこと
	LevelInfo = "info"
)

// Advice は 1 つのアドバイス。Code は画面・テスト用の印、Text は出品者に見せる文。
type Advice struct {
	Code  string `json:"code"`
	Level string `json:"level"`
	Text  string `json:"text"`
}

// AdviceInput はアドバイスの材料。予算の中心・参考価格は分からなければ nil。
type AdviceInput struct {
	Price          int
	Views7         int // 直近 7 日
	ViewsPrev7     int // その前の 7 日
	Likes7         int
	Saves7         int
	Views14        int // 直近 14 日
	Seekers        int // 探している人（正確な数。外に出す前に k を通す）
	BudgetCenter   *int
	ReferencePrice *int
	ListedDays     int // 出品してからの日数
}

func yenText(n int) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return "¥" + b.String()
}

// Advise は決まったきまりでアドバイスを選ぶ（優先順位が高い順。最大 MaxItemAdvice。なければ ok 1 つ）。
func Advise(in AdviceInput) []Advice {
	var out []Advice
	add := func(code, level, text string) { out = append(out, Advice{Code: code, Level: level, Text: text}) }

	budgetKnown := in.BudgetCenter != nil && *in.BudgetCenter > 0
	withinBudget := budgetKnown && in.Price <= *in.BudgetCenter
	if in.Seekers >= adviceSeekersMin && withinBudget {
		add("sell_now", LevelGood, "探している人がいます。今が売り時です")
	}
	if budgetKnown && in.Price*100 >= *in.BudgetCenter*(100+advicePriceHighPct) {
		add("price_high", LevelWarn, fmt.Sprintf("探している人の予算より高めです（予算の中心 %s）", yenText(*in.BudgetCenter)))
	}
	if in.Views7 >= adviceNoReactViews && in.Likes7 == 0 && in.Saves7 == 0 {
		add("views_no_react", LevelWarn, "見られているのに保存されていません。写真か値段を見直すと良さそうです")
	}
	if in.ListedDays >= adviceStaleDays && in.Views14 < adviceStaleViews {
		add("stale", LevelWarn, "出品して2週間以上たちますが、見られる回数が少なめです。写真を撮り直すか、少し値下げしてみましょう")
	}
	if in.ViewsPrev7 >= adviceTrendMinViews && in.Views7*100 <= in.ViewsPrev7*adviceDownRatioPct {
		add("views_down", LevelWarn, "見られる回数が先週より減っています。写真や商品名を見直してみましょう")
	}
	if in.Views7 >= adviceTrendMinViews && in.Views7*100 >= in.ViewsPrev7*adviceUpRatioPct {
		add("views_up", LevelGood, "見られる回数が伸びています")
	}
	if in.ReferencePrice != nil && *in.ReferencePrice > 0 && in.Price*100 >= *in.ReferencePrice*adviceNearRefPct {
		add("near_reference", LevelInfo, fmt.Sprintf("新品の参考価格（%s）に近い価格です。中古としては高めかもしれません", yenText(*in.ReferencePrice)))
	}
	if in.Seekers >= adviceSeekersMin && !budgetKnown {
		add("seekers", LevelInfo, "探している人がいます")
	}
	if len(out) == 0 {
		add("ok", LevelInfo, "いまのところ大きな問題はありません。このまま様子を見ましょう")
	}
	if len(out) > MaxItemAdvice {
		out = out[:MaxItemAdvice]
	}
	return out
}
