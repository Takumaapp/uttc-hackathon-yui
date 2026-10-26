package item

import (
	"context"
	"fmt"
)

// Repository は usecase が DB に頼むこと。テストでは偽物（fake）に差し替える。
type Repository interface {
	// Search は条件に合う商品を最大 p.Limit 件と、条件に合う全体の件数を返す。
	Search(ctx context.Context, p SearchParams) (items []Summary, total int, err error)
}

type Usecase struct {
	repo Repository
}

func NewUsecase(repo Repository) *Usecase {
	return &Usecase{repo: repo}
}

// Search は商品を検索する（GET /api/items）。
func (u *Usecase) Search(ctx context.Context, p SearchParams) (SearchResult, error) {
	// TODO(Gemini): キーワードはいまタイトル・ブランドの部分一致だけ。あとで Gemini で正規化し
	// （「黒 ジャケット」→ カテゴリ jacket・色 black）、変換できた分は絞り込みとして使う（api-design.md 4.4）。

	// 1 件だけ多く取り、それがあれば「次のページがある」とわかる
	fetch := p
	fetch.Limit = p.Limit + 1
	items, total, err := u.repo.Search(ctx, fetch)
	if err != nil {
		return SearchResult{}, fmt.Errorf("search items: %w", err)
	}

	var nextCursor *string
	if len(items) > p.Limit {
		items = items[:p.Limit]
		c := EncodeCursor(cursorAfter(p.Sort, items[len(items)-1]))
		nextCursor = &c
	}

	// TODO(需要ログ): ここで demand の Recorder（RecordSearch）を呼び、
	// search_events に filtered_search（0 件なら zero_result）を 1 行記録する。
	// 記録するのは「ログイン中・何か条件がある・1 ページ目（p.Cursor == nil）」のときだけ（api-design.md 3 章）。
	// 選んだ素材（p.Materials）も記録する。ただし search_events.material_code は 1 つしか入らないので、
	// 素材を複数選んだ検索は「素材ごとに 1 行ずつ記録する」か「列を配列にする」かを、そのときに決める（いまは表を変えない）。
	// 1 行ずつにするなら、3 章の「1 回の検索で 1 行だけ」のきまりも直す必要がある。
	// ログイン中かは auth.UID(ctx) でわかる（GET /api/items は OptionalAuth の後ろ）。uid → users.id への変換と、
	// 「需要に含めない」（users.demand_opt_out）の人を記録しないことも忘れずに。

	if items == nil {
		items = []Summary{} // JSON で null ではなく [] を返すため
	}
	return SearchResult{Items: items, NextCursor: nextCursor, TotalApprox: total}, nil
}
