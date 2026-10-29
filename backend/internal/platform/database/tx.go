package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// 1 つの DB トランザクションを、モジュールをまたいで使うための道具（architecture.md「書き込みの例外」）。
// 購入では「商品を sold にする（item の持ち物）」と「取引を作る（transaction の持ち物）」を同じトランザクションで行う。
// transaction の usecase が InTx で始め、トランザクションを context に入れて、item の repository を呼ぶ。
// 各 repository は TxFromContext で「いまトランザクションの中か」を見て、中ならそれを使う。

type txKey struct{}

// Beginner はトランザクションを始められるもの（*pgxpool.Pool が満たす）。
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// InTx は fn を 1 つのトランザクションの中で動かす。fn がエラーを返したら全部取り消す。
// fn に渡す context にはトランザクションが入っている。すでにトランザクションの中なら、それをそのまま使う。
func InTx(ctx context.Context, db Beginner, fn func(ctx context.Context) error) error {
	if _, ok := TxFromContext(ctx); ok {
		return fn(ctx)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // Commit のあとの Rollback は何もしない
	if err := fn(context.WithValue(ctx, txKey{}, tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// TxFromContext は InTx が context に入れたトランザクションを取り出す。
func TxFromContext(ctx context.Context) (pgx.Tx, bool) {
	tx, ok := ctx.Value(txKey{}).(pgx.Tx)
	return tx, ok
}
