-- 017_receive_reminder.up.sql
-- 受け取り評価の催促（出品者が「届いていたら受け取り評価をお願いします」と買い手に知らせるボタン）。
-- requirements.md「受け取り評価の催促の決定事項」、api-design.md 4.9、db-design.md 1.12 / 1.11。
--
-- 1. transactions に催促の回数と最後に送った時刻を足す（別の表は作らない。回数と最後の時刻だけで、
--    「24 時間に 1 回」「合計 3 回まで」の両方が決められる）。
--    送るときは「条件つきの UPDATE」1 本で回数を進める（条件に合う行だけ更新される）ので、
--    連打・同時のリクエストでも 1 回しか通らない（usecase の RemindReceive）。
-- 2. notifications.type に receive_reminder（買い手へ）を足す。

BEGIN;

ALTER TABLE transactions
    ADD COLUMN receive_reminder_count   smallint    NOT NULL DEFAULT 0,
    ADD COLUMN last_receive_reminder_at timestamptz,
    ADD CONSTRAINT transactions_receive_reminder_count_range CHECK (receive_reminder_count BETWEEN 0 AND 3),
    ADD CONSTRAINT transactions_receive_reminder_consistent
        CHECK ((receive_reminder_count = 0) = (last_receive_reminder_at IS NULL));

ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing',
    'offer_received', 'offer_answered',
    'receive_reminder'));

COMMIT;
