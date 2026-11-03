-- 018_seeker_offers.up.sql
-- 探している人にオファーを送る（出品者 → 探している人。オーナーの承認ずみの機能）。
-- requirements.md「探している人へのオファーの決定事項」、api-design.md 4.19、db-design.md 1.13 / 1.14。
--
-- 1. seeker_offer_sends：出品者が「探している人」に送った 1 回 ＝ 1 行（値段・届いた人数・送った時刻）。
--    送るときは商品の行をロックして、この表の最新行・件数を読んでから入れる（連打・同時でも 1 回しか通らない。offer の SendSeekerOffer）。
--    届いた人の名前はこの表にも price_offers にも「出品者から見える形」では出さない（人数だけを見せる）。
-- 2. price_offers.direction に seller_to_seekers を足す。送った 1 回の受け取り手 1 人 ＝ 1 行（buyer_id が受け取った人。
--    はじめから approved ＝ すぐ買える。48 時間）。send_id でどの送信の行かを持つ（「そのうち何人が買ったか」を数えるため）。
-- 3. notifications.type に seeker_offer（受け取った人へ。出品者の名前は入れない）を足す。

BEGIN;

CREATE TABLE seeker_offer_sends (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id         uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    seller_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- 送った時点の出品価格と、オファーの値段（出品価格より安く、半額以上。値下げ交渉と同じきまり）
    listing_price   integer     NOT NULL CHECK (listing_price BETWEEN 300 AND 9999999),
    price           integer     NOT NULL CHECK (price BETWEEN 300 AND 9999999),
    message         text        NOT NULL DEFAULT '' CHECK (char_length(message) <= 100),
    -- 届いた人数。3 人（k = 3）以上、100 人まで
    recipient_count integer     NOT NULL CHECK (recipient_count BETWEEN 3 AND 100),
    sent_at         timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT seeker_offer_sends_below_listing CHECK (price < listing_price),
    CONSTRAINT seeker_offer_sends_at_least_half CHECK (price * 2 >= listing_price)
);

-- 商品ごとの送信の履歴（最新が先）・最新の 1 件
CREATE INDEX seeker_offer_sends_item_idx ON seeker_offer_sends (item_id, sent_at DESC);

ALTER TABLE price_offers DROP CONSTRAINT price_offers_direction_check;
ALTER TABLE price_offers ADD CONSTRAINT price_offers_direction_check
    CHECK (direction IN ('buyer_to_seller', 'seller_to_seekers'));

ALTER TABLE price_offers ADD COLUMN send_id uuid REFERENCES seeker_offer_sends (id) ON DELETE CASCADE;
ALTER TABLE price_offers ADD CONSTRAINT price_offers_send_id_matches_direction
    CHECK ((direction = 'seller_to_seekers') = (send_id IS NOT NULL));

-- 送信ごとの「買われた数」を数える
CREATE INDEX price_offers_send_idx ON price_offers (send_id) WHERE send_id IS NOT NULL;

ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing',
    'offer_received', 'offer_answered',
    'receive_reminder',
    'seeker_offer'));

COMMIT;
