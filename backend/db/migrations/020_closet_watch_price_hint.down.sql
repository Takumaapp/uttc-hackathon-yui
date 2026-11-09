-- 020_closet_watch_price_hint.down.sql（020 の取り消し）

BEGIN;

DELETE FROM notifications WHERE type IN ('closet_watch', 'price_hint');
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing',
    'offer_received', 'offer_answered',
    'receive_reminder',
    'seeker_offer'));

DROP INDEX notifications_demand_alert_idx;
DROP TABLE price_hint_dismissals;
DROP TABLE closet_watches;

COMMIT;
