-- 022_demand_people_seekers_only.down.sql（022 の取り消し：007 のビューに戻す。見ただけの人も人数に入る）

CREATE OR REPLACE VIEW demand_scores_live AS
WITH recent AS (
    SELECT
        e.user_id,
        e.category_code,
        col.color_code,
        e.height_bucket,
        e.gender_target,
        e.condition_min,
        CASE
            WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL THEN (e.price_min + e.price_max) / 2
            ELSE COALESCE(e.price_max, e.price_min)
        END AS budget_point,
        -- 重み × 時間の減衰（7日で半分になる）÷ 選んだ色の数（色を選ばなかったら 1）
        w.weight * power(0.5, EXTRACT(EPOCH FROM (now() - e.created_at)) / 86400.0 / 7.0)
            / GREATEST(cardinality(e.color_codes), 1) AS decayed_weight
    FROM search_events e
    JOIN demand_event_weights w ON w.event_type = e.event_type
    -- 色を選ばなかった検索は「色の指定なし」（NULL）の 1 行、選んだら色ごとに 1 行にする
    CROSS JOIN LATERAL unnest(
        CASE WHEN cardinality(e.color_codes) = 0 THEN ARRAY[NULL::text] ELSE e.color_codes END
    ) AS col(color_code)
    WHERE e.created_at >= now() - interval '30 days'
      AND e.category_code IS NOT NULL
),
per_user AS (
    -- 同じ人の繰り返しは 1 人として数える（その人の一番強い行動だけを採用）
    SELECT
        user_id,
        category_code,
        color_code,
        height_bucket,
        gender_target,
        max(decayed_weight)                              AS user_score,
        avg(budget_point)                                AS user_budget,
        mode() WITHIN GROUP (ORDER BY condition_min)     AS user_condition_min
    FROM recent
    GROUP BY user_id, category_code, color_code, height_bucket, gender_target
)
SELECT
    category_code,
    color_code,
    height_bucket,
    gender_target,
    count(*)::integer                                                              AS people_count,
    round(sum(user_score)::numeric, 3)                                             AS score,
    round(percentile_cont(0.5) WITHIN GROUP (ORDER BY user_budget::double precision))::integer AS budget_median,
    mode() WITHIN GROUP (ORDER BY user_condition_min)                              AS condition_min_mode
FROM per_user
GROUP BY category_code, color_code, height_bucket, gender_target;

-- ジャンル（色ごとに展開したもの）の中の素材の内訳。素材を選ばなかった検索は NULL（「素材の指定なし」）。
-- 同じ人が複数の素材で探していれば、それぞれに 1 人ずつ数える（人数は distinct な人）。
CREATE OR REPLACE VIEW demand_material_breakdown_live AS
SELECT
    e.category_code,
    col.color_code,
    e.height_bucket,
    e.gender_target,
    mat.material_code,
    count(DISTINCT e.user_id)::integer AS people_count
FROM search_events e
CROSS JOIN LATERAL unnest(
    CASE WHEN cardinality(e.color_codes) = 0 THEN ARRAY[NULL::text] ELSE e.color_codes END
) AS col(color_code)
CROSS JOIN LATERAL unnest(
    CASE WHEN cardinality(e.material_codes) = 0 THEN ARRAY[NULL::text] ELSE e.material_codes END
) AS mat(material_code)
WHERE e.created_at >= now() - interval '30 days'
  AND e.category_code IS NOT NULL
GROUP BY e.category_code, col.color_code, e.height_bucket, e.gender_target, mat.material_code;
