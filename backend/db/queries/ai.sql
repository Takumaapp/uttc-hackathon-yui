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
-- 出品のとき aiJobId が「本人の・成功した下書き」かを確かめるため。
SELECT id, user_id, job_type, status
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
