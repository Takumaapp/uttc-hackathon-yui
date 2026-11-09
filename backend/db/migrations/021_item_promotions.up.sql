-- 021_item_promotions.up.sql
-- ホームの「ピックアップ」に載せる掲載（出品者の PR 枠。2026-11-09。requirements.md「ピックアップ」の決定、
-- api-design.md 4.22 / 4.23、db-design.md 1.17）。デモのため無料・実際の支払いはない。
--
-- item_promotions：出品者が「ピックアップに載せる」を押した商品。1 商品に 1 行（期限が切れたら同じ行を作り直す）。
--   ends_at が今より先の行だけが「掲載中」。やめるときは行を消す。商品が売れた・非表示になったときは、
--   読むときに items の状態を見て外す（行は残ってよい）。
--   表の持ち主は pickup。seller_id は上限（出品者ごとに 3 件）を数えやすくするため（items.seller_id と同じ値）。

BEGIN;

CREATE TABLE item_promotions (
    item_id    uuid        PRIMARY KEY REFERENCES items (id) ON DELETE CASCADE,
    seller_id  uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    started_at timestamptz NOT NULL DEFAULT now(),
    ends_at    timestamptz NOT NULL,
    CONSTRAINT item_promotions_period CHECK (ends_at > started_at)
);

-- 出品者ごとの掲載中の数え上げ・ホームの「掲載中をすべて読む」
CREATE INDEX item_promotions_seller_idx ON item_promotions (seller_id, ends_at DESC);
CREATE INDEX item_promotions_ends_idx   ON item_promotions (ends_at DESC);

COMMIT;
