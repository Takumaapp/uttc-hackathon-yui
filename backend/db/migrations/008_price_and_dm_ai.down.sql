-- 008_price_and_dm_ai.down.sql（008 の取り消し）

BEGIN;

DELETE FROM notifications WHERE type IN ('price_drop', 'dm_escalation');
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match', 'transaction', 'dm_message', 'review'));

DROP INDEX IF EXISTS ai_jobs_cache_key_idx;
DELETE FROM ai_jobs WHERE job_type IN ('price_suggestion', 'dm_auto_answer');
ALTER TABLE ai_jobs DROP CONSTRAINT ai_jobs_job_type_check;
ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_job_type_check CHECK (job_type IN (
    'listing_draft_photo', 'listing_draft_video', 'search_normalize'));

DELETE FROM dm_messages WHERE sender_kind = 'ai';
ALTER TABLE dm_messages
    DROP CONSTRAINT IF EXISTS dm_messages_escalated_ai_only,
    DROP COLUMN IF EXISTS escalated_at,
    DROP COLUMN IF EXISTS sender_kind;

ALTER TABLE items
    DROP CONSTRAINT IF EXISTS items_negotiation_min_only_ok,
    DROP COLUMN IF EXISTS price_negotiation_min,
    DROP COLUMN IF EXISTS price_negotiation;

COMMIT;
