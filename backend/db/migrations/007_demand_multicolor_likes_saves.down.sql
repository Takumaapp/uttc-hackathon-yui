-- 007_demand_multicolor_likes_saves.down.sql（007 の取り消し）
-- ※ 色・素材を複数持つ search_events の行は、先頭の 1 つだけを残して 1 列に戻す（情報が減る）。

BEGIN;

DROP TABLE IF EXISTS item_views;
DROP TABLE IF EXISTS item_saves;

DELETE FROM search_keyword_normalizations;
ALTER TABLE search_keyword_normalizations
    DROP COLUMN color_codes,
    DROP COLUMN material_codes,
    ADD COLUMN color_code    text REFERENCES colors (code),
    ADD COLUMN material_code text REFERENCES materials (code);

DROP VIEW demand_material_breakdown_live;
DROP VIEW demand_scores_live;

ALTER TABLE search_events DROP COLUMN source;
DELETE FROM search_events WHERE height_source = 'item';
ALTER TABLE search_events DROP CONSTRAINT search_events_height_source_check;
ALTER TABLE search_events ADD CONSTRAINT search_events_height_source_check
    CHECK (height_source IN ('filter', 'profile'));

DROP TRIGGER search_events_check_codes ON search_events;
DROP FUNCTION check_search_event_codes();

ALTER TABLE search_events
    ADD COLUMN color_code    text REFERENCES colors (code),
    ADD COLUMN material_code text REFERENCES materials (code);
UPDATE search_events SET color_code = color_codes[1], material_code = material_codes[1];
ALTER TABLE search_events
    DROP COLUMN color_codes,
    DROP COLUMN material_codes;

-- 001 と同じビューに戻す
CREATE VIEW demand_scores_live AS
WITH recent AS (
    SELECT
        e.user_id,
        e.category_code,
        e.color_code,
        e.height_bucket,
        e.gender_target,
        e.condition_min,
        CASE
            WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL THEN (e.price_min + e.price_max) / 2
            ELSE COALESCE(e.price_max, e.price_min)
        END AS budget_point,
        w.weight * power(0.5, EXTRACT(EPOCH FROM (now() - e.created_at)) / 86400.0 / 7.0) AS decayed_weight
    FROM search_events e
    JOIN demand_event_weights w ON w.event_type = e.event_type
    WHERE e.created_at >= now() - interval '30 days'
      AND e.category_code IS NOT NULL
),
per_user AS (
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

CREATE VIEW demand_material_breakdown_live AS
SELECT
    category_code,
    color_code,
    height_bucket,
    gender_target,
    material_code,
    count(DISTINCT user_id)::integer AS people_count
FROM search_events
WHERE created_at >= now() - interval '30 days'
  AND category_code IS NOT NULL
GROUP BY category_code, color_code, height_bucket, gender_target, material_code;

COMMIT;
