-- demo_unseed.sql
-- demo_seed.sql で入れたデモのデータを、きれいに消す。本物のユーザー・商品は消さない。
-- 消すもの：固定の ID を持つデモのユーザー（de000000-0000-4000-8000-…）・デモの商品（de000000-0000-4000-9000-…）と、
--   それにぶら下がるもの（写真の行・ピックアップの掲載・いいね・保存・閲覧・コメント・値下げ提案・通知・需要ログ）、
--   デモの商品に本物のユーザーが始めた DM・購入（取引・評価）、目印（マイクロ秒 777777）の付いた demand_snapshots。
-- バケットの demo/ の写真は消さない（消すときは gcloud storage rm -r gs://<バケット>/demo/ を自分で実行）。
--
--   psql -h 127.0.0.1 -p 6543 -U app -d fleamarket -v ON_ERROR_STOP=1 -f demo_unseed.sql

BEGIN;

DELETE FROM demand_snapshots WHERE (extract(microseconds FROM snapshot_at))::bigint % 1000000 = 777777;

-- 取引・DM は商品とユーザーへの外部キーが（CASCADE なしで）付いているので、先に消す
DELETE FROM reviews
 WHERE transaction_id IN (SELECT id FROM transactions
                           WHERE item_id::text LIKE 'de000000-0000-4000-9000-%'
                              OR buyer_id::text LIKE 'de000000-0000-4000-8000-%'
                              OR seller_id::text LIKE 'de000000-0000-4000-8000-%');
DELETE FROM transactions
 WHERE item_id::text LIKE 'de000000-0000-4000-9000-%'
    OR buyer_id::text LIKE 'de000000-0000-4000-8000-%'
    OR seller_id::text LIKE 'de000000-0000-4000-8000-%';
DELETE FROM dm_threads  -- dm_messages は一緒に消える
 WHERE item_id::text LIKE 'de000000-0000-4000-9000-%'
    OR buyer_id::text LIKE 'de000000-0000-4000-8000-%'
    OR seller_id::text LIKE 'de000000-0000-4000-8000-%';

-- ピックアップの掲載（デモの商品のぶら下がり。商品を消すと一緒に消えるが、はっきりさせるため先に消す）
DELETE FROM item_promotions WHERE item_id::text LIKE 'de000000-0000-4000-9000-%';

-- 商品を消すと、写真・いいね・保存・閲覧・コメント・値下げ提案は一緒に消える
DELETE FROM items WHERE id::text LIKE 'de000000-0000-4000-9000-%';
-- ユーザーを消すと、需要ログ・通知・保存した検索などが一緒に消える
DELETE FROM users WHERE id::text LIKE 'de000000-0000-4000-8000-%';

COMMIT;
