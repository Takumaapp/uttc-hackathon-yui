-- 016_price_offers.up.sql
-- 値下げ交渉（買い手 → 出品者の値段の提案。出品者が承認したら、その買い手だけ 48 時間その値段で買える）。
-- requirements.md「値下げ交渉の決定事項」、api-design.md 4.18、db-design.md 1.13。
--
-- 1. price_offers：1 行 ＝ 1 つの提案。同じ人・同じ商品・同じ向きでは 1 行だけ（出し直すと同じ行を上書き＝古い提案は置きかわる）。
--    direction は将来「出品者 → 探している人」の提案を同じ表で持てるようにするための列（いまは buyer_to_seller だけ）。
--    期限切れは行を変えない。approved の行の expires_at を読むときと購入のときに now() と比べる（バックグラウンドの処理は持たない）。
--    status：pending（返事待ち）/ approved（承認。expires_at まで買える）/ declined（お断り）/
--            purchased（この提案の値段で買われた）/ closed（その商品が別の人に買われた・出品が取り下げられたなどで終了）。
-- 2. 需要の行動に price_offer（値下げ交渉、重み 4）を足す。「この値段なら買う」と具体的な値段まで出した、
--    いちばんはっきりした「欲しい」の合図（探してます投稿と同じ重み。同じ人は 1 人として数えるので独り占めはできない）。
-- 3. notifications.type に offer_received（出品者へ）・offer_answered（買い手へ）を足す。

BEGIN;

CREATE TABLE price_offers (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id       uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    direction     text        NOT NULL DEFAULT 'buyer_to_seller' CHECK (direction IN ('buyer_to_seller')),
    buyer_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    seller_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- 提案した時点の商品の価格（半額以上かどうかの基準。あとで商品の価格が変わっても提案の中身は変わらない）
    listing_price integer     NOT NULL CHECK (listing_price BETWEEN 300 AND 9999999),
    price         integer     NOT NULL CHECK (price BETWEEN 300 AND 9999999),
    message       text        NOT NULL DEFAULT '' CHECK (char_length(message) <= 100),
    status        text        NOT NULL DEFAULT 'pending'
                              CHECK (status IN ('pending', 'approved', 'declined', 'purchased', 'closed')),
    responded_at  timestamptz,
    expires_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT price_offers_unique_per_buyer  UNIQUE (item_id, buyer_id, direction),
    CONSTRAINT price_offers_not_self          CHECK (buyer_id <> seller_id),
    -- 出品価格より安く、半額以上
    CONSTRAINT price_offers_below_listing     CHECK (price < listing_price),
    CONSTRAINT price_offers_at_least_half     CHECK (price * 2 >= listing_price),
    -- 承認された提案には期限がある
    CONSTRAINT price_offers_approved_expiry   CHECK (status NOT IN ('approved', 'purchased') OR (expires_at IS NOT NULL AND responded_at IS NOT NULL)),
    CONSTRAINT price_offers_answered_time     CHECK (status <> 'declined' OR responded_at IS NOT NULL)
);

-- 商品ごとの「返事待ちの提案」（出品者の商品詳細・届いた交渉）
CREATE INDEX price_offers_item_pending_idx   ON price_offers (item_id, created_at DESC) WHERE status = 'pending';
-- 出品者の「届いた交渉」（返事待ちの新しい順）
CREATE INDEX price_offers_seller_pending_idx ON price_offers (seller_id, updated_at DESC) WHERE status = 'pending';
-- 買い手の「自分の提案」・購入のときの「この人の承認済みの提案」
CREATE INDEX price_offers_buyer_idx          ON price_offers (buyer_id, item_id);

INSERT INTO demand_event_weights (event_type, weight, description_ja) VALUES
    ('price_offer', 4, '値下げ交渉（値段つきの提案）');

ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing',
    'offer_received', 'offer_answered'));

COMMIT;
