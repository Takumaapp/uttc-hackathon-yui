-- transaction モジュールの SQL（取引・評価）。
-- items・item_media・users を読むのは「読み取り専用の JOIN」の例外（architecture.md）。書き込みは transactions・reviews だけ。
-- 商品を sold にするのは item の持ち物なので item.sql の MarkItemSold（同じ DB トランザクションの中で呼ぶ）。

-- name: CreateTransaction :one
-- 購入した瞬間の価格・配送方法を写して残す（あとで商品の価格が変わっても取引の価格は変わらない）。
INSERT INTO transactions (item_id, buyer_id, seller_id, price, shipping_method, payment_method)
VALUES (sqlc.arg(item_id), sqlc.arg(buyer_id), sqlc.arg(seller_id), sqlc.arg(price), sqlc.arg(shipping_method), sqlc.arg(payment_method))
RETURNING id;

-- name: GetTransaction :one
-- 取引 1 件と、画面に出す商品名・サムネイル・相手の名前。
SELECT
    t.id, t.item_id, t.buyer_id, t.seller_id, t.price, t.shipping_method, t.status,
    t.purchased_at, t.shipped_at, t.received_at, t.seller_reviewed_at, t.completed_at,
    t.carrier, t.tracking_number, t.payment_method,
    t.receive_reminder_count, t.last_receive_reminder_at,
    i.title AS item_title, i.status AS item_status, i.listed_at AS item_listed_at,
    -- sqlc はサブクエリが NULL になりうるのを見分けられないので、'' を返す（item.sql と同じ）
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = t.item_id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path,
    b.display_name AS buyer_display_name,
    s.display_name AS seller_display_name,
    b.prefecture AS buyer_prefecture,
    s.prefecture AS seller_prefecture
FROM transactions t
JOIN items i ON i.id = t.item_id
JOIN users b ON b.id = t.buyer_id
JOIN users s ON s.id = t.seller_id
WHERE t.id = sqlc.arg(id);

-- name: ListUserTransactions :many
-- 自分の取引（GET /api/users/me/transactions）。role は buyer か seller、active なら未完了だけ・completed なら完了だけ（NULL なら全部）。
-- 新しい順。cursor は (purchased_at, id)。
SELECT
    t.id, t.item_id, t.buyer_id, t.seller_id, t.price, t.shipping_method, t.status,
    t.purchased_at, t.shipped_at, t.received_at, t.seller_reviewed_at, t.completed_at,
    t.carrier, t.tracking_number, t.payment_method,
    t.receive_reminder_count, t.last_receive_reminder_at,
    i.title AS item_title, i.status AS item_status, i.listed_at AS item_listed_at,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = t.item_id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path,
    b.display_name AS buyer_display_name,
    s.display_name AS seller_display_name,
    b.prefecture AS buyer_prefecture,
    s.prefecture AS seller_prefecture
FROM transactions t
JOIN items i ON i.id = t.item_id
JOIN users b ON b.id = t.buyer_id
JOIN users s ON s.id = t.seller_id
WHERE CASE WHEN sqlc.arg(role)::text = 'buyer' THEN t.buyer_id ELSE t.seller_id END = sqlc.arg(user_id)
  AND (sqlc.narg(completed)::boolean IS NULL OR (t.status = 'completed') = sqlc.narg(completed)::boolean)
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (t.purchased_at, t.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY t.purchased_at DESC, t.id DESC
LIMIT sqlc.arg(row_limit);

-- name: MarkShipped :execrows
-- 発送（出品者）。状態が purchased のときだけ進める。0 行なら、すでに誰かが進めた。
UPDATE transactions
SET status = 'shipped', shipped_at = now()
WHERE id = sqlc.arg(id) AND status = 'purchased';

-- name: MarkReceived :execrows
-- 受け取り ＋ 出品者の評価（買い手）。状態が shipped のときだけ。
UPDATE transactions
SET status = 'received', received_at = now()
WHERE id = sqlc.arg(id) AND status = 'shipped';

-- name: MarkCompleted :execrows
-- 出品者が買い手を評価して取引完了。状態が received のときだけ。
UPDATE transactions
SET status = 'completed', seller_reviewed_at = now(), completed_at = now()
WHERE id = sqlc.arg(id) AND status = 'received';

-- name: CreateReview :one
-- 評価を 1 件入れる。当事者以外・同じ立場の 2 回目は DB の制約で断られる（006 のマイグレーション）。
INSERT INTO reviews (transaction_id, reviewer_id, reviewee_id, reviewer_role, rating, comment)
VALUES (sqlc.arg(transaction_id), sqlc.arg(reviewer_id), sqlc.arg(reviewee_id), sqlc.arg(reviewer_role),
        sqlc.arg(rating), sqlc.arg(comment))
RETURNING id, created_at;

-- name: ListTransactionReviews :many
-- 取引画面に出す評価（古い順）。
SELECT r.id, r.reviewer_id, r.reviewer_role, r.rating, r.comment, r.created_at,
       u.display_name AS reviewer_display_name
FROM reviews r
JOIN users u ON u.id = r.reviewer_id
WHERE r.transaction_id = sqlc.arg(transaction_id)
ORDER BY r.created_at;

-- name: SetTracking :execrows
-- 運送会社と追跡番号を入れる・直す（出品者。発送のあとだけ）。0 行なら、まだ発送されていない。
UPDATE transactions
SET carrier = sqlc.arg(carrier), tracking_number = sqlc.arg(tracking_number)
WHERE id = sqlc.arg(id) AND shipped_at IS NOT NULL;

-- name: LockUserForBalance :one
-- 売上金で払う購入の頭で、買い手の users の行をロックする（同じ人の購入を 1 つずつにして、残高の使いすぎを防ぐ）。
-- 書き込みはしない。トランザクションが終わると外れる。
SELECT id FROM users WHERE id = sqlc.arg(user_id) FOR UPDATE;

-- name: GetBalance :one
-- 売上金 ＝ 完了した自分の売上の合計 − 売上金で払った購入の合計（保存せず、取引から計算する）。手数料は取らない。
SELECT (
    COALESCE((SELECT sum(x.price) FROM transactions x
              WHERE x.seller_id = sqlc.arg(user_id) AND x.status = 'completed'), 0)
  - COALESCE((SELECT sum(x.price) FROM transactions x
              WHERE x.buyer_id = sqlc.arg(user_id) AND x.payment_method = 'balance'), 0)
)::bigint AS balance;

-- name: ListBalanceHistory :many
-- 売上金の出入り（新しい順）。sale は +、purchase は −。
SELECT * FROM (
    SELECT t.id AS transaction_id, 'sale'::text AS kind, t.price::integer AS amount,
           i.title AS item_title, t.completed_at AS happened_at
    FROM transactions t JOIN items i ON i.id = t.item_id
    WHERE t.seller_id = sqlc.arg(user_id) AND t.status = 'completed'
    UNION ALL
    SELECT t.id, 'purchase'::text, t.price::integer, i.title, t.purchased_at
    FROM transactions t JOIN items i ON i.id = t.item_id
    WHERE t.buyer_id = sqlc.arg(user_id) AND t.payment_method = 'balance'
) h
ORDER BY happened_at DESC, transaction_id DESC
LIMIT sqlc.arg(row_limit);

-- name: RemindReceive :one
-- 受け取り評価の催促を 1 回進める（出品者）。条件に合うときだけ更新するので、連打・同時でも 1 回しか通らない
-- （UPDATE は行をロックし、待たされた側は最新の行で条件を見直す）。行がなければ（pgx.ErrNoRows）、条件に合わなかった。
-- 条件：発送済みで未受取・予定の到着時刻（eligible_at）を過ぎている・合計 3 回未満・前回から 24 時間以上。
UPDATE transactions
SET receive_reminder_count = receive_reminder_count + 1,
    last_receive_reminder_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)
  AND status = 'shipped'
  AND receive_reminder_count < sqlc.arg(max_count)::smallint
  AND sqlc.arg(eligible_at)::timestamptz <= sqlc.arg(now)::timestamptz
  AND (last_receive_reminder_at IS NULL
       OR last_receive_reminder_at <= sqlc.arg(now)::timestamptz - make_interval(secs => sqlc.arg(cooldown_secs)::double precision))
RETURNING receive_reminder_count;
