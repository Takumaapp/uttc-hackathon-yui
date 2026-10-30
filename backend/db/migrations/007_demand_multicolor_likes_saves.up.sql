-- 007_demand_multicolor_likes_saves.up.sql
-- 需要の PR（バックエンド）で足すもの。
--
-- 1. 色・素材の複数選択（オーナー決定、requirements.md「試作レビューからの追加」）
--    search_events は「1 回の検索 = 1 行」のまま、color_code / material_code（1 つだけ）を
--    color_codes / material_codes（配列）に置きかえる。
--    - 色を 3 つ選んだ人は、3 つの色のジャンルそれぞれで 1 人に数える（人数は distinct な人）
--    - ただし順位用のスコアは「重み ÷ 選んだ色の数」にする（1 人が色をたくさん選んでも順位を動かしすぎない）
--    - 素材はジャンルの行を分けず、内訳だけに使う（これまでどおり）
--    1 色 1 行にする案より、「1 回の検索 = 1 行」（api-design.md 3 章）を守れて、割り算もビューの 1 か所で済む。
-- 2. search_keyword_normalizations も色・素材を配列にする（「黒と白のスニーカー」など）
-- 3. いいねの出どころ（search_events.source）と、身長を商品から補ったとき（height_source = 'item'）
-- 4. item_saves（商品の保存＝ブックマーク。本人だけに見える）
-- 5. item_views（商品を見た人。同じ人は 1 回。閲覧数の並び替えと、view の需要ログの 1 日 1 回の判定に使う）

BEGIN;

-- ---------------------------------------------------------
-- 1. search_events：色・素材を配列に
-- ---------------------------------------------------------
-- ビューが古い列を使っているので、先に消して最後に作り直す
DROP VIEW demand_material_breakdown_live;
DROP VIEW demand_scores_live;

ALTER TABLE search_events
    ADD COLUMN color_codes    text[] NOT NULL DEFAULT '{}',
    ADD COLUMN material_codes text[] NOT NULL DEFAULT '{}';

UPDATE search_events SET color_codes    = ARRAY[color_code]    WHERE color_code IS NOT NULL;
UPDATE search_events SET material_codes = ARRAY[material_code] WHERE material_code IS NOT NULL;

ALTER TABLE search_events
    DROP COLUMN color_code,
    DROP COLUMN material_code;

-- 選べる色は 17 色・素材は 13 種なので、それより多いのはおかしい
ALTER TABLE search_events
    ADD CONSTRAINT search_events_color_codes_len    CHECK (cardinality(color_codes) <= 17),
    ADD CONSTRAINT search_events_material_codes_len CHECK (cardinality(material_codes) <= 13);

-- 配列の中身には外部キーを付けられないので、トリガーで「マスタにあるコードか」「重複がないか」を確かめる
-- （Go のコードにバグがあっても、ありえない色が需要に入らないように。db-design.md 0 章の方針）
CREATE FUNCTION check_search_event_codes() RETURNS trigger AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM unnest(NEW.color_codes) AS c(code)
               WHERE c.code IS NULL OR NOT EXISTS (SELECT 1 FROM colors WHERE colors.code = c.code)) THEN
        RAISE EXCEPTION 'search_events.color_codes has an unknown color: %', NEW.color_codes
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    IF EXISTS (SELECT 1 FROM unnest(NEW.material_codes) AS m(code)
               WHERE m.code IS NULL OR NOT EXISTS (SELECT 1 FROM materials WHERE materials.code = m.code)) THEN
        RAISE EXCEPTION 'search_events.material_codes has an unknown material: %', NEW.material_codes
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    IF cardinality(NEW.color_codes) <> (SELECT count(DISTINCT c) FROM unnest(NEW.color_codes) AS c)
       OR cardinality(NEW.material_codes) <> (SELECT count(DISTINCT m) FROM unnest(NEW.material_codes) AS m) THEN
        RAISE EXCEPTION 'search_events: duplicated codes' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER search_events_check_codes
    BEFORE INSERT OR UPDATE ON search_events
    FOR EACH ROW EXECUTE FUNCTION check_search_event_codes();

-- 身長を「商品の合う身長の幅のまん中」から補ったとき（いいね・保存で、本人の身長がその商品に合わないとき）は 'item'
ALTER TABLE search_events DROP CONSTRAINT search_events_height_source_check;
ALTER TABLE search_events ADD CONSTRAINT search_events_height_source_check
    CHECK (height_source IN ('filter', 'profile', 'item'));

-- いいね・保存をどの画面から押したか（search 検索結果 / feed 動画フィード / detail 商品詳細）。
-- フィードからの偶然のいいねを分けて分析できるように残す（requirements.md 5 章「いいねの扱い」）
ALTER TABLE search_events ADD COLUMN source text CHECK (source IN ('search', 'feed', 'detail'));

-- ---------------------------------------------------------
-- 需要のビューを作り直す（色ごとに展開し、重みを色の数で割る）
-- ---------------------------------------------------------
CREATE VIEW demand_scores_live AS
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
CREATE VIEW demand_material_breakdown_live AS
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

-- ---------------------------------------------------------
-- 2. search_keyword_normalizations：色・素材を配列に（まだ 1 行も使っていないので移しかえはしない）
-- ---------------------------------------------------------
DELETE FROM search_keyword_normalizations;
ALTER TABLE search_keyword_normalizations
    DROP COLUMN color_code,
    DROP COLUMN material_code,
    ADD COLUMN color_codes    text[] NOT NULL DEFAULT '{}' CHECK (cardinality(color_codes) <= 17),
    ADD COLUMN material_codes text[] NOT NULL DEFAULT '{}' CHECK (cardinality(material_codes) <= 13);

-- ---------------------------------------------------------
-- 4. item_saves（商品の保存。いいねと違い、本人にしか見えない）
-- ---------------------------------------------------------
CREATE TABLE item_saves (
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id    uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, item_id)
);

CREATE INDEX item_saves_user_created_idx ON item_saves (user_id, created_at DESC);

-- ---------------------------------------------------------
-- 5. item_views（商品を見た人。同じ人は 1 行）
-- ---------------------------------------------------------
-- 閲覧数 = この表の行の数（同じ人の繰り返しは 1 回。requirements.md「並び替え」）。
-- last_viewed_at は view の需要ログを「同じ人・同じ商品で 1 日 1 回」にするために使う。
CREATE TABLE item_views (
    item_id         uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    user_id         uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    first_viewed_at timestamptz NOT NULL DEFAULT now(),
    last_viewed_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (item_id, user_id)
);

CREATE INDEX item_views_user_idx ON item_views (user_id);

COMMIT;
