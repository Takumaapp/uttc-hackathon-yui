package realtime

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ListenPostgres は channel を LISTEN して、NOTIFY が来るたびに onNotify を呼ぶ（Hub.UseListener に渡す）。
// プールの接続は使わず専用の接続を 1 本つなぐ（プールの枠を取らない）。ctx が終わる・つながらなくなると返る
// （つなぎ直しは Hub の runListener がする）。PgBouncer のトランザクションモードでは LISTEN が使えないので、直接つなぐ URL を使うこと。
func ListenPostgres(databaseURL, channel string) func(ctx context.Context, onNotify func()) error {
	return func(ctx context.Context, onNotify func()) error {
		conn, err := pgx.Connect(ctx, databaseURL)
		if err != nil {
			return fmt.Errorf("connect: %w", err)
		}
		defer func() { _ = conn.Close(context.Background()) }()
		if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
			return fmt.Errorf("listen: %w", err)
		}
		for {
			if _, err := conn.WaitForNotification(ctx); err != nil {
				return err
			}
			onNotify()
		}
	}
}
