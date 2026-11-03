-- 016_price_offers.down.sql（016 の取り消し）

BEGIN;

DELETE FROM notifications WHERE type IN ('offer_received', 'offer_answered');
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing'));

DELETE FROM search_events WHERE event_type = 'price_offer';
DELETE FROM demand_event_weights WHERE event_type = 'price_offer';

DROP TABLE IF EXISTS price_offers;

COMMIT;
