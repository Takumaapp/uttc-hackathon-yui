-- 018_seeker_offers.down.sql（018 の取り消し）

BEGIN;

DELETE FROM notifications WHERE type = 'seeker_offer';
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing',
    'offer_received', 'offer_answered',
    'receive_reminder'));

DELETE FROM price_offers WHERE direction = 'seller_to_seekers';
DROP INDEX price_offers_send_idx;
ALTER TABLE price_offers DROP CONSTRAINT price_offers_send_id_matches_direction;
ALTER TABLE price_offers DROP COLUMN send_id;
ALTER TABLE price_offers DROP CONSTRAINT price_offers_direction_check;
ALTER TABLE price_offers ADD CONSTRAINT price_offers_direction_check CHECK (direction IN ('buyer_to_seller'));

DROP TABLE seeker_offer_sends;

COMMIT;
