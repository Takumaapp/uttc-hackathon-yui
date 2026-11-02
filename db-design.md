

## 追記（2026-11-02）：支払い方法と売上金（migration 015_payment_methods）

- `transactions.payment_method`（text、NOT NULL、既定 `'mock'`）：CHECK は `mock` / `card` / `konbini` / `balance`。既存の行は `mock` のまま。新しい購入は `card` / `konbini` / `balance` のどれか（入力が省略か `mock` なら `card`）。
- 売上金は保存しない。取引から計算する（`GetBalance`）。出入りの履歴は `ListBalanceHistory`（完了した売上と売上金払いの購入を UNION ALL）。
- 売上金払いの購入：`LockUserForBalance`（`SELECT ... FROM users WHERE id = $1 FOR UPDATE`。書き込みはしない）→ 商品を sold に → 残高を計算 → 足りなければ `INSUFFICIENT_BALANCE` でロールバック → 取引を作る。本物の DB のテスト（`TestConcurrentBalancePurchaseDB`）で、残高 1,500 円・1,000 円の商品 5 つの同時購入が 1 つだけ通ることを確かめている。
- 新しい索引：`transactions_balance_buyer_idx`（`buyer_id`、`WHERE payment_method = 'balance'`）。down では索引と列を落とす（`015_payment_methods.down.sql`）。
- 本番への適用：自動デプロイの前に、または代わりに、本番のマイグレーションのスクリプトを実行する（コードが新しい列を読むので、先に）。

