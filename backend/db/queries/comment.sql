-- comment モジュールの SQL（公開の「質問・コメント」。item_comments・item_comment_reports の持ち主は comment）。
-- items・マスタ・users は読み取り専用の JOIN の例外（architecture.md「モジュール同士のきまり」4）。

-- name: GetCommentItem :one
-- コメントの前に読む商品：見せてよいか（出品者・状態・非表示）、AI が答えてよい材料（商品そのもののデータだけ。
-- DM の GetItemForAIAnswer と同じ項目）、需要ログに使うジャンル。
SELECT i.id, i.seller_id, i.status, i.hidden_at, i.title, i.description, i.price, i.condition, i.size_label, i.brand,
       i.shipping_method, i.gender_target, i.fit_height_min, i.fit_height_max, i.price_negotiation, i.price_negotiation_min,
       i.category_code, i.color_code, i.material_code,
       c.name_ja AS category_name, col.name_ja AS color_name, mat.name_ja AS material_name
FROM items i
JOIN categories c       ON c.code = i.category_code
LEFT JOIN colors col    ON col.code = i.color_code
LEFT JOIN materials mat ON mat.code = i.material_code
WHERE i.id = sqlc.arg(id);

-- name: CountRecentCommentsByAuthor :one
-- その人が since 以降に書いたコメントの数（1 人 1 時間の上限。消したものも数える）。
SELECT count(*)::int FROM item_comments
WHERE author_id = sqlc.arg(author_id) AND created_at >= sqlc.arg(since);

-- name: CreateComment :one
INSERT INTO item_comments (item_id, parent_id, author_kind, author_id, body, ai_job_id)
VALUES (sqlc.arg(item_id), sqlc.narg(parent_id), sqlc.arg(author_kind), sqlc.narg(author_id), sqlc.arg(body), sqlc.narg(ai_job_id))
RETURNING id, created_at;

-- name: GetComment :one
-- コメント 1 件（消したものも返す。見せてよいかは usecase が決める）。
SELECT ic.id, ic.item_id, ic.parent_id, ic.author_kind, ic.author_id, ic.body, ic.deleted_at, ic.created_at,
       COALESCE(u.display_name, '')::text AS author_name
FROM item_comments ic
LEFT JOIN users u ON u.id = ic.author_id
WHERE ic.id = sqlc.arg(id);

-- name: SoftDeleteComment :exec
UPDATE item_comments SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: SoftDeleteAIReplies :exec
-- 質問を消したら、その質問への AI の回答も消す（質問のない AI の回答だけが残らないように）。
UPDATE item_comments SET deleted_at = now()
WHERE parent_id = sqlc.arg(parent_id) AND author_kind = 'ai' AND deleted_at IS NULL;

-- name: ListTopComments :many
-- 商品の質問（いちばん上の段）を新しい順に。消したものは、消していない返信が残っているときだけ出す
-- （画面は「削除されたコメント」と出す）。続きは (created_at, id) の keyset。
SELECT ic.id, ic.author_kind, ic.author_id, ic.body, ic.deleted_at, ic.created_at,
       COALESCE(u.display_name, '')::text AS author_name,
       (SELECT count(*) FROM item_comment_likes l WHERE l.comment_id = ic.id)::integer AS like_count,
       EXISTS (SELECT 1 FROM item_comment_likes l WHERE l.comment_id = ic.id AND l.user_id = sqlc.narg(viewer_id)::uuid) AS liked_by_me
FROM item_comments ic
LEFT JOIN users u ON u.id = ic.author_id
WHERE ic.item_id = sqlc.arg(item_id) AND ic.parent_id IS NULL
  AND (ic.deleted_at IS NULL OR EXISTS (
        SELECT 1 FROM item_comments r WHERE r.parent_id = ic.id AND r.deleted_at IS NULL))
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (ic.created_at, ic.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY ic.created_at DESC, ic.id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListReplies :many
-- 質問への返信（消していないものだけ）を古い順に。1 回でそのページの質問の分をまとめて読む。
SELECT ic.id, ic.parent_id, ic.author_kind, ic.author_id, ic.body, ic.created_at,
       COALESCE(u.display_name, '')::text AS author_name,
       (SELECT count(*) FROM item_comment_likes l WHERE l.comment_id = ic.id)::integer AS like_count,
       EXISTS (SELECT 1 FROM item_comment_likes l WHERE l.comment_id = ic.id AND l.user_id = sqlc.narg(viewer_id)::uuid) AS liked_by_me
FROM item_comments ic
LEFT JOIN users u ON u.id = ic.author_id
WHERE ic.parent_id = ANY(sqlc.arg(parent_ids)::uuid[]) AND ic.deleted_at IS NULL
ORDER BY ic.created_at, ic.id;

-- name: CountComments :one
-- 画面の「質問・コメント（N）」と動画フィードの「質問」ボタンの N：人が書いた・消していないコメント（質問 ＋ 返信）の数。
-- AI の回答は数えない（item.sql の ListVideoFeed の comment_count と同じ数え方）。
SELECT count(*)::int FROM item_comments WHERE item_id = sqlc.arg(item_id) AND deleted_at IS NULL AND author_kind = 'user';

-- name: AddCommentReport :exec
-- 通報する。同じ人・同じコメントは 1 回だけ（2 回目は何もしない）。
INSERT INTO item_comment_reports (comment_id, reporter_id, reason)
VALUES (sqlc.arg(comment_id), sqlc.arg(reporter_id), sqlc.narg(reason))
ON CONFLICT (comment_id, reporter_id) DO NOTHING;

-- name: AddCommentLike :execrows
-- コメントにいいねする。すでにいいね済みなら何もしない（0 行。何度呼んでも 1 回分）。需要ログには書かない。
INSERT INTO item_comment_likes (comment_id, user_id)
VALUES (sqlc.arg(comment_id), sqlc.arg(user_id))
ON CONFLICT (comment_id, user_id) DO NOTHING;

-- name: RemoveCommentLike :exec
DELETE FROM item_comment_likes WHERE comment_id = sqlc.arg(comment_id) AND user_id = sqlc.arg(user_id);

-- name: CountCommentLikes :one
SELECT count(*)::int FROM item_comment_likes WHERE comment_id = sqlc.arg(comment_id);
