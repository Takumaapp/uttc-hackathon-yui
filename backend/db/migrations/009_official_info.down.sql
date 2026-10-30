-- 009_official_info.down.sql（009 の取り消し）

BEGIN;

DELETE FROM ai_jobs WHERE job_type = 'official_info';
ALTER TABLE ai_jobs DROP CONSTRAINT ai_jobs_job_type_check;
ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_job_type_check CHECK (job_type IN (
    'listing_draft_photo', 'listing_draft_video', 'search_normalize', 'price_suggestion', 'dm_auto_answer'));

COMMIT;
