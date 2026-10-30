-- dm モジュールの SQL（DM のスレッドとメッセージ）。
-- items・item_media・users・transactions を読むのは「読み取り専用の JOIN」の例外（architecture.md）。書き込みは dm_threads・dm_messages だけ。

-- name: GetItemForDM :one
-- DM を始める前に商品を確かめる。visible は「見ている人（viewer_id）がこの商品を見てよいか」：
-- 出品中（非表示でない）か、売り切れで自分がその取引の買い手。スタンバイ・停止中・非表示・他人に売れた商品は false。
SELECT
    i.seller_id,
    (
        (i.status = 'listed' AND i.hidden_at IS NULL)
        OR (i.status = 'sold' AND EXISTS (
                SELECT 1 FROM transactions t WHERE t.item_id = i.id AND t.buyer_id = sqlc.arg(viewer_id)))
    )::boolean AS visible
FROM items i
WHERE i.id = sqlc.arg(id);

-- name: FindThreadID :one
-- この商品・この買い手のスレッド（UNIQUE (item_id, buyer_id) なので 1 つだけ）。
SELECT id FROM dm_threads WHERE item_id = sqlc.arg(item_id) AND buyer_id = sqlc.arg(buyer_id);

-- name: CreateThread :one
-- スレッドを作る。同時に 2 回押されて先に作られていたら何もしない（行が返らない → FindThreadID で読む）。
INSERT INTO dm_threads (item_id, buyer_id, seller_id)
VALUES (sqlc.arg(item_id), sqlc.arg(buyer_id), sqlc.arg(seller_id))
ON CONFLICT (item_id, buyer_id) DO NOTHING
RETURNING id;

-- name: GetThread :one
-- スレッド 1 件を viewer_id から見た形で（未読数・最後のメッセージ）。ListThreads と同じ列。
SELECT
    d.id, d.item_id, d.buyer_id, d.seller_id, d.buyer_last_read_at, d.seller_last_read_at, d.last_message_at,
    i.title AS item_title, i.price AS item_price, i.status AS item_status, i.listed_at AS item_listed_at,
    -- sqlc はサブクエリが NULL になりうるのを見分けられないので、'' などを返す（item.sql と同じ）
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = d.item_id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path,
    b.display_name AS buyer_display_name,
    s.display_name AS seller_display_name,
    COALESCE((SELECT lm.body FROM dm_messages lm WHERE lm.thread_id = d.id
              ORDER BY lm.created_at DESC, lm.id DESC LIMIT 1), '')::text AS last_message_body,
    COALESCE((SELECT lm.sender_id = sqlc.arg(viewer_id) AND lm.sender_kind = 'user' FROM dm_messages lm WHERE lm.thread_id = d.id
              ORDER BY lm.created_at DESC, lm.id DESC LIMIT 1), false)::boolean AS last_message_mine,
    -- 未読数：相手のメッセージのうち、自分が最後に読んだ時刻より新しいもの
    (SELECT count(*) FROM dm_messages um
     WHERE um.thread_id = d.id AND um.sender_id <> sqlc.arg(viewer_id)
       AND um.created_at > COALESCE(CASE WHEN d.buyer_id = sqlc.arg(viewer_id) THEN d.buyer_last_read_at
                                         ELSE d.seller_last_read_at END, '-infinity'::timestamptz))::integer AS unread_count
FROM dm_threads d
JOIN items i ON i.id = d.item_id
JOIN users b ON b.id = d.buyer_id
JOIN users s ON s.id = d.seller_id
WHERE d.id = sqlc.arg(id);

-- name: ListThreads :many
-- 自分（viewer_id）が買い手か出品者のスレッド（GET /api/users/me/dm-threads）。item_id を渡すとその商品だけ。
-- 最後のメッセージの新しい順。cursor は (last_message_at, id)。
SELECT
    d.id, d.item_id, d.buyer_id, d.seller_id, d.buyer_last_read_at, d.seller_last_read_at, d.last_message_at,
    i.title AS item_title, i.price AS item_price, i.status AS item_status, i.listed_at AS item_listed_at,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = d.item_id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path,
    b.display_name AS buyer_display_name,
    s.display_name AS seller_display_name,
    COALESCE((SELECT lm.body FROM dm_messages lm WHERE lm.thread_id = d.id
              ORDER BY lm.created_at DESC, lm.id DESC LIMIT 1), '')::text AS last_message_body,
    COALESCE((SELECT lm.sender_id = sqlc.arg(viewer_id) AND lm.sender_kind = 'user' FROM dm_messages lm WHERE lm.thread_id = d.id
              ORDER BY lm.created_at DESC, lm.id DESC LIMIT 1), false)::boolean AS last_message_mine,
    (SELECT count(*) FROM dm_messages um
     WHERE um.thread_id = d.id AND um.sender_id <> sqlc.arg(viewer_id)
       AND um.created_at > COALESCE(CASE WHEN d.buyer_id = sqlc.arg(viewer_id) THEN d.buyer_last_read_at
                                         ELSE d.seller_last_read_at END, '-infinity'::timestamptz))::integer AS unread_count
FROM dm_threads d
JOIN items i ON i.id = d.item_id
JOIN users b ON b.id = d.buyer_id
JOIN users s ON s.id = d.seller_id
WHERE (d.buyer_id = sqlc.arg(viewer_id) OR d.seller_id = sqlc.arg(viewer_id))
  AND (sqlc.narg(item_id)::uuid IS NULL OR d.item_id = sqlc.narg(item_id)::uuid)
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (d.last_message_at, d.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY d.last_message_at DESC, d.id DESC
LIMIT sqlc.arg(row_limit);

-- name: CreateMessage :one
-- メッセージを 1 件入れる。created_at は clock_timestamp()（DB トランザクションの開始時刻ではなく、入れた瞬間の時刻）。
INSERT INTO dm_messages (thread_id, sender_id, body, created_at)
VALUES (sqlc.arg(thread_id), sqlc.arg(sender_id), sqlc.arg(body), clock_timestamp())
RETURNING id, sender_id, body, created_at, sender_kind, escalated_at;

-- name: TouchThread :exec
-- メッセージを送ったあと：一覧の並び順（last_message_at）を進め、送った人は「ここまで読んだ」にする。
UPDATE dm_threads
SET last_message_at     = sqlc.arg(at),
    buyer_last_read_at  = CASE WHEN buyer_id = sqlc.arg(sender_id) THEN sqlc.arg(at) ELSE buyer_last_read_at END,
    seller_last_read_at = CASE WHEN seller_id = sqlc.arg(sender_id) THEN sqlc.arg(at) ELSE seller_last_read_at END
WHERE id = sqlc.arg(id);

-- name: MarkThreadRead :exec
-- 既読（POST /api/dm-threads/{threadId}/read）。reader_id の側の *_last_read_at を今にする（戻すことはしない）。
UPDATE dm_threads
SET buyer_last_read_at  = CASE WHEN buyer_id = sqlc.arg(reader_id)
                               THEN GREATEST(COALESCE(buyer_last_read_at, '-infinity'::timestamptz), clock_timestamp())
                               ELSE buyer_last_read_at END,
    seller_last_read_at = CASE WHEN seller_id = sqlc.arg(reader_id)
                               THEN GREATEST(COALESCE(seller_last_read_at, '-infinity'::timestamptz), clock_timestamp())
                               ELSE seller_last_read_at END
WHERE id = sqlc.arg(id);

-- name: GetMessageTime :one
-- 一覧の続き（before / after）の目印のメッセージの時刻。そのスレッドのメッセージでなければ行なし。
SELECT created_at FROM dm_messages WHERE id = sqlc.arg(id) AND thread_id = sqlc.arg(thread_id);

-- name: ListMessagesBefore :many
-- 新しい順に row_limit 件（cursor を渡すとそれより古いもの）。画面に出すときは usecase が古い順に並べ直す。
SELECT id, sender_id, body, created_at, sender_kind, escalated_at FROM dm_messages
WHERE thread_id = sqlc.arg(thread_id)
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListMessagesAfter :many
-- cursor より新しいものを古い順に row_limit 件（画面の定期的な読み込み・ポーリング用）。
SELECT id, sender_id, body, created_at, sender_kind, escalated_at FROM dm_messages
WHERE thread_id = sqlc.arg(thread_id)
  AND (created_at, id) > (sqlc.arg(cursor_at)::timestamptz, sqlc.arg(cursor_id)::uuid)
ORDER BY created_at, id
LIMIT sqlc.arg(row_limit);

-- =========================================================
-- AI の自動回答（008）
-- =========================================================

-- name: CreateAIMessage :one
-- AI の自動回答を入れる。sender_id は出品者（出品者の代わりに説明文から答えたもの）、sender_kind = 'ai'。
-- 出品者の既読の時刻は進めない（買い手の質問を出品者が読んだことにはしない）。
INSERT INTO dm_messages (thread_id, sender_id, body, sender_kind, created_at)
VALUES (sqlc.arg(thread_id), sqlc.arg(sender_id), sqlc.arg(body), 'ai', clock_timestamp())
RETURNING id, sender_id, body, created_at, sender_kind, escalated_at;

-- name: TouchThreadTime :exec
-- AI の自動回答のあと：一覧の並び順（last_message_at）だけ進める（既読の時刻は変えない）。
UPDATE dm_threads SET last_message_at = GREATEST(last_message_at, sqlc.arg(at)) WHERE id = sqlc.arg(id);

-- name: GetThreadMessage :one
-- スレッドのメッセージ 1 件（「出品者本人にも聞く」の対象を確かめる）。そのスレッドになければ行なし。
SELECT id, sender_id, body, created_at, sender_kind, escalated_at FROM dm_messages
WHERE id = sqlc.arg(id) AND thread_id = sqlc.arg(thread_id);

-- name: EscalateAIMessage :one
-- 「出品者本人にも聞く」：AI のメッセージに escalated_at を入れる（2 回目以降は最初の時刻のまま）。
UPDATE dm_messages SET escalated_at = COALESCE(escalated_at, clock_timestamp())
WHERE id = sqlc.arg(id) AND thread_id = sqlc.arg(thread_id) AND sender_kind = 'ai'
RETURNING id, sender_id, body, created_at, sender_kind, escalated_at;

-- name: GetItemForAIAnswer :one
-- AI が答えてよい材料：商品そのもののデータだけ（読み取り専用の JOIN の例外。items とマスタは item の持ち物）。
SELECT i.title, i.description, i.status, i.price, i.condition, i.size_label, i.brand, i.shipping_method, i.gender_target,
       i.fit_height_min, i.fit_height_max, i.price_negotiation, i.price_negotiation_min,
       c.name_ja AS category_name, col.name_ja AS color_name, mat.name_ja AS material_name
FROM items i
JOIN categories c       ON c.code = i.category_code
LEFT JOIN colors col    ON col.code = i.color_code
LEFT JOIN materials mat ON mat.code = i.material_code
WHERE i.id = sqlc.arg(id);
