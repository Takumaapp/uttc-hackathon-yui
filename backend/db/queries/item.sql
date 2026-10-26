-- name: SearchItems :many
-- 商品の検索・一覧（GET /api/items）。
-- 絞り込みは「パラメータが NULL ならその条件は使わない」形にして、1 本の SQL にまとめている。
-- 並び替えも CASE で切り替える（並び替えごとに SQL を分けると、同じ絞り込みを 4 回書くことになるため）。
WITH matched AS (
    SELECT
        i.id,
        i.title,
        i.price,
        i.status,
        i.listed_at,
        (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS like_count,
        EXISTS (
            SELECT 1 FROM item_media m WHERE m.item_id = i.id AND m.media_type = 'video'
        ) AS has_video
    FROM items i
    WHERE (i.status = 'listed' OR (sqlc.arg(include_sold)::boolean AND i.status = 'sold'))
      -- 親カテゴリ（例: outerwear）を選んだら、その子カテゴリ（jacket, coat …）も含める
      AND (sqlc.narg(category)::text IS NULL
           OR i.category_code = sqlc.narg(category)::text
           OR i.category_code IN (SELECT c.code FROM categories c WHERE c.parent_code = sqlc.narg(category)::text))
      AND (sqlc.narg(color)::text IS NULL OR i.color_code = sqlc.narg(color)::text)
      AND (sqlc.narg(size)::text IS NULL OR lower(i.size_label) = lower(sqlc.narg(size)::text))
      AND (sqlc.narg(height)::smallint IS NULL
           OR sqlc.narg(height)::smallint BETWEEN i.fit_height_min AND i.fit_height_max)
      -- メンズ・レディースを選んでも、男女兼用（unisex）は着られるので一緒に出す
      AND (sqlc.narg(gender)::text IS NULL OR i.gender_target IN (sqlc.narg(gender)::text, 'unisex'))
      -- 素材は複数選べる（例: レザーかスウェード）。どれか 1 つに当てはまれば出す。
      -- 素材を選んだときは、素材が登録されていない（NULL の）商品は出ない。
      AND (sqlc.narg(materials)::text[] IS NULL OR i.material_code = ANY (sqlc.narg(materials)::text[]))
      -- 状態は数字が小さいほど良い。「3 以上に良い」= condition <= 3
      AND (sqlc.narg(condition_min)::smallint IS NULL OR i.condition <= sqlc.narg(condition_min)::smallint)
      AND (sqlc.narg(price_min)::integer IS NULL OR i.price >= sqlc.narg(price_min)::integer)
      AND (sqlc.narg(price_max)::integer IS NULL OR i.price <= sqlc.narg(price_max)::integer)
      -- keyword は Go 側で % と _ を無効化（エスケープ）してから渡す
      AND (sqlc.narg(keyword)::text IS NULL
           OR i.title ILIKE '%' || sqlc.narg(keyword)::text || '%'
           OR i.brand ILIKE '%' || sqlc.narg(keyword)::text || '%')
)
SELECT
    m.id,
    m.title,
    m.price,
    m.status,
    m.listed_at,
    m.like_count,
    m.has_video,
    (SELECT count(*) FROM matched)::integer AS total_count
FROM matched m
-- 続きの読み込み（keyset 方式）：前のページの最後の行より「後ろ」の行だけを取る。
-- OFFSET と違い、ページが深くなっても遅くならず、途中で新着が入っても行がずれない。
WHERE sqlc.narg(cursor_id)::uuid IS NULL
   OR (sqlc.arg(sort)::text = 'new'
       AND (m.listed_at, m.id) < (sqlc.narg(cursor_listed_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'price_asc'
       AND (m.price, m.id) > (sqlc.narg(cursor_price)::integer, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'price_desc'
       AND (m.price, m.id) < (sqlc.narg(cursor_price)::integer, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'likes'
       AND (m.like_count, m.id) < (sqlc.narg(cursor_likes)::integer, sqlc.narg(cursor_id)::uuid))
-- 選ばれていない並び替えの CASE は NULL になり、並び順に影響しない。
-- 最後の id は「同じ価格・同じ時刻」の行の順番を毎回同じにするため（keyset 方式に必要）。
ORDER BY
    CASE WHEN sqlc.arg(sort)::text = 'price_asc'  THEN m.price END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'price_asc'  THEN m.id END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'price_desc' THEN m.price END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'likes'      THEN m.like_count END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'new'        THEN m.listed_at END DESC,
    m.id DESC
LIMIT sqlc.arg(row_limit)::integer;
