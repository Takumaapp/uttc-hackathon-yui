package item

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/item/itemdb"
	"github.com/uttc-hackathon/backend/internal/platform/database"
)

// 購入で「商品を売り切れにする」部分。商品（items）の持ち主は item なので、ここに置く。
// transaction の usecase が database.InTx で DB トランザクションを始め、その中から SellTo を呼ぶ
// （architecture.md「書き込みの例外」：商品を sold にするのと取引を作るのを同じトランザクションで行う）。

// 購入できない理由（transaction モジュールが HTTP のエラーに置きかえる）。
var (
	// ErrOwnItem は自分の商品を買おうとした。
	ErrOwnItem = errors.New("cannot buy own item")
	// ErrNotAvailable は売り切れ（すでに誰かが買った）。
	ErrNotAvailable = errors.New("item not available")
)

// SoldItem は売り切れにした商品の、取引に写して残す中身。
type SoldItem struct {
	ID             uuid.UUID
	SellerID       uuid.UUID
	Price          int
	ShippingMethod string
}

// SellTo は商品を buyerID に売ったことにする（listed → sold）。
// context に DB トランザクションが入っていれば（database.InTx の中なら）その中で動く。
// 買えなければ ErrNotFound（ない・非表示・他人のスタンバイ品など見えない商品）、ErrOwnItem、ErrNotAvailable（売り切れ）。
func (r *PostgresRepository) SellTo(ctx context.Context, itemID, buyerID uuid.UUID) (SoldItem, error) {
	q := r.queries(ctx)
	// 「出品中なら sold にする」を 1 本の UPDATE で行う。同時に 2 人が買っても、2 人目は 0 行になる
	row, err := q.MarkItemSold(ctx, itemdb.MarkItemSoldParams{ID: itemID, BuyerID: buyerID})
	if err == nil {
		// listed の商品は価格と配送方法が必ずある（DB の CHECK 制約）
		if row.Price == nil || row.ShippingMethod == nil {
			return SoldItem{}, errors.New("listed item without price or shipping method")
		}
		return SoldItem{ID: row.ID, SellerID: row.SellerID, Price: int(*row.Price), ShippingMethod: *row.ShippingMethod}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return SoldItem{}, err
	}

	// 0 行だった：なぜ買えないのかを見分ける
	st, err := q.GetItemSaleState(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return SoldItem{}, ErrNotFound
	}
	if err != nil {
		return SoldItem{}, err
	}
	return SoldItem{}, whyNotForSale(st.SellerID, st.Status, st.HiddenAt != nil, buyerID)
}

// whyNotForSale は、買えなかった商品の理由を決める（ルールだけなので DB なしでテストできる）。
func whyNotForSale(sellerID uuid.UUID, status string, hidden bool, buyerID uuid.UUID) error {
	switch {
	case hidden:
		return ErrNotFound // 非表示の商品は詳細も 404（存在を見せない）
	case sellerID == buyerID:
		return ErrOwnItem
	case status == StatusSold:
		return ErrNotAvailable
	case status == StatusListed:
		// ここに来るのは、0 行のあとに別の人が出品し直したような、ごくまれな場合だけ
		return ErrNotAvailable
	default:
		// 他人のスタンバイ品・停止中の商品は、詳細と同じく存在を見せない
		return ErrNotFound
	}
}

// queries は、context に DB トランザクションが入っていればそれを使う。
func (r *PostgresRepository) queries(ctx context.Context) *itemdb.Queries {
	if tx, ok := database.TxFromContext(ctx); ok {
		return r.q.WithTx(tx)
	}
	return r.q
}
