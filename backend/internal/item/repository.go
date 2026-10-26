package item

import (
	"context"
	"strings"

	"github.com/uttc-hackathon/backend/internal/item/itemdb"
)

// PostgresRepository は sqlc が作ったコード（itemdb）を包んで、Repository を満たす。
type PostgresRepository struct {
	q *itemdb.Queries
}

func NewRepository(db itemdb.DBTX) *PostgresRepository {
	return &PostgresRepository{q: itemdb.New(db)}
}

func (r *PostgresRepository) Search(ctx context.Context, p SearchParams) ([]Summary, int, error) {
	arg := itemdb.SearchItemsParams{
		IncludeSold:  p.IncludeSold,
		Category:     p.Category,
		Color:        p.Color,
		Size:         p.Size,
		Height:       toInt16(p.Height),
		Gender:       p.Gender,
		Materials:    p.Materials, // nil なら SQL では NULL になり、素材で絞り込まない
		ConditionMin: toInt16(p.ConditionMin),
		PriceMin:     toInt32(p.PriceMin),
		PriceMax:     toInt32(p.PriceMax),
		Sort:         string(p.Sort),
		RowLimit:     int32(p.Limit),
	}
	if p.Keyword != nil {
		k := escapeLike(*p.Keyword)
		arg.Keyword = &k
	}
	if c := p.Cursor; c != nil {
		price, likes := int32(c.Price), int32(c.Likes)
		arg.CursorID = &c.ID
		arg.CursorListedAt = &c.ListedAt
		arg.CursorPrice = &price
		arg.CursorLikes = &likes
	}

	rows, err := r.q.SearchItems(ctx, arg)
	if err != nil {
		return nil, 0, err
	}

	items := make([]Summary, 0, len(rows))
	total := 0
	for _, row := range rows {
		total = int(row.TotalCount) // どの行にも同じ「全体の件数」が入っている
		items = append(items, Summary{
			ID:     row.ID,
			Title:  row.Title,
			Status: row.Status,
			// 出品中・売り切れの商品は価格と出品時刻が必ずある（DB の CHECK 制約で保証）
			Price: int(*row.Price),
			// pgx はパソコンの時間帯で時刻を返すので、API の決まり（UTC）にそろえる
			ListedAt:  row.ListedAt.UTC(),
			HasVideo:  row.HasVideo,
			LikeCount: int(row.LikeCount),
			// TODO(画像): Cloud Storage の準備ができたら、1 枚目の写真の URL を入れる
			ThumbnailURL: nil,
		})
	}
	return items, total, nil
}

// escapeLike は、利用者が入力した % と _ を「ただの文字」として扱うようにする。
// そのままだと LIKE の「何でもよい」の意味になってしまうため。
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func toInt16(p *int) *int16 {
	if p == nil {
		return nil
	}
	v := int16(*p)
	return &v
}

func toInt32(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(*p)
	return &v
}
