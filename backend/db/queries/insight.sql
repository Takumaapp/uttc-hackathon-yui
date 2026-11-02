-- =========================================================
-- 出品の分析（出品者ダッシュボード。2026-11-02、オーナー承認）
-- items・item_views・likes・item_saves・item_media は別のモジュールの表なので、読み取り専用の JOIN の例外（architecture.md）。
-- 出すのは「日ごとの数」だけ。誰が見た・いいねしたかは SQL の外に出さない。
-- =========================================================

-- name: ListInsightItems :many
-- 出品中の自分の商品（新しい順。多くても 50 件）。非表示（005）は出さない。
SELECT
    i.id, i.title, i.price, i.status, i.listed_at,
    i.category_code, i.color_code, i.gender_target, i.fit_height_min, i.fit_height_max, i.reference_price,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = i.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM items i
WHERE i.seller_id = sqlc.arg(seller_id)
  AND i.status = 'listed'
  AND i.hidden_at IS NULL
ORDER BY i.listed_at DESC, i.id
LIMIT 50;

-- name: GetInsightItem :one
-- 自分の商品 1 件（出品中か売り切れ）。他人の商品・スタンバイ・非表示は行なし（→ 404。他人には存在を教えない）。
SELECT
    i.id, i.title, i.price, i.status, i.listed_at,
    i.category_code, i.color_code, i.gender_target, i.fit_height_min, i.fit_height_max, i.reference_price,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = i.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM items i
WHERE i.id = sqlc.arg(item_id)
  AND i.seller_id = sqlc.arg(seller_id)
  AND i.status IN ('listed', 'sold')
  AND i.hidden_at IS NULL;

-- name: ListInsightDailyCounts :many
-- 商品ごと・種類ごと・日ごと（日本時間）の数。1 回の SQL で、商品の数だけ SQL を投げない。
--   view : item_views.first_viewed_at（はじめて見た日。同じ人の 2 回目以降は数えない＝閲覧数と同じ数え方。
--          動画フィードだけで見た行も first_viewed_at は本物の時刻なので数える。'-infinity' なのは last_viewed_at だけ）
--   like : likes.created_at
--   save : item_saves.created_at
-- 出品者本人の閲覧は数えない。インデックス：item_views の主キー (item_id, user_id)、likes_item_idx、item_saves_item_idx。
SELECT item_id, kind::text AS kind, day::text AS day, n::integer AS n
FROM (
    SELECT v.item_id, 'view' AS kind, to_char(v.first_viewed_at AT TIME ZONE 'Asia/Tokyo', 'YYYY-MM-DD') AS day, count(*) AS n
    FROM item_views v
    WHERE v.item_id = ANY (sqlc.arg(item_ids)::uuid[])
      AND v.first_viewed_at >= sqlc.arg(since)::timestamptz
      AND v.user_id <> sqlc.arg(seller_id)::uuid
    GROUP BY v.item_id, 3
    UNION ALL
    SELECT l.item_id, 'like', to_char(l.created_at AT TIME ZONE 'Asia/Tokyo', 'YYYY-MM-DD'), count(*)
    FROM likes l
    WHERE l.item_id = ANY (sqlc.arg(item_ids)::uuid[])
      AND l.created_at >= sqlc.arg(since)::timestamptz
      AND l.user_id <> sqlc.arg(seller_id)::uuid
    GROUP BY l.item_id, 3
    UNION ALL
    SELECT s.item_id, 'save', to_char(s.created_at AT TIME ZONE 'Asia/Tokyo', 'YYYY-MM-DD'), count(*)
    FROM item_saves s
    WHERE s.item_id = ANY (sqlc.arg(item_ids)::uuid[])
      AND s.created_at >= sqlc.arg(since)::timestamptz
      AND s.user_id <> sqlc.arg(seller_id)::uuid
    GROUP BY s.item_id, 3
) t;
