-- 013_reference_price.down.sql（013 の取り消し）

BEGIN;

DELETE FROM ai_jobs WHERE job_type = 'reference_price';
ALTER TABLE ai_jobs DROP CONSTRAINT ai_jobs_job_type_check;
ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_job_type_check CHECK (job_type IN (
    'listing_draft_photo', 'listing_draft_video', 'search_normalize', 'price_suggestion', 'dm_auto_answer',
    'official_info', 'comment_answer', 'comment_moderation'));

ALTER TABLE items
    DROP CONSTRAINT items_reference_price_pair,
    DROP COLUMN reference_price_at,
    DROP COLUMN reference_price_url,
    DROP COLUMN reference_price_source,
    DROP COLUMN reference_price;

COMMIT;
