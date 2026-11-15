package item

// おすすめ（2026-11-02）：
//   - 商品詳細の下の「この商品を見た人は、こんな商品も見ています」（一緒に見た人の数の順）と「似た商品」（項目の近さの点数の順）
//     → GET /api/items/{itemId}/recommendations
//   - 検索が 0 件のときの「条件を少しゆるめた似た商品」→ GET /api/items/similar-search
// 数え方・点数は db/queries/item.sql の ListCoViewedItems・ListSimilarItems の説明を参照。

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

const (
	// recommendLimit はおすすめの 1 つの列に出す最大の件数。
	recommendLimit = 10
	// coViewMinViewers は「一緒に見た人」が何人以上の商品だけを出すか。
	// 1 人だと「この 2 つを見たのはあの人だ」とわかってしまうので 2 人以上（requirements.md の決定事項）。
	coViewMinViewers = 2
	// coViewMinItems は、上の条件を満たす商品が何件以上あれば列を出すか。1 件だけのときは列ごと隠す。
	coViewMinItems = 2
)

// Recommendations は GET /api/items/{itemId}/recommendations のレスポンス。出せない列は空の配列（画面はその列を隠す）。
type Recommendations struct {
	CoViewed []Summary `json:"coViewed"`
	Similar  []Summary `json:"similar"`
}

// Recommendations は商品詳細の下の 2 つの列を返す。uid は未ログインなら ""。
// 商品詳細と同じく、非表示の商品・他人のスタンバイ品は 404。ログイン中なら、本人の商品は出さない。
func (u *Usecase) Recommendations(ctx context.Context, uid, itemID string) (Recommendations, error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return Recommendations{}, ErrNotFound
	}
	viewerID, err := u.optionalUserID(ctx, uid)
	if err != nil {
		return Recommendations{}, err
	}
	target, err := u.repo.ReactionTarget(ctx, id)
	if err != nil {
		return Recommendations{}, err
	}
	isMine := viewerID != nil && *viewerID == target.SellerID
	if target.Hidden || (target.Status != StatusListed && target.Status != StatusSold && !isMine) {
		return Recommendations{}, ErrNotFound
	}

	co, err := u.repo.ListCoViewed(ctx, id, viewerID, coViewMinViewers, recommendLimit)
	if err != nil {
		return Recommendations{}, fmt.Errorf("list co-viewed: %w", err)
	}
	sim, err := u.repo.ListSimilar(ctx, id, viewerID, recommendLimit)
	if err != nil {
		return Recommendations{}, fmt.Errorf("list similar: %w", err)
	}
	photoFirst(sim) // 「写真なし」が列の途中に混ざらないよう、写真のある商品を先に（点数の順は保つ）
	res := Recommendations{CoViewed: coViewPrivacy(co), Similar: sim}

	// 探している人は 2 つの列をまとめて 1 回の SQL で数える（N+1 にしない）
	ids := make([]uuid.UUID, 0, len(res.CoViewed)+len(res.Similar))
	for _, list := range [][]Summary{res.CoViewed, res.Similar} {
		for _, it := range list {
			ids = append(ids, it.ID)
		}
	}
	labels := u.seekerLabelsFor(ctx, ids, viewerID) // 見ている本人は数えない（商品詳細の札と同じ人数）
	for _, list := range [][]Summary{res.CoViewed, res.Similar} {
		for i := range list {
			list[i].DemandPeopleLabel = labels[list[i].ID]
			list[i].ThumbnailURL = u.publicURL(list[i].ThumbnailPath)
		}
	}
	if res.CoViewed == nil {
		res.CoViewed = []Summary{}
	}
	if res.Similar == nil {
		res.Similar = []Summary{}
	}
	return res, nil
}

// coViewPrivacy は「一緒に見た人」の列を出してよいかを決める。
// 一緒に見た人が coViewMinViewers 人未満の商品は外し（SQL でも外しているが、決まりはここが本物）、
// 残りが coViewMinItems 件未満なら列ごと出さない（nil）。1 人の行動がそのまま見えることを防ぐため。
func coViewPrivacy(items []Summary) []Summary {
	out := make([]Summary, 0, len(items))
	for _, it := range items {
		if it.CoViewers >= coViewMinViewers {
			out = append(out, it)
		}
	}
	if len(out) < coViewMinItems {
		return nil
	}
	return out
}

// =========================================================
// 検索が 0 件のときの「条件を少しゆるめた似た商品」
// =========================================================

// 外した条件の名前（API の relaxed に入る。画面が「色の条件を外しています」などにする）
const (
	relaxSize      = "size"
	relaxHeight    = "height"
	relaxColor     = "color"
	relaxMaterial  = "material"
	relaxPrice     = "price"
	relaxCondition = "condition"
	relaxCategory  = "category" // 子カテゴリを親カテゴリに広げた（例：ジャケット → アウター）
	relaxKeyword   = "keyword"
)

// SimilarSearchResult は GET /api/items/similar-search のレスポンス。
// 見つからなければ items は空・relaxed も空（画面は何も出さない）。
type SimilarSearchResult struct {
	Items   []Summary `json:"items"`
	Relaxed []string  `json:"relaxed"`
}

// relaxStep はゆるめる 1 段（それまでの段で外した条件も外したまま）。
type relaxStep struct {
	relaxed []string // ここまでに外した条件（外した順）
	params  SearchParams
}

// relaxSteps は条件をゆるめる順番を作る。前の段で外した条件は外したまま、次の段でさらに外す：
//  1. サイズ・身長  2. 色・素材  3. 価格・状態  4. カテゴリを親カテゴリに  5. キーワードの残りの言葉
//
// 何も外せない段（その条件を入れていない）は飛ばす。
// カテゴリ・キーワード・色・素材のどれも残らない段も飛ばす（「ヴィンテージ 紫 ポンチョ」でカテゴリが読めないとき、全部外すと関係のない黒いジャケットが出てしまうため）。
// カテゴリは外さず、広げても親カテゴリまで（ジャケット → アウター。ポンチョなら同じ仲間）。どちら向けの服（メンズ・レディース）は外さない（着られない服を出さないため）。
// parentOf は子カテゴリの親（親カテゴリ・知らないカテゴリなら ok = false）。
func relaxSteps(p SearchParams, parentOf func(code string) (parent string, ok bool)) []relaxStep {
	var steps []relaxStep
	cur := p
	var relaxed []string
	add := func(names ...string) {
		if len(names) == 0 {
			return
		}
		relaxed = append(relaxed, names...)
		if cur.Category == nil && len(cur.Keywords) == 0 && len(cur.Colors) == 0 && len(cur.Materials) == 0 {
			return // 何を探していたのかわからなくなる段は出さない
		}
		steps = append(steps, relaxStep{relaxed: append([]string(nil), relaxed...), params: cur})
	}

	var names []string
	if cur.Size != nil {
		cur.Size, names = nil, append(names, relaxSize)
	}
	if cur.Height != nil {
		cur.Height, names = nil, append(names, relaxHeight)
	}
	add(names...)

	names = nil
	if len(cur.Colors) > 0 {
		cur.Colors, names = nil, append(names, relaxColor)
	}
	if len(cur.Materials) > 0 {
		cur.Materials, names = nil, append(names, relaxMaterial)
	}
	add(names...)

	names = nil
	if cur.PriceMin != nil || cur.PriceMax != nil {
		cur.PriceMin, cur.PriceMax, names = nil, nil, append(names, relaxPrice)
	}
	if cur.ConditionMin != nil {
		cur.ConditionMin, names = nil, append(names, relaxCondition)
	}
	add(names...)

	if cur.Category != nil {
		if parent, ok := parentOf(*cur.Category); ok {
			cur.Category = &parent
			add(relaxCategory)
		}
	}

	if len(cur.Keywords) > 0 {
		cur.Keywords = nil
		add(relaxKeyword)
	}
	return steps
}

// SimilarSearch は、検索が 0 件だったときに条件を 1 段ずつゆるめて、最初に見つかった段の商品を返す（最大 10 件・新しい順）。
// 検索と同じようにキーワードを正規化してからゆるめる。需要ログは書かない（0 件の検索のほうで、もう 1 行書いているため）。
func (u *Usecase) SimilarSearch(ctx context.Context, uid string, p SearchParams) (SimilarSearchResult, error) {
	viewerID, err := u.optionalUserID(ctx, uid)
	if err != nil {
		return SimilarSearchResult{}, err
	}
	p.ViewerID = viewerID
	p.AsOf = u.now().UTC()
	p.Sort = SortNew
	p.Cursor = nil
	p.IncludeSold = false
	p.Limit = recommendLimit
	u.applyKeyword(ctx, viewerID, &p)

	m, err := u.Masters(ctx)
	if err != nil {
		return SimilarSearchResult{}, err
	}
	parentOf := func(code string) (string, bool) {
		for _, c := range m.Categories {
			if c.Code == code && c.ParentCode != nil {
				return *c.ParentCode, true
			}
		}
		return "", false
	}

	for _, step := range relaxSteps(p, parentOf) {
		items, _, err := u.repo.Search(ctx, step.params)
		if err != nil {
			return SimilarSearchResult{}, fmt.Errorf("similar search: %w", err)
		}
		if len(items) == 0 {
			continue
		}
		if len(items) > recommendLimit {
			items = items[:recommendLimit]
		}
		photoFirst(items)
		for i := range items {
			items[i].ThumbnailURL = u.publicURL(items[i].ThumbnailPath)
		}
		u.addSeekerLabels(ctx, items)
		return SimilarSearchResult{Items: items, Relaxed: step.relaxed}, nil
	}
	return SimilarSearchResult{Items: []Summary{}, Relaxed: []string{}}, nil
}
