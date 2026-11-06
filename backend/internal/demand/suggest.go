package demand

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// さがすの検索候補（GET /api/search/suggest）。
//
// 候補の材料は 4 つ（新しい表・インデックスは作らない）：
//   - genre    需要ランキング（最新の集計回）のジャンル。「ブラック ジャケット メンズ」など。人数が 3 人以上のものだけ
//   - query    過去 30 日に 3 人以上の別々の人が入力した検索ワード（SQL の HAVING で 3 人未満は読まない）
//   - brand / category  出品中の商品のブランド名・カテゴリ名（人数は付けない。並びは商品数）
//
// 材料は 60 秒に 1 回だけ読んでメモリに置き、入力のたびの絞り込みは Go で行う（Cloud Run は返事のあとに CPU が絞られるので、
// 裏の処理は使わず、リクエストの中で同期して作る）。需要ログは書かない（候補を出すだけでは「探した」ことにしない）。
//
// プライバシー（k = 3）：人数は 3 人以上のときだけ出す。「誰が探したか」は返さない。
// ほかの人の生の検索ワードは、3 人以上が入力したものしか候補に入らない。

const (
	suggestCacheTTL      = 60 * time.Second
	suggestDefaultLimit  = 8
	suggestMaxLimit      = 20
	suggestMaxQueryRunes = 50
	suggestRankingRows   = 300
)

// SuggestQueryRow は検索ワードの候補（3 人以上が入力したもの）。
type SuggestQueryRow struct {
	Keyword string
	People  int
}

// SuggestBrandRow は出品中の商品のブランドと商品数。
type SuggestBrandRow struct {
	Brand     string
	ItemCount int
}

// SuggestCategoryRow はカテゴリと出品中の商品数。
type SuggestCategoryRow struct {
	Code      string
	NameJa    string
	ItemCount int
}

// SuggestSource は候補の材料を DB から読む部品（PostgresRepository が満たす。テストでは偽物にする）。
type SuggestSource interface {
	SuggestQueries(ctx context.Context) ([]SuggestQueryRow, error)
	SuggestBrands(ctx context.Context) ([]SuggestBrandRow, error)
	SuggestCategories(ctx context.Context) ([]SuggestCategoryRow, error)
}

// SuggestApply は候補を選んだときに、さがすへ当てる条件。
type SuggestApply struct {
	Q        string   `json:"q,omitempty"`
	Category string   `json:"category,omitempty"`
	Colors   []string `json:"colors,omitempty"`
	Gender   string   `json:"gender,omitempty"` // mens / womens
	Height   *int     `json:"height,omitempty"`
}

// SuggestItem は候補の 1 件。People / PeopleLabel は 3 人以上のときだけ入る。
type SuggestItem struct {
	Text        string       `json:"text"`
	Kind        string       `json:"kind"` // genre / query / brand / category
	PeopleLabel string       `json:"peopleLabel,omitempty"`
	People      *int         `json:"people,omitempty"`
	Query       SuggestApply `json:"query"`
}

// SuggestResult は GET /api/search/suggest のレスポンス。
type SuggestResult struct {
	Items []SuggestItem `json:"items"`
}

// suggestCandidate は絞り込み前の候補（people は正確な値。外に出すのは toItem を通ったものだけ）。
type suggestCandidate struct {
	text   string
	key    string // 比べる用に正規化した文字（別名も含む）
	kind   string
	people int
	items  int
	apply  SuggestApply
}

type suggestCache struct {
	mu      sync.Mutex
	builtAt time.Time
	cands   []suggestCandidate
}

// 色の別名（「黒」でも「ブラック」の候補が出る）。表示には使わず、比べる文字にだけ足す。
var colorAliases = map[string][]string{
	"black": {"黒", "くろ", "black"}, "white": {"白", "しろ", "white"}, "gray": {"灰色", "グレイ", "gray", "grey"},
	"navy": {"紺", "navy"}, "blue": {"青", "あお", "blue"}, "green": {"緑", "みどり", "green"},
	"khaki": {"khaki"}, "beige": {"beige"}, "brown": {"茶", "茶色", "brown"}, "red": {"赤", "あか", "red"},
	"pink": {"桃", "pink"}, "yellow": {"黄", "黄色", "yellow"}, "purple": {"紫", "purple"}, "multi": {"multi"},
}

// UseSuggest は候補の材料を読む部品を渡す（main.go）。nil ならランキングのジャンルだけが候補になる。
func (u *Usecase) UseSuggest(src SuggestSource) {
	u.suggestSrc = src
}

// normalizeSuggest は比べる用の文字にする：全角・半角をそろえ（NFKC）、小文字にし、カタカナをひらがなにし、空白を 1 つにする。
func normalizeSuggest(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	var b strings.Builder
	space := true // 先頭の空白は捨てる
	for _, r := range s {
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '　':
			if !space {
				b.WriteRune(' ')
			}
			space = true
			continue
		case r >= 'ァ' && r <= 'ヶ':
			r -= 0x60 // カタカナ → ひらがな
		}
		space = false
		b.WriteRune(r)
	}
	return strings.TrimRight(b.String(), " ")
}

// Suggest は q（部分一致。空白で区切った言葉はすべて含むこと）に合う候補を、探している人の多い順に返す。
// q が空なら「いま探されている」（人数つきの候補の上位）。
func (u *Usecase) Suggest(ctx context.Context, q string, limit int) (SuggestResult, error) {
	if limit <= 0 {
		limit = suggestDefaultLimit
	}
	if limit > suggestMaxLimit {
		limit = suggestMaxLimit
	}
	if utf8.RuneCountInString(q) > suggestMaxQueryRunes {
		q = string([]rune(q)[:suggestMaxQueryRunes])
	}
	cands, err := u.suggestCandidates(ctx)
	if err != nil {
		return SuggestResult{}, err
	}

	tokens := strings.Fields(normalizeSuggest(q))
	var hit []suggestCandidate
	for _, c := range cands {
		if len(tokens) == 0 {
			if c.people >= minPeopleToShow { // 空のときは「探されている」ものだけ
				hit = append(hit, c)
			}
			continue
		}
		if matchesAll(c.key, tokens) {
			hit = append(hit, c)
		}
	}
	// 探している人の数 → 商品数 → 前方一致 → 短い順
	prefix := func(c suggestCandidate) bool { return len(tokens) > 0 && strings.HasPrefix(c.key, tokens[0]) }
	sort.SliceStable(hit, func(i, j int) bool {
		a, b := hit[i], hit[j]
		if a.people != b.people {
			return a.people > b.people
		}
		if a.items != b.items {
			return a.items > b.items
		}
		if pa, pb := prefix(a), prefix(b); pa != pb {
			return pa
		}
		return utf8.RuneCountInString(a.text) < utf8.RuneCountInString(b.text)
	})

	out := make([]SuggestItem, 0, limit)
	seen := map[string]bool{}
	for _, c := range hit {
		if seen[c.key] { // 同じ言葉は人数の多い 1 件だけ
			continue
		}
		seen[c.key] = true
		out = append(out, c.toItem())
		if len(out) == limit {
			break
		}
	}
	return SuggestResult{Items: out}, nil
}

func matchesAll(key string, tokens []string) bool {
	for _, t := range tokens {
		if !strings.Contains(key, t) {
			return false
		}
	}
	return true
}

// toItem は外に出してよい形にする。人数は 3 人以上のときだけ（「少数」も出さない。買う側の画面なので）。
func (c suggestCandidate) toItem() SuggestItem {
	it := SuggestItem{Text: c.text, Kind: c.kind, Query: c.apply}
	if c.people >= minPeopleToShow {
		p := c.people
		it.People = &p
		it.PeopleLabel = PeopleLabel(p)
	}
	return it
}

// suggestCandidates は候補の材料（60 秒キャッシュ）。作っている間は他のリクエストも待つ（同じ SQL を何度も投げない）。
func (u *Usecase) suggestCandidates(ctx context.Context) ([]suggestCandidate, error) {
	u.suggestMemo.mu.Lock()
	defer u.suggestMemo.mu.Unlock()
	if !u.suggestMemo.builtAt.IsZero() && u.now().Sub(u.suggestMemo.builtAt) < suggestCacheTTL {
		return u.suggestMemo.cands, nil
	}
	cands, err := u.buildSuggestCandidates(ctx)
	if err != nil {
		return nil, err
	}
	u.suggestMemo.cands, u.suggestMemo.builtAt = cands, u.now()
	return cands, nil
}

func (u *Usecase) buildSuggestCandidates(ctx context.Context) ([]suggestCandidate, error) {
	var cands []suggestCandidate

	// 1. 需要ランキングのジャンル（3 人以上のものだけ。Rankings が 3 人未満の人数を隠す）
	rk, err := u.Rankings(ctx, "", RankingFilter{Limit: suggestRankingRows})
	if err != nil {
		return nil, fmt.Errorf("suggest rankings: %w", err)
	}
	for _, g := range rk.Items {
		if g.PeopleCount == nil {
			continue
		}
		cands = append(cands, genreCandidate(g))
	}

	if u.suggestSrc == nil {
		return cands, nil
	}
	// 2. 3 人以上が入力した検索ワード
	qs, err := u.suggestSrc.SuggestQueries(ctx)
	if err != nil {
		return nil, fmt.Errorf("suggest queries: %w", err)
	}
	for _, r := range qs {
		if r.People < minPeopleToShow { // SQL でも絞っているが、ここでも守る
			continue
		}
		cands = append(cands, suggestCandidate{text: r.Keyword, key: normalizeSuggest(r.Keyword), kind: "query",
			people: r.People, apply: SuggestApply{Q: r.Keyword}})
	}
	// 3. ブランド・カテゴリ（人数は付けない）
	brands, err := u.suggestSrc.SuggestBrands(ctx)
	if err != nil {
		return nil, fmt.Errorf("suggest brands: %w", err)
	}
	for _, b := range brands {
		cands = append(cands, suggestCandidate{text: b.Brand, key: normalizeSuggest(b.Brand), kind: "brand",
			items: b.ItemCount, apply: SuggestApply{Q: b.Brand}})
	}
	cats, err := u.suggestSrc.SuggestCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("suggest categories: %w", err)
	}
	for _, c := range cats {
		cands = append(cands, suggestCandidate{text: c.NameJa, key: normalizeSuggest(c.NameJa), kind: "category",
			items: c.ItemCount, apply: SuggestApply{Category: c.Code}})
	}
	return cands, nil
}

// genreCandidate は「ブラック ジャケット メンズ 170cm前後」の候補にする。色・カテゴリ・対象・身長は、選ぶと絞り込みに入る。
func genreCandidate(g DemandGenre) suggestCandidate {
	var parts []string
	apply := SuggestApply{Category: g.Category.Code}
	var extra []string // 比べる文字にだけ足す別名
	if g.Color != nil {
		parts = append(parts, g.Color.NameJa)
		apply.Colors = []string{g.Color.Code}
		extra = append(extra, colorAliases[g.Color.Code]...)
	}
	parts = append(parts, g.Category.NameJa)
	if g.GenderTarget != nil && (*g.GenderTarget == "mens" || *g.GenderTarget == "womens") {
		parts = append(parts, genderLabels[*g.GenderTarget])
		apply.Gender = *g.GenderTarget
	}
	if g.HeightBucket != nil {
		parts = append(parts, fmt.Sprintf("%dcm前後", *g.HeightBucket))
		h := *g.HeightBucket
		apply.Height = &h
	}
	text := strings.Join(parts, " ")
	return suggestCandidate{text: text, key: normalizeSuggest(text + " " + strings.Join(extra, " ")), kind: "genre",
		people: *g.PeopleCount, apply: apply}
}
