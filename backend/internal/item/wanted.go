package item

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

// 「探してます」投稿（wanted モジュール）への知らせ（2026-11-01。api-design.md 4.14）。
// 商品が新しく出品されたら（POST /items で listed、または PATCH で standby → listed）、条件の合う探してますを書いた人に
// 「探していた条件の服が出品されました」を届ける。依存の向きは wanted → item（wanted が WantedMatcher を満たし、
// この ListedItem の形を使う）。item は wanted を import しない（main.go で UseWanted で渡す）。

// ListedItem は新しく出品された商品（探してますと照らし合わせる項目だけ）。
type ListedItem struct {
	ID           uuid.UUID
	SellerID     uuid.UUID
	Title        string
	CategoryCode string
	ColorCode    *string
	GenderTarget string
	FitHeightMin *int
	FitHeightMax *int
	Price        int
}

// WantedMatcher は、新しく出品された商品に合う探してますの書き手に知らせるもの（wanted の usecase が満たす）。
// 出品のリクエストの中で同期的に、まとめて入れる（Cloud Run は応答のあと CPU を絞るので、goroutine は使わない）。
type WantedMatcher interface {
	NotifyWantedMatches(ctx context.Context, it ListedItem) (int, error)
}

// UseWanted は探してますへの知らせを渡す（main.go で呼ぶ。nil なら知らせない）。
func (u *Usecase) UseWanted(w WantedMatcher) {
	u.wanted = w
}

// notifyWanted は、出品した商品を探してますの書き手に知らせる。失敗してもログだけ（出品は成功させる）。
func (u *Usecase) notifyWanted(ctx context.Context, id, sellerID uuid.UUID, f ItemFields) {
	if u.wanted == nil || f.Status != StatusListed || f.Price == nil {
		return
	}
	it := ListedItem{
		ID: id, SellerID: sellerID, Title: f.Title, CategoryCode: f.CategoryCode,
		ColorCode: f.ColorCode, GenderTarget: f.GenderTarget, Price: *f.Price,
	}
	if f.FitHeight != nil {
		lo, hi := f.FitHeight.Min, f.FitHeight.Max
		it.FitHeightMin, it.FitHeightMax = &lo, &hi
	}
	if _, err := u.wanted.NotifyWantedMatches(ctx, it); err != nil {
		slog.WarnContext(ctx, "wanted match notify failed", "err", err, "itemId", id)
	}
}
