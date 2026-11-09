-- 020_closet_watch_price_hint.up.sql
-- 需要チェックの「見張り」と、出品者への「値下げ提案」（2026-11-08。requirements.md「見張りと値下げ提案の決定事項」、
-- api-design.md 4.20 / 4.21、db-design.md 1.15 / 1.16）。
--
-- 1. closet_watches：「売りどきが来たら知らせて」で保存した条件（持ち主・カテゴリ・色・対象・身長・写真・AI の題名）。
--    表の持ち主は demand（探している人の数え方と同じ SQL で、人数の増えを見るため）。1 人 20 件まで（usecase で止める）。
--    写真は item_media の行を指す（まだ商品に紐づかない pending のまま残す。掃除のジョブは、この表が指すメディアを消さない）。
--    last_alerted_at は売りどきの知らせを最後に入れた時刻（同じ見張りは 14 日に 1 回）。
-- 2. price_hint_dismissals：出品者が「このままにする」を押した商品（14 日は提案を出さない・知らせない）。
-- 3. notifications.type に closet_watch（見張りの売りどき）と price_hint（値下げ提案）を足す。

BEGIN;

CREATE TABLE closet_watches (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category_code   text        NOT NULL REFERENCES categories (code),
    color_code      text        REFERENCES colors (code),
    gender_target   text        NOT NULL CHECK (gender_target IN ('mens', 'womens', 'unisex')),
    -- 合う身長の幅（items.fit_height_min / max と同じ。身長の指定がなければ両方 NULL）
    fit_height_min  smallint    CHECK (fit_height_min BETWEEN 100 AND 230),
    fit_height_max  smallint    CHECK (fit_height_max BETWEEN 100 AND 230),
    -- チェックでアップロードした写真（サムネイルと出品への引き継ぎに使う）。メディアが消えても見張りは残す
    media_id        uuid        REFERENCES item_media (id) ON DELETE SET NULL,
    title           text        CHECK (char_length(title) <= 100),
    -- 保存した時点の探している人（その人だけに見せる。3 人未満は画面では「少数」）
    people_at_save  integer     NOT NULL DEFAULT 0 CHECK (people_at_save >= 0),
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_alerted_at timestamptz,

    CONSTRAINT closet_watches_fit_height_pair CHECK ((fit_height_min IS NULL) = (fit_height_max IS NULL)),
    CONSTRAINT closet_watches_fit_height_order CHECK (fit_height_min IS NULL OR fit_height_min <= fit_height_max)
);

CREATE INDEX closet_watches_user_idx ON closet_watches (user_id, created_at DESC);
-- 同じ写真で 2 回保存しない
CREATE UNIQUE INDEX closet_watches_user_media_uq ON closet_watches (user_id, media_id) WHERE media_id IS NOT NULL;
-- 15 分ごとのジョブが、見張りを古い通知順に読む
CREATE INDEX closet_watches_alert_idx ON closet_watches (last_alerted_at NULLS FIRST);

CREATE TABLE price_hint_dismissals (
    item_id      uuid        PRIMARY KEY REFERENCES items (id) ON DELETE CASCADE,
    dismissed_at timestamptz NOT NULL DEFAULT now()
);

-- 1 日 1 件の上限と 14 日に 1 回の確認で、通知の種類 × 作成時刻を見る
CREATE INDEX notifications_demand_alert_idx ON notifications (user_id, created_at DESC)
    WHERE type IN ('sell_timing', 'closet_watch', 'price_hint');

ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing',
    'offer_received', 'offer_answered',
    'receive_reminder',
    'seeker_offer',
    'closet_watch', 'price_hint'));

COMMIT;
