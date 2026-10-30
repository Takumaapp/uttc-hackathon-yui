package item

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
)

// 値下げ交渉の設定と、値下げしたときの通知（段階 2。migration 008）。

// Notifier は通知を入れるもの（notification.Writer）。値下げの通知に使う（依存の向きは item → notification）。
type Notifier interface {
	Notify(ctx context.Context, n notification.New) error
}

// PriceDropRecipient は値下げを知らせる人（いいね・保存した人）。
type PriceDropRecipient struct {
	UserID uuid.UUID
	Saved  bool // 保存した人（いいねだけの人は false）
}

// priceDropReader は値下げの通知の送り先を読むもの（PostgresRepository が満たす）。
// Repository に足すとテストの偽物を全部直す必要があるので、別の小さなインターフェースにしている。
type priceDropReader interface {
	PriceDropRecipients(ctx context.Context, itemID, sellerID uuid.UUID) ([]PriceDropRecipient, error)
}

// UseNotifier は値下げの通知に使う Notifier を渡す（main.go で呼ぶ。nil なら通知しない）。
func (u *Usecase) UseNotifier(n Notifier) {
	u.notifier = n
}

// checkNegotiation は値下げ交渉の設定を確かめる。
//   - priceNegotiation は none か ok
//   - 下限（〇円まで）は ok のときだけ。300〜9,999,999 円で、いまの価格以下
func checkNegotiation(f *ItemFields, errs map[string]string) {
	if !slices.Contains(negotiations, f.PriceNegotiation) {
		errs["priceNegotiation"] = "invalid"
		return
	}
	m := f.PriceNegotiationMin
	if m == nil {
		return
	}
	switch {
	case f.PriceNegotiation == NegotiationNone:
		errs["priceNegotiationMin"] = "not_allowed" // 受け付けないなら下限はいらない
	case *m < minPrice || *m > maxPrice:
		errs["priceNegotiationMin"] = "out_of_range"
	case f.Price != nil && *m > *f.Price:
		errs["priceNegotiationMin"] = "above_price"
	}
}

// notifyPriceDrop は、出品中の商品が値下げされたとき、いいね・保存した人に知らせる（失敗してもログだけ。編集は成功させる）。
// 同じ商品の値下げの通知は、1 人 1 日（日本時間）1 件まで（dedupe_key に日付を入れる）。何度も下げても通知が増えない。
func (u *Usecase) notifyPriceDrop(ctx context.Context, itemID, sellerID uuid.UUID, title string, oldPrice, newPrice int) {
	reader, ok := u.repo.(priceDropReader)
	if u.notifier == nil || !ok {
		return
	}
	recipients, err := reader.PriceDropRecipients(ctx, itemID, sellerID)
	if err != nil {
		slog.WarnContext(ctx, "price drop recipients failed", "err", err, "itemId", itemID)
		return
	}
	day := u.now().In(jst).Format("2006-01-02")
	for _, r := range recipients {
		heading := "いいねした商品が値下げされました"
		if r.Saved {
			heading = "保存した商品が値下げされました"
		}
		err := u.notifier.Notify(ctx, notification.New{
			UserID:    r.UserID,
			Type:      notification.TypePriceDrop,
			Title:     heading,
			Body:      fmt.Sprintf("「%s」が ¥%s → ¥%s になりました", truncateRunes(title, 40), yen(oldPrice), yen(newPrice)),
			LinkPath:  "/items/" + itemID.String(),
			Payload:   map[string]any{"itemId": itemID.String(), "oldPrice": oldPrice, "newPrice": newPrice},
			DedupeKey: "price_drop:" + itemID.String() + ":" + day,
		})
		if err != nil {
			slog.WarnContext(ctx, "price drop notify failed", "err", err, "itemId", itemID)
		}
	}
}

var jst = time.FixedZone("Asia/Tokyo", 9*60*60)

// yen は 9800 → "9,800"。
func yen(n int) string {
	s := fmt.Sprint(n)
	out := []byte{}
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return string(out)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
