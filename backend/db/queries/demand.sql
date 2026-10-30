-- name: LatestSnapshotAt :one
-- いちばん新しい集計回の時刻。1 回も集計していなければ行なし（pgx.ErrNoRows）。
SELECT snapshot_at
FROM demand_snapshots
ORDER BY snapshot_at DESC
LIMIT 1;

-- name: ListSnapshotGenres :many
-- 指定した集計回のランキング（GET /api/demand/rankings）。
-- previousRank のために「24 時間前にいちばん近い回」の同じジャンルの順位もつなぐ（db-design.md 4.5）。
-- people_count は正確な人数。外に出す前に demand usecase で 3 人未満を「少数」に置きかえる。
WITH previous AS (
    SELECT p.snapshot_at
    FROM demand_snapshots p
    WHERE p.snapshot_at < sqlc.arg(snapshot_at)::timestamptz
    ORDER BY abs(EXTRACT(EPOCH FROM (p.snapshot_at - (sqlc.arg(snapshot_at)::timestamptz - interval '24 hours'))))
    LIMIT 1
)
SELECT
    s.rank,
    prev.rank        AS previous_rank,
    s.category_code,
    c.name_ja        AS category_name,
    s.color_code,
    col.name_ja      AS color_name,
    s.height_bucket,
    s.gender_target,
    s.people_count,
    s.budget_median,
    s.condition_min_mode,
    s.material_breakdown
FROM demand_snapshots s
JOIN categories c    ON c.code = s.category_code
LEFT JOIN colors col ON col.code = s.color_code
-- 色・身長・対象は NULL（指定なし）もありうるので、NULL どうしも「同じ」とみなして比べる
LEFT JOIN demand_snapshots prev
       ON prev.snapshot_at = (SELECT snapshot_at FROM previous)
      AND prev.category_code = s.category_code
      AND prev.color_code    IS NOT DISTINCT FROM s.color_code
      AND prev.height_bucket IS NOT DISTINCT FROM s.height_bucket
      AND prev.gender_target IS NOT DISTINCT FROM s.gender_target
WHERE s.snapshot_at = sqlc.arg(snapshot_at)::timestamptz
  -- メンズ・レディースを選んでも、男女兼用（unisex）のジャンルは一緒に出す（/api/items と同じ）
  AND (sqlc.narg(gender)::text IS NULL OR s.gender_target IN (sqlc.narg(gender)::text, 'unisex'))
  -- 親カテゴリ（例: outerwear）を選んだら、その子カテゴリも含める
  AND (sqlc.narg(category)::text IS NULL
       OR s.category_code = sqlc.narg(category)::text
       OR c.parent_code = sqlc.narg(category)::text)
ORDER BY s.rank
LIMIT sqlc.arg(row_limit)::integer;

-- name: ListLiveGenres :many
-- まだ 1 回も集計していないとき用。ビューから直接計算する（重いので普段は使わない）。
-- 順位の付け方は RefreshDemandSnapshot と同じ。順位は絞り込む前の全体でつける
-- （そのため、順位をつける部分を FROM の中のサブクエリにして、絞り込みは外側で行う）。
WITH breakdown AS (
    SELECT
        b.category_code, b.color_code, b.height_bucket, b.gender_target,
        jsonb_object_agg(COALESCE(b.material_code, 'none'), b.people_count) AS material_breakdown
    FROM demand_material_breakdown_live b
    GROUP BY b.category_code, b.color_code, b.height_bucket, b.gender_target
)
SELECT
    r.rank,
    c.code          AS category_code,
    c.name_ja       AS category_name,
    r.color_code,
    col.name_ja     AS color_name,
    r.height_bucket,
    r.gender_target,
    r.people_count,
    r.budget_median,
    r.condition_min_mode,
    COALESCE(bd.material_breakdown, '{}'::jsonb)::jsonb AS material_breakdown
FROM (
    SELECT
        d.*,
        row_number() OVER (ORDER BY d.score DESC, d.people_count DESC, d.category_code)::integer AS rank
    FROM demand_scores_live d
) r
JOIN categories c    ON c.code = r.category_code
LEFT JOIN colors col ON col.code = r.color_code
LEFT JOIN breakdown bd
       ON bd.category_code = r.category_code
      AND bd.color_code    IS NOT DISTINCT FROM r.color_code
      AND bd.height_bucket IS NOT DISTINCT FROM r.height_bucket
      AND bd.gender_target IS NOT DISTINCT FROM r.gender_target
WHERE (sqlc.narg(gender)::text IS NULL OR r.gender_target IN (sqlc.narg(gender)::text, 'unisex'))
  AND (sqlc.narg(category)::text IS NULL
       OR r.category_code = sqlc.narg(category)::text
       OR c.parent_code = sqlc.narg(category)::text)
ORDER BY r.rank
LIMIT sqlc.arg(row_limit)::integer;

-- name: RefreshDemandSnapshot :execrows
-- 今の需要（ビュー）に順位をつけて demand_snapshots に書き写す（db-design.md 4.4）。
-- INSERT ... SELECT の 1 文なので、途中で失敗しても半端な回は残らない。
-- 素材の内訳は {"leather": 3, "suede": 1, "none": 2} の形（"none" = 素材の指定なし）。
WITH breakdown AS (
    SELECT
        b.category_code, b.color_code, b.height_bucket, b.gender_target,
        jsonb_object_agg(COALESCE(b.material_code, 'none'), b.people_count) AS material_breakdown
    FROM demand_material_breakdown_live b
    GROUP BY b.category_code, b.color_code, b.height_bucket, b.gender_target
)
INSERT INTO demand_snapshots
    (snapshot_at, rank, category_code, color_code, height_bucket, gender_target,
     people_count, score, budget_median, condition_min_mode, material_breakdown)
SELECT
    sqlc.arg(snapshot_at)::timestamptz,
    row_number() OVER (ORDER BY d.score DESC, d.people_count DESC, d.category_code),
    d.category_code, d.color_code, d.height_bucket, d.gender_target,
    d.people_count, d.score, d.budget_median, d.condition_min_mode,
    COALESCE(bd.material_breakdown, '{}'::jsonb)
FROM demand_scores_live d
LEFT JOIN breakdown bd
       ON bd.category_code = d.category_code
      AND bd.color_code    IS NOT DISTINCT FROM d.color_code
      AND bd.height_bucket IS NOT DISTINCT FROM d.height_bucket
      AND bd.gender_target IS NOT DISTINCT FROM d.gender_target;

-- name: DeleteSnapshotsBefore :execrows
-- 古い集計回を消す（35 日より前。db-design.md 5 章）。
DELETE FROM demand_snapshots
WHERE snapshot_at < sqlc.arg(before)::timestamptz;

-- name: ListMaterials :many
-- 素材の内訳に日本語名をつけるためのマスタ。
SELECT code, name_ja
FROM materials
ORDER BY sort_order;

-- =========================================================
-- 需要ログの記録（search_events。api-design.md 3 章）
-- =========================================================

-- name: InsertSearchEvent :exec
-- 需要ログを 1 行入れる。色・素材は配列（複数選択。重みを色の数で割るのはビュー demand_scores_live）。
INSERT INTO search_events (
    user_id, event_type, category_code, color_codes, material_codes,
    height_bucket, height_source, gender_target, condition_min, price_min, price_max,
    raw_keyword, result_count, item_id, source
) VALUES (
    sqlc.arg(user_id), sqlc.arg(event_type), sqlc.narg(category_code),
    sqlc.arg(color_codes)::text[], sqlc.arg(material_codes)::text[],
    sqlc.narg(height_bucket), sqlc.narg(height_source), sqlc.narg(gender_target),
    sqlc.narg(condition_min), sqlc.narg(price_min), sqlc.narg(price_max),
    sqlc.narg(raw_keyword), sqlc.narg(result_count), sqlc.narg(item_id), sqlc.narg(source)
);

-- name: HasGenreAffinity :one
-- フィードからのいいねを需要に数えてよいか（requirements.md 5 章「いいねの扱い」の簡単な版）：
-- 同じ人が since 以降に、同じカテゴリ・同じ色の「別の」商品に、いいね・保存・詳細の閲覧をしていれば true。
-- likes / item_saves / item_views は item の表なので、読み取り専用の JOIN の例外（architecture.md）。
SELECT (
    EXISTS (SELECT 1 FROM likes l JOIN items i ON i.id = l.item_id
            WHERE l.user_id = sqlc.arg(user_id) AND l.item_id <> sqlc.arg(item_id)
              AND l.created_at >= sqlc.arg(since)::timestamptz
              AND i.category_code = sqlc.arg(category_code)
              AND i.color_code IS NOT DISTINCT FROM sqlc.narg(color_code)::text)
    OR EXISTS (SELECT 1 FROM item_saves s JOIN items i ON i.id = s.item_id
               WHERE s.user_id = sqlc.arg(user_id) AND s.item_id <> sqlc.arg(item_id)
                 AND s.created_at >= sqlc.arg(since)::timestamptz
                 AND i.category_code = sqlc.arg(category_code)
                 AND i.color_code IS NOT DISTINCT FROM sqlc.narg(color_code)::text)
    OR EXISTS (SELECT 1 FROM item_views v JOIN items i ON i.id = v.item_id
               WHERE v.user_id = sqlc.arg(user_id) AND v.item_id <> sqlc.arg(item_id)
                 AND v.last_viewed_at >= sqlc.arg(since)::timestamptz
                 AND i.category_code = sqlc.arg(category_code)
                 AND i.color_code IS NOT DISTINCT FROM sqlc.narg(color_code)::text)
)::boolean AS has_affinity;

-- =========================================================
-- 急上昇・持っていそうな物（api-design.md 4.7）
-- =========================================================

-- name: SnapshotNear :one
-- target にいちばん近い集計回（from〜to の範囲の中だけ）。急上昇の「比べる前の回」を探す。なければ行なし。
SELECT s.snapshot_at
FROM (SELECT DISTINCT snapshot_at FROM demand_snapshots
      WHERE snapshot_at BETWEEN sqlc.arg(from_at)::timestamptz AND sqlc.arg(to_at)::timestamptz) s
ORDER BY abs(EXTRACT(EPOCH FROM (s.snapshot_at - sqlc.arg(target)::timestamptz)))
LIMIT 1;

-- name: ListStandbyItemsForGenre :many
-- 「持っていそうな物」に添える、本人のスタンバイ品（同じカテゴリ・色。色の指定がないジャンルなら色は問わない）。
-- items は item の表なので、読み取り専用の JOIN の例外（architecture.md）。
SELECT id, title
FROM items
WHERE seller_id = sqlc.arg(seller_id)
  AND status = 'standby'
  AND hidden_at IS NULL
  AND category_code = sqlc.arg(category_code)
  AND (sqlc.narg(color_code)::text IS NULL OR color_code = sqlc.narg(color_code)::text)
ORDER BY created_at DESC
LIMIT 3;
