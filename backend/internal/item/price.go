package item

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// 値下げ交渉の設定と、値下げしたときの通知（段階 2。migration 008。2026-11-01 にまとめて 1 回の SQL で入れる形に）。

// Notifier は通知を入れるもの（notification.Writer）。値下げの通知に使う（依存の向きは item → notification）。
type Notifier interface {
	NotifyMany(ctx context.Context, b notification.Batch) (int, error)
}

// PriceDropRecipient は値下げを知らせる人（いいね・保存した人）。
type PriceDropRecipient struct {
	UserID uuid.UUID
	Saved  bool // 保存した人（いいねだけの人は false）
}

// priceDropReader は値下げの通知の送り先を読むもの（PostgresRepository が満たす）。
// Repository に足すとテストの偽物を全部直す必要があるので、別の小さなインターフェースにしている。
type priceDropReader interface {
	// PriceDropRecipients はいいね・保存した人（出品者は除く）を、多くても limit 人まで返す。
	PriceDropRecipients(ctx context.Context, itemID, sellerID uuid.UUID, limit int) ([]PriceDropRecipient, error)
	// PriceDropAudience はいいね・保存した人の数（出品者は除く）。
	PriceDropAudience(ctx context.Context, itemID, sellerID uuid.UUID) (int, error)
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

// maxPriceDropRecipients は 1 回の値下げで通知を送る人数の上限（保存した人 → 新しくいいね・保存した人 を先に）。
// 人気の商品で通知の INSERT が重くなりすぎないように。ハッカソンの規模ではまず届かない。
const maxPriceDropRecipients = 500

// shouldNotifyPriceDrop は、編集の前後を見て「値下げの通知を出すか」を決める。
// 出品中のまま、価格が下がったときだけ（値上げ・同じ価格・スタンバイとの行き来では出さない）。
func shouldNotifyPriceDrop(oldStatus, newStatus string, oldPrice, newPrice *int) bool {
	return oldPrice != nil && newPrice != nil && *newPrice < *oldPrice &&
		oldStatus == StatusListed && newStatus == StatusListed
}

// priceDropDedupeKey は値下げの通知の重複よけ。同じ商品・同じ新しい価格への値下げは 1 人 1 件まで
// （下げる → 戻す → また同じ価格に下げる、をくり返しても通知が増えない。もっと下げたらまた届く）。
func priceDropDedupeKey(itemID uuid.UUID, newPrice int) string {
	return fmt.Sprintf("price_drop:%s:%d", itemID, newPrice)
}

// notifyPriceDrop は、出品中の商品が値下げされたとき、いいね・保存した人（出品者は除く）に知らせる。
// 編集のリクエストの中で同期的に、1 回の SQL でまとめて入れる（Cloud Run は返事のあと CPU が絞られるので、
// 返事のあとに goroutine で送ることはしない）。失敗してもログだけ（編集は成功させる）。
func (u *Usecase) notifyPriceDrop(ctx context.Context, itemID, sellerID uuid.UUID, title string, oldPrice, newPrice int) {
	reader, ok := u.repo.(priceDropReader)
	if u.notifier == nil || !ok {
		return
	}
	recipients, err := reader.PriceDropRecipients(ctx, itemID, sellerID, maxPriceDropRecipients)
	if err != nil {
		slog.WarnContext(ctx, "price drop recipients failed", "err", err, "itemId", itemID)
		return
	}
	batch := notification.Batch{
		Type:      notification.TypePriceDrop,
		Body:      fmt.Sprintf("「%s」が ¥%s → ¥%s になりました", truncateRunes(title, 40), yen(oldPrice), yen(newPrice)),
		LinkPath:  "/items/" + itemID.String(),
		Payload:   map[string]any{"itemId": itemID.String(), "oldPrice": oldPrice, "newPrice": newPrice},
		DedupeKey: priceDropDedupeKey(itemID, newPrice),
	}
	for _, r := range recipients {
		if r.UserID == sellerID { // SQL でも除いているが、念のため
			continue
		}
		heading := "いいねした商品が値下げされました"
		if r.Saved {
			heading = "保存した商品が値下げされました"
		}
		batch.Recipients = append(batch.Recipients, notification.Recipient{UserID: r.UserID, Title: heading})
	}
	if _, err := u.notifier.NotifyMany(ctx, batch); err != nil {
		slog.WarnContext(ctx, "price drop notify failed", "err", err, "itemId", itemID)
	}
}

// priceDropAudienceLabel は、出品者本人の編集画面に出す「値下げすると、いいね・保存した ○人にお知らせが届きます」の人数の言葉。
// 3 人未満は「少数」、0 人なら nil（文を出さない）。言葉にするのは demand.SeekerLabel と同じ決まり（k = 3）。
func (u *Usecase) priceDropAudienceLabel(ctx context.Context, itemID, sellerID uuid.UUID) *string {
	reader, ok := u.repo.(priceDropReader)
	if !ok {
		return nil
	}
	n, err := reader.PriceDropAudience(ctx, itemID, sellerID)
	if err != nil {
		slog.WarnContext(ctx, "price drop audience failed", "err", err, "itemId", itemID)
		return nil
	}
	return demand.SeekerLabel(n)
}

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
