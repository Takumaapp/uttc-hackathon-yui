-- 009_official_info.up.sql
-- 出品のときの「公式の情報をAIで調べる」（Gemini ＋ Google 検索）で足すもの。
--
-- ai_jobs.job_type に official_info を足す。呼んだ記録（入力・答え・使った検索の言葉・かかった時間）を残し、
-- 「1 人 1 時間 10 回まで」「全員で 1 日 30 回まで」の回数もこの行で数える
-- （全員の回数は、001 で作った索引 ai_jobs_type_created_idx (job_type, created_at DESC) で数えられる）。

BEGIN;

ALTER TABLE ai_jobs DROP CONSTRAINT ai_jobs_job_type_check;
ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_job_type_check CHECK (job_type IN (
    'listing_draft_photo', 'listing_draft_video', 'search_normalize', 'price_suggestion', 'dm_auto_answer',
    'official_info'));

COMMIT;
