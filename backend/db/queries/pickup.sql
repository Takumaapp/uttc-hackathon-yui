-- name: ListThemeItems :many
-- ホームのピックアップの 1 行に出す商品の候補（GET /api/home/pickups）。
-- 出品中・非表示でない・見ている本人の商品ではないものを、新しい順に最大 row_limit 件。
-- 並べ替え（探している人の多い順）は demand の数え方を使うので Go 側で行う（ここは新しさで候補を絞るだけ）。
-- カテゴリは必須（親カテゴリなら子カテゴリも含める。検索と同じ）。色・対象・身長・価格は NULL なら使わない。
-- 対象はメンズ・レディースを選んでも男女兼用は一緒に出す。身長は demand の当てはまり方（±2cm）と同じ。
SELECT
    i.id, i.title, i.price, i.brand, i.category_code, c.name_ja AS category_name, c.parent_code,
    i.listed_at,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = i.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM items i
JOIN categories c ON c.code = i.category_code
WHERE i.status = 'listed'
  AND i.hidden_at IS NULL
  AND (sqlc.narg(viewer_id)::uuid IS NULL OR i.seller_id <> sqlc.narg(viewer_id)::uuid)
  AND (i.category_code = sqlc.arg(category)::text OR c.parent_code = sqlc.arg(category)::text)
  AND (sqlc.narg(color)::text IS NULL OR i.color_code = sqlc.narg(color)::text)
  AND (sqlc.narg(gender)::text IS NULL OR i.gender_target IN (sqlc.narg(gender)::text, 'unisex'))
  AND (sqlc.narg(height)::smallint IS NULL OR i.fit_height_min IS NULL
       OR sqlc.narg(height)::smallint BETWEEN i.fit_height_min - 2 AND i.fit_height_max + 2)
  AND (sqlc.narg(price_min)::integer IS NULL OR i.price >= sqlc.narg(price_min)::integer)
  AND (sqlc.narg(price_max)::integer IS NULL OR i.price <= sqlc.narg(price_max)::integer)
ORDER BY i.listed_at DESC, i.id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListActivePromoted :many
-- 掲載中の商品（PR 枠）。期限内・出品中・非表示でない・見ている本人の商品ではないものだけ。
-- どの行に出すか（テーマのカテゴリに合うか）は Go 側で category_code・parent_code を見て決める。
SELECT
    i.id, i.title, i.price, i.brand, i.category_code, c.name_ja AS category_name, c.parent_code,
    i.listed_at,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = i.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM item_promotions p
JOIN items i ON i.id = p.item_id
JOIN categories c ON c.code = i.category_code
WHERE p.ends_at > now()
  AND i.status = 'listed'
  AND i.hidden_at IS NULL
  AND (sqlc.narg(viewer_id)::uuid IS NULL OR i.seller_id <> sqlc.narg(viewer_id)::uuid)
ORDER BY p.started_at, i.id
LIMIT sqlc.arg(row_limit);

-- name: ListPersonalPicks :many
-- 「あなたの好みに近いアイテム」（ログイン中だけ）。本人が過去 60 日にいいね・保存・閲覧した商品（種）に似た、
-- 出品中の他人の商品を、似ている点数の高い順に。似ている点数は ListSimilarItems（商品詳細の「似た商品」）と同じ決まり：
--   同じカテゴリ 4（兄弟のカテゴリなら 2）／同じ色 2／同じブランド 2／対象が同じか男女兼用 1／合う身長の幅が重なる 1／価格が ±40% 以内 1
-- 種の重みは 保存 3・いいね 2・閲覧 1（同じ商品を複数した場合は大きいほう）。種ごとの点数に重みをかけて合計する。
-- 種は新しい順に最大 12 件。種そのもの・見ている本人の商品は出さない。点数は min_score 以上だけ。
WITH seeds AS (
    SELECT item_id, max(w)::integer AS w, max(at) AS at
    FROM (
        SELECT s.item_id, 3 AS w, s.created_at AS at FROM item_saves s
         WHERE s.user_id = sqlc.arg(user_id)::uuid AND s.created_at >= now() - interval '60 days'
        UNION ALL
        SELECT l.item_id, 2, l.created_at FROM likes l
         WHERE l.user_id = sqlc.arg(user_id)::uuid AND l.created_at >= now() - interval '60 days'
        UNION ALL
        SELECT v.item_id, 1, v.last_viewed_at FROM item_views v
         WHERE v.user_id = sqlc.arg(user_id)::uuid AND v.last_viewed_at >= now() - interval '60 days'
    ) t
    GROUP BY item_id
    ORDER BY max(at) DESC
    LIMIT 12
),
x AS (
    SELECT i.id, sd.w, i.category_code, c.parent_code, i.color_code, i.gender_target,
           i.fit_height_min, i.fit_height_max, NULLIF(lower(btrim(i.brand)), '') AS brand, i.price
    FROM seeds sd
    JOIN items i ON i.id = sd.item_id
    JOIN categories c ON c.code = i.category_code
),
scored AS (
    SELECT
        i.id, i.title, i.price, i.brand, i.category_code, cc.name_ja AS category_name, cc.parent_code, i.listed_at,
        sum(x.w * (
            CASE WHEN i.category_code = x.category_code THEN 4 ELSE 2 END
            + CASE WHEN i.color_code IS NOT NULL AND i.color_code = x.color_code THEN 2 ELSE 0 END
            + CASE WHEN x.brand IS NOT NULL AND lower(btrim(i.brand)) = x.brand THEN 2 ELSE 0 END
            + CASE WHEN i.gender_target = x.gender_target OR i.gender_target = 'unisex' OR x.gender_target = 'unisex'
                   THEN 1 ELSE 0 END
            + CASE WHEN i.fit_height_min IS NOT NULL AND x.fit_height_min IS NOT NULL
                        AND i.fit_height_min <= x.fit_height_max AND x.fit_height_min <= i.fit_height_max
                   THEN 1 ELSE 0 END
            + CASE WHEN x.price IS NOT NULL AND i.price BETWEEN x.price * 0.6 AND x.price * 1.4 THEN 1 ELSE 0 END
        ))::integer AS score
    FROM items i
    JOIN categories cc ON cc.code = i.category_code
    JOIN x ON i.category_code = x.category_code
           OR (x.parent_code IS NOT NULL AND cc.parent_code = x.parent_code)
    WHERE i.status = 'listed'
      AND i.hidden_at IS NULL
      AND i.seller_id <> sqlc.arg(user_id)::uuid
      AND i.id NOT IN (SELECT id FROM x)
    GROUP BY i.id, cc.name_ja, cc.parent_code
)
SELECT
    s.id, s.title, s.price, s.brand, s.category_code, s.category_name, s.parent_code, s.listed_at,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = s.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM scored s
WHERE s.score >= sqlc.arg(min_score)::integer
ORDER BY s.score DESC, s.listed_at DESC, s.id DESC
LIMIT sqlc.arg(row_limit);

-- name: GetPromotionTarget :one
-- 掲載ボタンの前の確認：商品の持ち主・状態（見つからなければ no rows）。
SELECT id, seller_id, status, (hidden_at IS NOT NULL)::boolean AS hidden
FROM items
WHERE id = sqlc.arg(item_id)::uuid;

-- name: GetPromotion :one
-- 商品の掲載の行（期限が切れていても返す。掲載中かは ends_at と今を比べる）。
SELECT item_id, seller_id, started_at, ends_at
FROM item_promotions
WHERE item_id = sqlc.arg(item_id)::uuid;

-- name: CountActivePromotions :one
-- 出品者の掲載中の数（期限内・出品中・非表示でない）。上限（3 件）の表示に使う。
SELECT count(*)::integer
FROM item_promotions p
JOIN items i ON i.id = p.item_id
WHERE p.seller_id = sqlc.arg(seller_id)::uuid
  AND p.ends_at > now()
  AND i.status = 'listed'
  AND i.hidden_at IS NULL;

-- name: StartPromotion :one
-- 掲載を始める（days 日）。まだ行がなければ作り、期限が切れた行なら作り直す。掲載中の行があれば何もしない（行を返さない）。
-- 上限は 1 本の SQL の中で見る（数えてから入れる間に別のリクエストが入っても、ほぼ超えないように）。
INSERT INTO item_promotions (item_id, seller_id, started_at, ends_at)
SELECT sqlc.arg(item_id)::uuid, sqlc.arg(seller_id)::uuid, now(), now() + make_interval(days => sqlc.arg(days)::integer)
WHERE (SELECT count(*) FROM item_promotions p JOIN items i ON i.id = p.item_id
       WHERE p.seller_id = sqlc.arg(seller_id)::uuid AND p.ends_at > now()
         AND i.status = 'listed' AND i.hidden_at IS NULL) < sqlc.arg(max_active)::integer
ON CONFLICT (item_id) DO UPDATE
    SET started_at = now(), ends_at = now() + make_interval(days => sqlc.arg(days)::integer)
    WHERE item_promotions.ends_at <= now()
RETURNING item_id, seller_id, started_at, ends_at;

-- name: StopPromotion :execrows
-- 掲載をやめる（行を消す）。
DELETE FROM item_promotions
WHERE item_id = sqlc.arg(item_id)::uuid AND seller_id = sqlc.arg(seller_id)::uuid;
