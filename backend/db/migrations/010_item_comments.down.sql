-- 010_item_comments.down.sql（010 の取り消し）

BEGIN;

DELETE FROM search_events WHERE event_type = 'comment';
DELETE FROM demand_event_weights WHERE event_type = 'comment';

DELETE FROM notifications WHERE type IN ('item_comment', 'comment_reply');
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation'));

DROP TABLE IF EXISTS item_comment_likes;
DROP TABLE IF EXISTS item_comment_reports;
DROP TABLE IF EXISTS item_comments;

DELETE FROM ai_jobs WHERE job_type IN ('comment_answer', 'comment_moderation');
ALTER TABLE ai_jobs DROP CONSTRAINT ai_jobs_job_type_check;
ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_job_type_check CHECK (job_type IN (
    'listing_draft_photo', 'listing_draft_video', 'search_normalize', 'price_suggestion', 'dm_auto_answer',
    'official_info'));

COMMIT;
