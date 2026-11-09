package ai

import (
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
)

// 出品中の商品への価格提案（GET /api/items/{itemId}/price-suggestion。requirements.md 段階 2）。
//
// まず決まったルール（decidePrice）で「下げる・上げる・このまま」と価格を決め、Gemini には
// その根拠を 1〜3 文の説明にしてもらうだけ（数字は作らせない。price_message.go）。
// ルールは説明できる材料だけを使う：探している人の数の増減・予算の中心・閲覧・いいね・保存・出品からの日数・
// 同じジャンルの出品の数と価格の中央値。データが少なければ「このまま」と、その理由を返す。
// 下げたくない出品者もいるので、「このまま」はいつも正しい選択肢として扱う（説明文でも押しつけない）。

// 提案の種類。
const (
	ActionLower = "lower"
	ActionRaise = "raise"
	ActionKeep  = "keep"
)

// 自信の度合い。
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
)

// ルールのしきい値（README・PR に書いたものと同じ。変えたらテストも直す）。
const (
	minPeopleForTrend   = 5    // 「探している人が増えている」と言うのに必要な、いま（過去 30 日）の人数
	minPeopleForBudget  = 3    // 予算の中心を使うのに必要な人数（3 人未満は出さない：demand.PeopleLabel と同じ考え）
	minCompetitors      = 3    // 同じジャンルの価格の中央値を使うのに必要な件数
	minDaysForLower     = 7    // 値下げをすすめるのは、出品から 7 日たってから
	minDaysForLowViews  = 14   // ほとんど見られていないときは 14 日待つ
	minViewsForRate     = 10   // 「見られているのに欲しい人が少ない」を判断するのに必要な閲覧数
	lowInterestRate     = 0.10 // (いいね + 保存) ÷ 閲覧 がこれ未満なら「欲しい人が少ない」
	hotReactions        = 5    // いいね + 保存 がこれ以上で、出品から 7 日以内なら「人気」
	defaultStep         = 0.10 // 参考の価格がないときに動かす幅（10%）
	maxChange           = 0.30 // 動かすのは最大 ±30%
	maxLowerToReference = 0.15 // 参考の価格まで下げるときも、一度に下げるのは 15% まで
	minChangeRate       = 0.03 // 3% 未満の変更は「このまま」にする（細かすぎる提案はしない）
	minChangeYen        = 100
	minItemPrice        = 300 // 出品できる最低価格
)

// PriceFacts は提案の材料（repository が DB から集める）。
type PriceFacts struct {
	ItemID         uuid.UUID
	SellerID       uuid.UUID
	Status         string
	Hidden         bool
	Title          string
	Price          int
	Genre          string // 「ブラック・ジャケット」
	ListedAt       time.Time
	NegotiationMin *int // 「〇円まで」の下限（提案はこれより下げない）

	Views, Likes, Saves   int
	PeopleNow, PeoplePrev int // このジャンルを探した人（この 7 日・その前の 7 日）
	BudgetPeople          int // 予算つきで探した人
	BudgetMedian          int // その予算の中心（0 = なし）
	Competitors           int // 同じジャンルで出品中のほかの商品
	CompetitorMedian      int // その価格の中央値（0 = なし）
	ViewTimes             []ViewTime
}

// ViewTime は「この曜日・この時間に、このジャンルが何人に見られたか」。
type ViewTime struct {
	Dow  int // 1 = 月 … 7 = 日（日本時間）
	Hour int // 0〜23（日本時間）
	N    int
}

// Reason は根拠の 1 行（画面にそのまま並べる）。
type Reason struct {
	Key   string `json:"key"` // people / budget / views / likes / saves / days / competitors
	Label string `json:"label"`
	Value string `json:"value"`
}

// PriceSuggestion は GET /api/items/{itemId}/price-suggestion のレスポンス。
type PriceSuggestion struct {
	ItemID         uuid.UUID `json:"itemId"`
	Action         string    `json:"action"` // lower / raise / keep
	CurrentPrice   int       `json:"currentPrice"`
	SuggestedPrice int       `json:"suggestedPrice"` // keep なら currentPrice と同じ
	Timing         *string   `json:"timing"`         // おすすめのタイミング（keep なら null）
	Reasons        []Reason  `json:"reasons"`
	Message        string    `json:"message"`
	MessageSource  string    `json:"messageSource"` // ai（Gemini が書いた）/ template（決まった文）
	Confidence     string    `json:"confidence"`    // high / medium / low
	Genre          string    `json:"genre"`
}

// decision はルールの結果（説明文の前）。
type decision struct {
	Action     string
	Suggested  int
	Timing     *string
	Confidence string
	Reasons    []Reason
	Why        string // ルールが選んだ理由の短い言葉（テンプレートの説明文と Gemini への材料に使う）
}

// decidePrice は決まったルールで提案を決める（DB も Gemini も使わない。テストしやすいように純粋な関数）。
func decidePrice(f PriceFacts, now time.Time) decision {
	days := int(now.Sub(f.ListedAt).Hours() / 24)
	if days < 0 {
		days = 0
	}
	d := decision{Action: ActionKeep, Suggested: f.Price, Reasons: reasonsOf(f, days), Confidence: confidenceOf(f)}

	reactions := f.Likes + f.Saves
	// 「増えている」は、画面の増減と同じきまり（demand.WeekTrend）。値上げは慎重にしたいので、いま 5 人以上も条件にする
	trend := demand.WeekTrend(f.PeopleNow, f.PeoplePrev)
	rising := f.PeopleNow >= minPeopleForTrend && trend != nil && *trend == "up"
	hot := reactions >= hotReactions && days <= minDaysForLower
	ref := f.reference()

	// データが少なすぎる：判断しない
	if f.PeopleNow < 3 && f.Views < 5 && f.Competitors < minCompetitors && reactions == 0 {
		d.Confidence = ConfidenceLow
		d.Why = "thin"
		return d
	}

	// 値上げ：探している人が増えている、または出品してすぐ反応が多い。参考の価格がいまより低いときは上げない
	if (rising || hot) && (ref == 0 || float64(ref) >= float64(f.Price)*1.05) {
		target := float64(f.Price) * (1 + defaultStep)
		if ref > 0 && float64(ref) > target {
			target = float64(ref)
		}
		if p, ok := clampPrice(f, target); ok {
			d.Action, d.Suggested = ActionRaise, p
			d.Why = map[bool]string{true: "rising", false: "hot"}[rising]
			t := "いますぐ（探している人が多いうちに）"
			d.Timing = &t
			return d
		}
	}

	// 値下げ：出品から日がたっていて、見られているのに欲しい人が少ない／気になっている人はいるのに売れない／ほとんど見られていない
	staleLowInterest := days >= minDaysForLower && f.Views >= minViewsForRate && float64(reactions)/float64(f.Views) < lowInterestRate
	staleWatched := days >= minDaysForLower && reactions >= 3
	staleUnseen := days >= minDaysForLowViews && f.Views < minViewsForRate
	// 探している人が増えていても、価格が参考の価格（予算の中心など）より 15% 以上高ければ、下げる提案をする
	aboveRef := ref > 0 && float64(f.Price) > float64(ref)*(1+maxLowerToReference)
	if (!rising || aboveRef) && (staleLowInterest || staleWatched || staleUnseen) {
		switch {
		case ref > 0 && float64(f.Price) <= float64(ref)*1.02:
			// すでに相場（予算の中心）と同じくらいか安い：下げずに、写真や説明の見直しをすすめる
			d.Why = "already_cheap"
			return d
		default:
			target := float64(f.Price) * (1 - defaultStep)
			if ref > 0 {
				target = math.Max(float64(ref), float64(f.Price)*(1-maxLowerToReference))
			}
			if p, ok := clampPrice(f, target); ok {
				d.Action, d.Suggested = ActionLower, p
				switch {
				case rising:
					d.Why = "rising_but_above_budget"
				case staleWatched:
					d.Why = "watched_not_bought"
				case staleLowInterest:
					d.Why = "low_interest"
				default:
					d.Why = "unseen"
				}
				t := nextPeak(f.ViewTimes, now)
				d.Timing = &t
				return d
			}
		}
	}
	if d.Why == "" {
		d.Why = "fine"
	}
	return d
}

// reference は比べる価格：予算の中心（3 人以上）を優先し、なければ同じジャンルの出品の中央値（3 件以上）。
func (f PriceFacts) reference() int {
	if f.BudgetPeople >= minPeopleForBudget && f.BudgetMedian > 0 {
		return f.BudgetMedian
	}
	if f.Competitors >= minCompetitors && f.CompetitorMedian > 0 {
		return f.CompetitorMedian
	}
	return 0
}

// clampPrice は提案の価格を 100 円単位にし、±30%・最低価格・値下げ交渉の下限の中に収める。
// 変化が小さすぎる（3% 未満か 100 円未満）なら ok = false。
func clampPrice(f PriceFacts, target float64) (int, bool) {
	cur := float64(f.Price)
	lo, hi := cur*(1-maxChange), cur*(1+maxChange)
	target = math.Min(math.Max(target, lo), hi)
	var p int
	if target < cur {
		p = int(math.Ceil(target/100) * 100) // 下げるときは切り上げ（下げすぎない）
	} else {
		p = int(math.Floor(target/100) * 100) // 上げるときは切り捨て（上げすぎない）
	}
	if p < minItemPrice {
		p = minItemPrice
	}
	if f.NegotiationMin != nil && p < *f.NegotiationMin && p < f.Price {
		p = *f.NegotiationMin
	}
	diff := math.Abs(float64(p) - cur)
	if diff < minChangeYen || diff < cur*minChangeRate {
		return f.Price, false
	}
	return p, true
}

// confidenceOf はデータの量から自信を決める。
func confidenceOf(f PriceFacts) string {
	switch {
	case f.Views >= 20 && (f.PeopleNow >= minPeopleForTrend || f.Competitors >= 5):
		return ConfidenceHigh
	case f.Views >= 5 || f.PeopleNow >= 3 || f.Competitors >= minCompetitors:
		return ConfidenceMedium
	default:
		return ConfidenceLow
	}
}

// reasonsOf は画面に出す根拠（使った材料をすべて）。人数は demand.PeopleLabel（3 人未満は「少数」）で出す。
func reasonsOf(f PriceFacts, days int) []Reason {
	rs := []Reason{{Key: "people", Label: "この1週間で探している人",
		Value: fmt.Sprintf("%s（その前の1週間 %s）", peopleOrNone(f.PeopleNow), peopleOrNone(f.PeoplePrev))}}
	if f.BudgetPeople >= minPeopleForBudget && f.BudgetMedian > 0 {
		rs = append(rs, Reason{Key: "budget", Label: "探している人の予算の中心", Value: "¥" + yen(f.BudgetMedian)})
	}
	rs = append(rs,
		Reason{Key: "views", Label: "見た人", Value: fmt.Sprintf("%d人", f.Views)},
		Reason{Key: "likes", Label: "いいね", Value: fmt.Sprintf("%d", f.Likes)},
		Reason{Key: "saves", Label: "保存", Value: fmt.Sprintf("%d", f.Saves)},
		Reason{Key: "days", Label: "出品から", Value: fmt.Sprintf("%d日", days)},
	)
	comp := "なし"
	if f.Competitors > 0 {
		comp = fmt.Sprintf("%d件", f.Competitors)
		if f.Competitors >= minCompetitors && f.CompetitorMedian > 0 {
			comp += "（真ん中の価格 ¥" + yen(f.CompetitorMedian) + "）"
		}
	}
	rs = append(rs, Reason{Key: "competitors", Label: "同じジャンルの出品", Value: comp})
	return rs
}

func peopleOrNone(n int) string {
	if n == 0 {
		return "0人"
	}
	return demand.PeopleLabel(n)
}

var dowNames = []string{"", "月", "火", "水", "木", "金", "土", "日"}

// 見られた数がこれ以上あれば、いちばん見られている曜日・時間帯をおすすめにする。少なければ「金曜の夜」（決まり）。
const minViewsForPeak = 20

// nextPeak は値下げのおすすめのタイミング。このジャンルがいちばん見られている曜日と時間帯（朝・昼・夜・深夜）、
// データが少なければ金曜の夜（週末の前の夜はフリマを見る人が多い、という一般的な決まり）。
// 「今日の」「今週の」「来週の」を付けて返す。
func nextPeak(times []ViewTime, now time.Time) string {
	type slot struct{ dow, part int }
	counts := map[slot]int{}
	total := 0
	for _, t := range times {
		counts[slot{t.Dow, partOfDay(t.Hour)}] += t.N
		total += t.N
	}
	best, bestN := slot{5, 3}, -1 // 金曜の夜
	if total >= minViewsForPeak {
		for s, n := range counts {
			if n > bestN || (n == bestN && (s.dow < best.dow || (s.dow == best.dow && s.part > best.part))) {
				best, bestN = s, n
			}
		}
	}
	local := now.In(jst)
	today := int(local.Weekday())
	if today == 0 {
		today = 7
	}
	prefix := "今週の"
	switch {
	case best.dow == today && partOfDay(local.Hour()) <= best.part:
		prefix = "今日の"
		return prefix + partNames[best.part] + "（" + partHours[best.part] + "）"
	case best.dow <= today:
		prefix = "来週の"
	}
	return prefix + dowNames[best.dow] + "曜の" + partNames[best.part] + "（" + partHours[best.part] + "）"
}

var (
	partNames = []string{"深夜", "朝", "昼", "夜"}
	partHours = []string{"0時ごろ", "8時ごろ", "12時ごろ", "21時ごろ"}
)

// partOfDay は時刻を時間帯にする（0 = 深夜 0〜5 時、1 = 朝 6〜10 時、2 = 昼 11〜17 時、3 = 夜 18〜23 時。時刻の順）。
// 同じ数のときは遅い時間帯（夜）を選ぶ（フリマは夜によく見られる）。
func partOfDay(h int) int {
	switch {
	case h < 6:
		return 0
	case h < 11:
		return 1
	case h < 18:
		return 2
	default:
		return 3
	}
}

var jst = time.FixedZone("Asia/Tokyo", 9*60*60)

// yen は 9800 → "9,800"。
func yen(n int) string {
	s := fmt.Sprint(n)
	out := make([]byte, 0, len(s)+len(s)/3)
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return string(out)
}
