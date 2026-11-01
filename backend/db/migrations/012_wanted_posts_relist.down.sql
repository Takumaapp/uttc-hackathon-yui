-- 012_wanted_posts_relist.down.sql（012 の取り消し）

BEGIN;

DROP INDEX IF EXISTS items_relisted_from_idx;
ALTER TABLE items DROP CONSTRAINT IF EXISTS items_relisted_not_self;
ALTER TABLE items DROP COLUMN IF EXISTS relisted_from_item_id;

DELETE FROM notifications WHERE type IN ('wanted_owner', 'wanted_match', 'sell_timing');
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply'));

DELETE FROM search_events WHERE event_type = 'wanted_post';
DELETE FROM demand_event_weights WHERE event_type = 'wanted_post';

DROP TABLE IF EXISTS wanted_posts;

COMMIT;
