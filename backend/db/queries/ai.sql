-- name: CreateJob :one
-- Gemini を呼ぶ直前に 1 行作る（実行中）。画像そのものは入れず、メディア ID などだけを input に残す。
INSERT INTO ai_jobs (user_id, job_type, status, model, prompt_version, input, started_at)
VALUES (sqlc.narg(user_id), sqlc.arg(job_type), 'running', sqlc.arg(model), sqlc.arg(prompt_version), sqlc.arg(input), now())
RETURNING id;

-- name: FinishJob :exec
-- 終わったら結果（成功・失敗）、トークン数、かかった時間を書く。
UPDATE ai_jobs
SET status        = sqlc.arg(status),
    output        = sqlc.narg(output),
    error_message = sqlc.narg(error_message),
    input_tokens  = sqlc.narg(input_tokens),
    output_tokens = sqlc.narg(output_tokens),
    latency_ms    = sqlc.narg(latency_ms),
    finished_at   = now()
WHERE id = sqlc.arg(id);

-- name: CountRecentJobs :one
-- 使いすぎ防止：その人が、その種類のジョブを since 以降に何回頼んだか（失敗も数える）。
SELECT count(*)::int AS n
FROM ai_jobs
WHERE user_id = sqlc.arg(user_id)
  AND job_type = sqlc.arg(job_type)
  AND created_at >= sqlc.arg(since);

-- name: GetJob :one
-- 出品のとき aiJobId が「本人の・成功した下書き」かを確かめるため。参考価格のジョブは、出品の保存で答え（output）も読む。
SELECT id, user_id, job_type, status, output, finished_at
FROM ai_jobs
WHERE id = sqlc.arg(id);

-- name: GetKeywordNormalization :one
-- キーワードの正規化のキャッシュ（同じキーワードで Gemini を 2 回呼ばないため）。なければ行なし。
SELECT category_code, color_codes, material_codes, gender_target, height_cm, remaining_keyword
FROM search_keyword_normalizations
WHERE keyword_key = sqlc.arg(keyword_key);

-- name: SaveKeywordNormalization :exec
-- 正規化の結果を覚える。同時に同じキーワードが来ても 1 行だけ（先に入れたほうを残す）。
INSERT INTO search_keyword_normalizations
    (keyword_key, category_code, color_codes, material_codes, gender_target, height_cm, remaining_keyword, ai_job_id)
VALUES (sqlc.arg(keyword_key), sqlc.narg(category_code), sqlc.arg(color_codes)::text[], sqlc.arg(material_codes)::text[],
        sqlc.narg(gender_target), sqlc.narg(height_cm), sqlc.arg(remaining_keyword), sqlc.narg(ai_job_id))
ON CONFLICT (keyword_key) DO NOTHING;

-- name: ListCategoryCodesForAI :many
-- 正規化で Gemini に渡す選択肢（子カテゴリだけ）と、ルールの辞書に使う日本語名。マスタは読み取り専用の共通の表。
SELECT code, name_ja FROM categories WHERE parent_code IS NOT NULL ORDER BY sort_order;

-- name: ListColorCodesForAI :many
SELECT code, name_ja FROM colors ORDER BY sort_order;

-- name: ListMaterialCodesForAI :many
SELECT code, name_ja FROM materials ORDER BY sort_order;

-- =========================================================
-- 価格提案（GET /api/items/{itemId}/price-suggestion）。すべて読み取り専用（architecture.md「読み取り専用の JOIN」の例外）。
-- items・likes・item_saves・item_views は item、search_events は demand の持ち物。ai は読むだけで書かない。
-- =========================================================

-- name: GetPriceItem :one
-- 価格提案の対象の商品と、その商品への反応（閲覧は出品者本人を除いた人数・いいね・保存）。
SELECT
    i.id, i.seller_id, i.status, i.title, i.price, i.category_code, c.name_ja AS category_name,
    i.color_code, col.name_ja AS color_name, i.gender_target, i.listed_at, i.hidden_at,
    i.price_negotiation, i.price_negotiation_min,
    (SELECT count(*) FROM item_views v WHERE v.item_id = i.id AND v.user_id <> i.seller_id)::integer AS views,
    (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS likes,
    (SELECT count(*) FROM item_saves s WHERE s.item_id = i.id)::integer AS saves
FROM items i
JOIN categories c    ON c.code = i.category_code
LEFT JOIN colors col ON col.code = i.color_code
WHERE i.id = sqlc.arg(id);

-- name: GetGenreDemandTrend :one
-- このジャンル（同じ子カテゴリ。色はその色か「色の指定なし」、対象は合うもの）を探した人の数
-- （いま＝過去 30 日と、7 日前の時点の 30 日間。見張り・出品の分析と同じ窓）。出品者本人は数えない。
SELECT
    count(DISTINCT e.user_id) FILTER (WHERE e.created_at >= now() - interval '30 days')::integer AS people_now,
    count(DISTINCT e.user_id) FILTER (WHERE e.created_at >= now() - interval '37 days' AND e.created_at < now() - interval '7 days')::integer AS people_prev
FROM search_events e
WHERE e.category_code = sqlc.arg(category_code)
  AND e.created_at >= now() - interval '37 days'
  AND e.user_id <> sqlc.arg(seller_id)
  AND (sqlc.narg(color_code)::text IS NULL OR cardinality(e.color_codes) = 0 OR sqlc.narg(color_code)::text = ANY (e.color_codes))
  AND (e.gender_target IS NULL OR sqlc.arg(gender_target)::text = 'unisex' OR e.gender_target IN (sqlc.arg(gender_target)::text, 'unisex'));

-- name: GetGenreBudget :one
-- 同じジャンルを 30 日以内に価格の条件つきで探した人の「予算の中心」（1 人 1 つの予算＝その人の平均。その中央値）。
-- 予算 = 下限と上限があればまん中、片方だけならその値（需要のビューと同じ決め方）。
WITH budgets AS (
    SELECT e.user_id,
           avg(CASE WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL THEN (e.price_min + e.price_max) / 2
                    ELSE COALESCE(e.price_max, e.price_min) END) AS budget
    FROM search_events e
    WHERE e.category_code = sqlc.arg(category_code)
      AND e.created_at >= now() - interval '30 days'
      AND e.user_id <> sqlc.arg(seller_id)
      AND (e.price_min IS NOT NULL OR e.price_max IS NOT NULL)
      AND (sqlc.narg(color_code)::text IS NULL OR cardinality(e.color_codes) = 0 OR sqlc.narg(color_code)::text = ANY (e.color_codes))
      AND (e.gender_target IS NULL OR sqlc.arg(gender_target)::text = 'unisex' OR e.gender_target IN (sqlc.arg(gender_target)::text, 'unisex'))
    GROUP BY e.user_id
)
SELECT count(*)::integer AS people,
       COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY budget::double precision)), 0)::integer AS median
FROM budgets;

-- name: GetGenreCompetitors :one
-- 同じジャンル（同じ子カテゴリ・同じ色）で出品中のほかの商品の数と、価格の中央値。
SELECT count(*)::integer AS n,
       COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY i.price::double precision)), 0)::integer AS median
FROM items i
WHERE i.status = 'listed' AND i.hidden_at IS NULL
  AND i.category_code = sqlc.arg(category_code)
  AND i.id <> sqlc.arg(item_id)
  AND (sqlc.narg(color_code)::text IS NULL OR i.color_code = sqlc.narg(color_code)::text);

-- name: ListGenreViewTimes :many
-- 同じ子カテゴリの商品が 30 日以内に見られた時刻（日本時間の曜日 1=月〜7=日・時）ごとの人数。おすすめのタイミングに使う。
SELECT EXTRACT(ISODOW FROM v.first_viewed_at AT TIME ZONE 'Asia/Tokyo')::integer AS dow,
       EXTRACT(HOUR FROM v.first_viewed_at AT TIME ZONE 'Asia/Tokyo')::integer AS hour,
       count(*)::integer AS n
FROM item_views v
JOIN items i ON i.id = v.item_id
WHERE i.category_code = sqlc.arg(category_code)
  AND v.first_viewed_at >= now() - interval '30 days'
GROUP BY 1, 2;

-- name: FindCachedJobOutput :one
-- 同じキャッシュのキー（商品・根拠・日付から作る）で、since 以降に成功したジョブの結果。なければ行なし。
SELECT output FROM ai_jobs
WHERE job_type = sqlc.arg(job_type)
  AND status = 'succeeded'
  AND input ->> 'cacheKey' = sqlc.arg(cache_key)::text
  AND created_at >= sqlc.arg(since)
ORDER BY created_at DESC
LIMIT 1;

-- name: CountJobsByTypeSince :one
-- 全員の使いすぎ防止：その種類のジョブを、全員で since 以降に何回頼んだか（失敗も・実行中も数える）。
-- 公式の情報の検索（Google 検索の回数に無料の上限がある）で、1 日の合計を決めた数までにするのに使う。
SELECT count(*)::int AS n
FROM ai_jobs
WHERE job_type = sqlc.arg(job_type)
  AND created_at >= sqlc.arg(since);
