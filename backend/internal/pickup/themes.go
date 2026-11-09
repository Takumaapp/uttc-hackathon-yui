package pickup

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/uttc-hackathon/backend/internal/demand"
)

// テーマ（ホームの 1 行の「探し方」）。需要のジャンル（カテゴリ × 色 × 身長 × 対象）から作る。
//
// 材料は demand の Rankings だけ。3 人未満のジャンル（PeopleCount が null）は使わない（k = 3）ので、
// 見出しの人数や伸び率も demand が出してよいと決めた値だけを使う。
//   - hot    ：人気順の上位。「いま探されている」＋「170cm前後のメンズが探しているジャケット」
//   - growth ：先週より伸びたもの（急上昇）。「探す人が増えています ▲71%」＋「ブラックのニット・セーター」
//   - budget ：予算の中心がわかるもの（3 人以上が予算を入れたとき）。「予算 ¥5,000 前後で探されています」
//
// 候補は hot → growth → budget の順に 1 つずつ交互に並べ、同じカテゴリは 1 回だけ使う（行が似通わないように）。

// maxThemes は使うテーマ候補の数。商品が足りない行は隠すので、行の数（maxRows）より多めに持つ。
const maxThemes = 10

// Theme は 1 つの行のもとになる条件。
type Theme struct {
	Kind     string
	Eyebrow  string
	Title    string
	Category string
	Color    *string
	Gender   *string // mens / womens のときだけ（unisex・指定なしは nil）
	Height   *int
	PriceMin *int
	PriceMax *int
}

// BuildThemes は人気順・急上昇のジャンルから、テーマの候補を作る（順番がそのまま使う順）。
func BuildThemes(byPeople, byGrowth []demand.DemandGenre) []Theme {
	var hot, growth, budget []Theme
	for _, g := range byPeople {
		if !shown(g) {
			continue
		}
		hot = append(hot, newTheme(KindHot, "いま探されている", hotTitle(g), g))
		if g.BudgetCenter != nil {
			t := newTheme(KindBudget, fmt.Sprintf("予算 ¥%s 前後で探されています", commaInt(*g.BudgetCenter)), plainTitle(g), g)
			c := *g.BudgetCenter
			lo, hi := c/2, c*3/2 // 予算の中心の半分〜1.5 倍
			t.PriceMin, t.PriceMax = &lo, &hi
			budget = append(budget, t)
		}
	}
	for _, g := range byGrowth {
		if !shown(g) || g.Growth == nil {
			continue
		}
		switch {
		case g.Growth.Percent != nil && g.Growth.Trend != nil && *g.Growth.Trend == "up": // 「増えています」は WeekTrend が up のときだけ
			growth = append(growth, newTheme(KindGrowth, fmt.Sprintf("探す人が増えています ▲%d%%", *g.Growth.Percent), plainTitle(g), g))
		case g.Growth.IsNew:
			growth = append(growth, newTheme(KindGrowth, "新しく探され始めています", plainTitle(g), g))
		}
	}

	// 交互に並べる（hot, growth, budget, hot, growth, budget …）。同じカテゴリは先に出たほうだけ
	var out []Theme
	seen := map[string]bool{}
	for i := 0; len(out) < maxThemes; i++ {
		added := false
		for _, list := range [][]Theme{hot, growth, budget} {
			if i >= len(list) {
				continue
			}
			added = true
			t := list[i]
			if seen[t.Category] || len(out) >= maxThemes {
				continue
			}
			seen[t.Category] = true
			out = append(out, t)
		}
		if !added {
			break
		}
	}
	return out
}

// shown は外に出してよいジャンルか（3 人以上）。
func shown(g demand.DemandGenre) bool {
	return g.PeopleCount != nil
}

func newTheme(kind, eyebrow, title string, g demand.DemandGenre) Theme {
	t := Theme{Kind: kind, Eyebrow: eyebrow, Title: title, Category: g.Category.Code, Height: g.HeightBucket}
	if g.Color != nil {
		c := g.Color.Code
		t.Color = &c
	}
	if g.GenderTarget != nil && (*g.GenderTarget == "mens" || *g.GenderTarget == "womens") {
		s := *g.GenderTarget
		t.Gender = &s
	}
	return t
}

func genderWord(code string) string {
	if code == "womens" {
		return "レディース"
	}
	return "メンズ"
}

// colorCategory は「ブラックのニット・セーター」。色の指定がなければカテゴリ名だけ。
func colorCategory(g demand.DemandGenre) string {
	if g.Color != nil {
		return g.Color.NameJa + "の" + g.Category.NameJa
	}
	return g.Category.NameJa
}

// hotTitle は「探している人」を主語にした見出し：
//
//	身長 ＋ 対象  → 170cm前後のメンズが探しているジャケット
//	身長だけ     → 170cm前後の人が探しているネイビーのジャケット
//	対象だけ     → メンズが探しているネイビーのジャケット
//	どちらもなし → ネイビーのジャケット
func hotTitle(g demand.DemandGenre) string {
	gender := g.GenderTarget != nil && (*g.GenderTarget == "mens" || *g.GenderTarget == "womens")
	switch {
	case g.HeightBucket != nil && gender:
		return fmt.Sprintf("%dcm前後の%sが探している%s", *g.HeightBucket, genderWord(*g.GenderTarget), colorCategory(g))
	case g.HeightBucket != nil:
		return fmt.Sprintf("%dcm前後の人が探している%s", *g.HeightBucket, colorCategory(g))
	case gender:
		return genderWord(*g.GenderTarget) + "が探している" + colorCategory(g)
	}
	return colorCategory(g)
}

// plainTitle は急上昇・予算の見出し（数字は上の 1 行に出すので、ここは「もの」だけ）。
// 対象があるときは、色の前に付けると「の」が続くので、うしろに（メンズ）と添える。
func plainTitle(g demand.DemandGenre) string {
	s := colorCategory(g)
	if g.GenderTarget != nil && (*g.GenderTarget == "mens" || *g.GenderTarget == "womens") {
		s += "（" + genderWord(*g.GenderTarget) + "）"
	}
	return s
}

// MoreLink は「すべて見る」の行き先。さがす画面（/search）に、テーマの絞り込みを引き継ぐ。
func (t Theme) MoreLink() string {
	q := url.Values{}
	q.Set("category", t.Category)
	if t.Color != nil {
		q.Set("color", *t.Color)
	}
	if t.Gender != nil {
		q.Set("gender", *t.Gender)
	}
	if t.Height != nil {
		q.Set("height", strconv.Itoa(*t.Height))
	}
	return "/search?" + q.Encode()
}

// relaxed は商品が少ないときに、条件を 1 段ずつゆるめた形を返す（カテゴリだけは外さない）。
// 順番：身長 → 価格 → 色 → 対象。何も外せない段（その条件がない）は飛ばす。
func (t Theme) relaxed() []ThemeFilter {
	f := ThemeFilter{Color: t.Color, Gender: t.Gender, Height: t.Height, PriceMin: t.PriceMin, PriceMax: t.PriceMax}
	out := []ThemeFilter{f}
	if f.Height != nil {
		f.Height = nil
		out = append(out, f)
	}
	if f.PriceMin != nil || f.PriceMax != nil {
		f.PriceMin, f.PriceMax = nil, nil
		out = append(out, f)
	}
	if f.Color != nil {
		f.Color = nil
		out = append(out, f)
	}
	if f.Gender != nil {
		f.Gender = nil
		out = append(out, f)
	}
	return out
}

// ThemeFilter は 1 段ぶんの絞り込み（カテゴリ以外）。
type ThemeFilter struct {
	Color    *string
	Gender   *string
	Height   *int
	PriceMin *int
	PriceMax *int
}

// commaInt は 5000 → "5,000"。
func commaInt(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
