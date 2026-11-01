-- notification モジュールの SQL（通知）。入れる・既読にする（ほかのモジュールから）と、一覧・未読数・既読（GET/POST /api/notifications）。

-- name: CreateNotification :exec
-- 通知を 1 件入れる。同じ (user_id, type, dedupe_key) がすでにあれば何もしない（同じ通知を 2 回送らない）。
INSERT INTO notifications (user_id, type, title, body, link_path, payload, dedupe_key)
VALUES (sqlc.arg(user_id), sqlc.arg(type), sqlc.arg(title), sqlc.arg(body), sqlc.narg(link_path),
        sqlc.arg(payload), sqlc.narg(dedupe_key))
ON CONFLICT (user_id, type, dedupe_key) DO NOTHING;

-- name: MarkReadByLink :exec
-- user_id の、種類が type で link_path が同じ未読の通知を既読にする（例：DM のスレッドを開いたら、そのスレッドの DM 通知を既読に）。
UPDATE notifications
SET read_at = now()
WHERE user_id = sqlc.arg(user_id) AND type = sqlc.arg(type) AND link_path = sqlc.arg(link_path) AND read_at IS NULL;

-- name: ListNotifications :many
-- 自分（user_id）の通知を新しい順に（GET /api/notifications）。cursor は (created_at, id)。
-- 画面の一言（「○○さんが…」）のために、いまの商品名と相手の表示名を付ける（表示名だけ。ほかの個人情報は出さない）。
--   item_comment / comment_reply：payload.commentId のコメントを書いた人（消されたコメント・AI の回答なら付けない）
--   dm_message：スレッドの相手。dm_escalation：スレッドの買い手
--   transaction / review：link_path（/transactions/{id}）の取引の相手
-- 商品は payload.itemId、なければ取引の商品。payload の ID は形を確かめてから uuid にする（壊れた値でエラーにしない）。
SELECT
    n.id, n.type, n.title, n.body, n.link_path, n.payload, n.dedupe_key, n.read_at, n.created_at,
    COALESCE(i.id::text, '')::text AS item_id,
    COALESCE(i.title, '')::text AS item_title,
    COALESCE(CASE
        WHEN n.type IN ('item_comment', 'comment_reply') THEN cu.display_name
        WHEN n.type = 'dm_message' THEN CASE WHEN d.buyer_id = n.user_id THEN ds.display_name ELSE db.display_name END
        WHEN n.type = 'dm_escalation' THEN db.display_name
        WHEN n.type IN ('transaction', 'review') THEN CASE WHEN t.buyer_id = n.user_id THEN ts.display_name ELSE tb.display_name END
    END, '')::text AS actor_name
FROM notifications n
LEFT JOIN item_comments c
       ON n.type IN ('item_comment', 'comment_reply')
      AND c.id = CASE WHEN n.payload->>'commentId' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                      THEN (n.payload->>'commentId')::uuid END
      AND c.deleted_at IS NULL AND c.author_kind = 'user'
LEFT JOIN users cu ON cu.id = c.author_id
LEFT JOIN dm_threads d
       ON n.type IN ('dm_message', 'dm_escalation')
      AND d.id = CASE WHEN n.payload->>'threadId' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                      THEN (n.payload->>'threadId')::uuid END
LEFT JOIN users db ON db.id = d.buyer_id
LEFT JOIN users ds ON ds.id = d.seller_id
LEFT JOIN transactions t
       ON n.type IN ('transaction', 'review')
      AND t.id = CASE WHEN n.link_path ~ '^/transactions/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                      THEN substring(n.link_path FROM 15)::uuid END
LEFT JOIN users tb ON tb.id = t.buyer_id
LEFT JOIN users ts ON ts.id = t.seller_id
LEFT JOIN items i
       ON i.id = COALESCE(CASE WHEN n.payload->>'itemId' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                               THEN (n.payload->>'itemId')::uuid END, t.item_id)
WHERE n.user_id = sqlc.arg(user_id)
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (n.created_at, n.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY n.created_at DESC, n.id DESC
LIMIT sqlc.arg(row_limit);

-- name: CountUnreadNotifications :one
-- 自分の未読の通知の数（GET /api/notifications/unread-count。部分インデックス notifications_user_unread_idx を使う）。
SELECT count(*)::integer FROM notifications WHERE user_id = sqlc.arg(user_id) AND read_at IS NULL;

-- name: MarkAllNotificationsRead :exec
-- 自分の未読の通知をすべて既読にする（POST /api/notifications/read で ids がないとき）。
UPDATE notifications SET read_at = now() WHERE user_id = sqlc.arg(user_id) AND read_at IS NULL;

-- name: MarkNotificationsReadByIDs :exec
-- 自分の通知のうち ids のものを既読にする。ほかの人の通知の ID は user_id の条件で何もしない（あるかどうかも教えない）。
UPDATE notifications SET read_at = now()
WHERE user_id = sqlc.arg(user_id) AND id = ANY(sqlc.arg(ids)::uuid[]) AND read_at IS NULL;

-- name: CreateNotificationsBatch :execrows
-- 同じ内容の通知を、たくさんの人にまとめて 1 回の SQL で入れる（値下げの通知。2026-11-01）。
-- 見出し（title）だけは人ごとに変えられる（「いいねした…」「保存した…」）。user_ids と titles は同じ長さで同じ順。
-- 同じ (user_id, type, dedupe_key) がすでにあれば、その人の分は入れない。入った件数を返す。
INSERT INTO notifications (user_id, type, title, body, link_path, payload, dedupe_key)
SELECT r.user_id, sqlc.arg(type), r.title, sqlc.arg(body), sqlc.narg(link_path), sqlc.arg(payload), sqlc.narg(dedupe_key)
FROM (SELECT unnest(sqlc.arg(user_ids)::uuid[]) AS user_id, unnest(sqlc.arg(titles)::text[]) AS title) r
ON CONFLICT (user_id, type, dedupe_key) DO NOTHING;

-- name: CreateNotificationsEach :execrows
-- 中身が人ごとに違う通知を、まとめて 1 回の SQL で入れる（探してます・売りどきアラート。2026-11-01）。
-- 配列はどれも同じ長さで同じ順。link_path・dedupe_key は空文字なら NULL。payload は JSON の文字列。
-- 同じ (user_id, type, dedupe_key) がすでにあれば、その人の分は入れない。入った件数を返す。
INSERT INTO notifications (user_id, type, title, body, link_path, payload, dedupe_key)
SELECT r.user_id, sqlc.arg(type), r.title, r.body, NULLIF(r.link_path, ''), r.payload::jsonb, NULLIF(r.dedupe_key, '')
FROM (SELECT unnest(sqlc.arg(user_ids)::uuid[]) AS user_id, unnest(sqlc.arg(titles)::text[]) AS title,
             unnest(sqlc.arg(bodies)::text[]) AS body, unnest(sqlc.arg(link_paths)::text[]) AS link_path,
             unnest(sqlc.arg(payloads)::text[]) AS payload, unnest(sqlc.arg(dedupe_keys)::text[]) AS dedupe_key) r
ON CONFLICT (user_id, type, dedupe_key) DO NOTHING;
