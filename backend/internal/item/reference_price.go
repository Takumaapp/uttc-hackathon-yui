package item

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// 新品参考価格（requirements.md「新品参考価格の決定事項」、api-design.md 4.16、db-design.md 1.3）。
// 値は出品のときに ai の「新品の参考価格を調べる」（POST /api/ai/reference-price）で得た目安で、items に保存する。
// 画面から送られた値は信じず、referencePriceJobId の ai_jobs の記録から読む（usecase の CreateItem）。

// ReferencePrice は AI が調べた新品の参考価格 1 件。
type ReferencePrice struct {
	Price       int // 日本円・税込の目安
	SourceTitle string
	SourceURL   string
	At          time.Time // 調べた時刻
}

// 「お得」の出し方（requirements.md の決定事項）：
//   - 出品価格が参考価格より安いときだけ「○%お得」を出す。同じ・高いときは何も出さない（マイナスの言葉も出さない）
//   - ○ は (参考価格 − 出品価格) ÷ 参考価格 の小数点以下を切り捨てた整数。切り捨てなので「実際より多く見せる」ことがない
//   - 1% 未満（切り捨てて 0）のときは出さない。「0%お得」は見せる意味がないため
//   - 参考価格の 3 倍以上・10 分の 1 以下の出品価格は、AI の取り違え（別商品の価格）の可能性が高いので出さない。
//     ふつう新品の 90% 超の値引きの中古は少なく、出しても買い手を誤解させやすい
const (
	minDiscountPercent = 1
	maxDiscountPercent = 90
)

// DiscountPercent は「○%お得」の○。出さないときは nil。
func DiscountPercent(price int, reference *int) *int {
	if reference == nil || *reference <= 0 || price <= 0 || price >= *reference {
		return nil
	}
	pct := (*reference - price) * 100 / *reference // 整数の割り算なので切り捨て
	if pct < minDiscountPercent || pct > maxDiscountPercent {
		return nil
	}
	return &pct
}

// referenceReader は一覧の行に参考価格を足すために、商品 ID から参考価格を読む。
type referenceReader interface {
	referencePrices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error)
}

func (r *PostgresRepository) referencePrices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	out := map[uuid.UUID]int{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListReferencePrices(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ReferencePrice != nil {
			out[row.ID] = int(*row.ReferencePrice)
		}
	}
	return out, nil
}

// fillDiscounts は一覧の各行に ReferenceDiscountPercent を入れる（1 回の SQL でまとめて読む）。
func (r *PostgresRepository) fillDiscounts(ctx context.Context, items []Summary) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	refs, err := r.referencePrices(ctx, ids)
	if err != nil {
		return err
	}
	for i := range items {
		if ref, ok := refs[items[i].ID]; ok {
			items[i].ReferenceDiscountPercent = DiscountPercent(items[i].Price, &ref)
		}
	}
	return nil
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
