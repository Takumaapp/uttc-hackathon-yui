-- 017_receive_reminder.down.sql（017 の取り消し）

BEGIN;

DELETE FROM notifications WHERE type = 'receive_reminder';
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing',
    'offer_received', 'offer_answered'));

ALTER TABLE transactions
    DROP CONSTRAINT transactions_receive_reminder_consistent,
    DROP CONSTRAINT transactions_receive_reminder_count_range,
    DROP COLUMN last_receive_reminder_at,
    DROP COLUMN receive_reminder_count;

COMMIT;
