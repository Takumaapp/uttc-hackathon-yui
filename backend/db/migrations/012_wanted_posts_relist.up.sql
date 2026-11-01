-- 012_wanted_posts_relist.up.sql
-- 「需要が出品を生む」ための 2 つの機能（requirements.md「探してます投稿・売りどきアラート・ワンタップ再出品の決定事項」、
-- api-design.md 4.14・4.15）。DB の変更は 2 つの PR（探してます → 売りどき・再出品）の分をこの 1 本にまとめた。
--
-- 1. wanted_posts：買い手の「探してます」投稿。だれでも読めるが、書いた人の名前・ID は外に出さない（API で守る）。
--    30 日で期限切れ（expires_at）。書いた人は閉じられる（status = 'closed'）。期限切れは行を変えず、読むときに now() と比べる。
-- 2. 需要の行動に wanted_post（探してます投稿、重み 4）を足す。投稿すると search_events に 1 行入る。
--    重み 4 ＝ 検索条件の保存・0 件・商品の保存（3）より 1 つ上：条件を決めて、予算とひとことまで書いて、みんなに見える形で出した
--    いちばんはっきりした「欲しい」の合図のため。ただし人数は 1 人として数える（同じ人は 1 人。ビューは 1 人の中で一番強い行動だけを使う）
--    ので、投稿をくり返しても順位を独り占めできない。既存の重みは変えない。
-- 3. notifications.type に 3 つ足す：
--    wanted_owner（前に買った服に似た物を探している人がいる）、wanted_match（探していた条件の服が出品された）、
--    sell_timing（前に買った服を探している人が増えた＝売りどきアラート）。
-- 4. items.relisted_from_item_id：このアプリで買った服を「ワンタップ再出品」したとき、元の商品（買った商品）を指す。
--    商品ページの「このアプリで受け継がれた服」の札と、「同じ購入品を 2 回出品しない」確認に使う。

BEGIN;

-- ---------------------------------------------------------
-- 1. wanted_posts
-- ---------------------------------------------------------
CREATE TABLE wanted_posts (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    author_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category_code text        NOT NULL REFERENCES categories (code),
    -- 色は複数選べる（検索と同じ）。空なら「色は問わない」。コードがマスタにあるかは Go（wanted の usecase）で確かめる
    color_codes   text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(color_codes) <= 17),
    -- どちら向けの服か。NULL は「どちらでも」
    gender_target text        CHECK (gender_target IN ('mens', 'womens', 'unisex')),
    -- 身長（検索の「170cm前後」と同じ 5cm のまとまりの値）とサイズ表記。どちらも省略できる
    height_cm     smallint    CHECK (height_cm BETWEEN 100 AND 230),
    size_label    text        CHECK (char_length(size_label) <= 20),
    budget_max    integer     CHECK (budget_max BETWEEN 300 AND 9999999),
    note          text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 100),
    status        text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    expires_at    timestamptz NOT NULL,
    closed_at     timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT wanted_posts_closed_pair CHECK ((status = 'closed') = (closed_at IS NOT NULL)),
    CONSTRAINT wanted_posts_expires_after CHECK (expires_at > created_at)
);

-- 一覧（受付中を新しい順・keyset）。カテゴリで絞るときは category_code の索引を使う
CREATE INDEX wanted_posts_open_new_idx      ON wanted_posts (created_at DESC, id DESC) WHERE status = 'open';
CREATE INDEX wanted_posts_open_category_idx ON wanted_posts (category_code, created_at DESC) WHERE status = 'open';
-- 自分の投稿の一覧・1 人 5 件・1 日 10 件の確認
CREATE INDEX wanted_posts_author_idx        ON wanted_posts (author_id, created_at DESC);

-- ---------------------------------------------------------
-- 2. 需要の行動 wanted_post（重み 4）
-- ---------------------------------------------------------
INSERT INTO demand_event_weights (event_type, weight, description_ja) VALUES
    ('wanted_post', 4, '探してます投稿')
ON CONFLICT (event_type) DO NOTHING;

-- ---------------------------------------------------------
-- 3. 通知の種類
-- ---------------------------------------------------------
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply',
    'wanted_owner', 'wanted_match', 'sell_timing'));

-- ---------------------------------------------------------
-- 4. items.relisted_from_item_id（ワンタップ再出品の元の商品）
-- ---------------------------------------------------------
-- 元の商品が消えても再出品した商品は残す（札が出なくなるだけ）
ALTER TABLE items ADD COLUMN relisted_from_item_id uuid REFERENCES items (id) ON DELETE SET NULL;
ALTER TABLE items ADD CONSTRAINT items_relisted_not_self CHECK (relisted_from_item_id IS NULL OR relisted_from_item_id <> id);
-- 「同じ購入品からの再出品がもうあるか」を探す
CREATE INDEX items_relisted_from_idx ON items (relisted_from_item_id, seller_id) WHERE relisted_from_item_id IS NOT NULL;

COMMIT;
