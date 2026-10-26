-- 001_init.up.sql
-- 最初のテーブル一式。内容は docs/db-design.md と 1 対 1 で対応させること。
-- 想定: PostgreSQL 15 以上（UNIQUE NULLS NOT DISTINCT を使うため）。本番は Cloud SQL PostgreSQL 17。

BEGIN;

-- =========================================================
-- 拡張機能・共通の関数
-- =========================================================

-- キーワード検索の部分一致（LIKE '%...%'）をインデックスで速くするため
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- updated_at を自動で今の時刻にする
CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;

-- 身長を 5cm 刻みのまとまりにする（168〜172 → 170、173〜177 → 175）
CREATE OR REPLACE FUNCTION height_bucket(h integer) RETURNS smallint
LANGUAGE sql IMMUTABLE STRICT
AS $$
    SELECT (round(h / 5.0) * 5)::smallint
$$;

-- =========================================================
-- users
-- =========================================================
CREATE TABLE users (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    firebase_uid        text        NOT NULL UNIQUE,
    display_name        text        NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 30),
    avatar_url          text,
    bio                 text        NOT NULL DEFAULT '' CHECK (char_length(bio) <= 500),
    height_cm           smallint    CHECK (height_cm BETWEEN 100 AND 230),
    gender              text        NOT NULL DEFAULT 'unspecified'
                                    CHECK (gender IN ('male', 'female', 'other', 'unspecified')),
    -- 「あなたが持っていそうな物」通知の頻度
    notification_frequency text     NOT NULL DEFAULT 'weekly'
                                    CHECK (notification_frequency IN ('off', 'weekly', 'daily', 'on_rank_in')),
    onboarded_at        timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER users_set_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 通知ジョブが「この頻度の人」だけを取り出すため
CREATE INDEX users_notification_frequency_idx ON users (notification_frequency)
    WHERE notification_frequency <> 'off' AND height_cm IS NOT NULL;

-- =========================================================
-- マスタ: categories / colors
-- =========================================================
CREATE TABLE categories (
    code        text     PRIMARY KEY,
    parent_code text     REFERENCES categories (code),
    name_ja     text     NOT NULL,
    sort_order  smallint NOT NULL DEFAULT 0
);

CREATE TABLE colors (
    code       text     PRIMARY KEY,
    name_ja    text     NOT NULL,
    hex        text     NOT NULL CHECK (hex ~ '^#[0-9A-Fa-f]{6}$'),
    sort_order smallint NOT NULL DEFAULT 0
);

-- 親カテゴリ
INSERT INTO categories (code, parent_code, name_ja, sort_order) VALUES
    ('outerwear', NULL, 'アウター',   10),
    ('tops',      NULL, 'トップス',   20),
    ('bottoms',   NULL, 'ボトムス',   30),
    ('dresses',   NULL, 'ワンピース', 40),
    ('shoes',     NULL, '靴',         50);

-- 子カテゴリ（需要の集計はこの粒度で行う）
INSERT INTO categories (code, parent_code, name_ja, sort_order) VALUES
    ('jacket',        'outerwear', 'ジャケット',         11),
    ('coat',          'outerwear', 'コート',             12),
    ('down_jacket',   'outerwear', 'ダウンジャケット',   13),
    ('mountain_parka','outerwear', 'マウンテンパーカー', 14),
    ('tshirt',        'tops',      'Tシャツ・カットソー', 21),
    ('shirt',         'tops',      'シャツ・ブラウス',   22),
    ('knit',          'tops',      'ニット・セーター',   23),
    ('hoodie',        'tops',      'パーカー・スウェット', 24),
    ('pants',         'bottoms',   'パンツ',             31),
    ('denim',         'bottoms',   'デニム・ジーンズ',   32),
    ('skirt',         'bottoms',   'スカート',           33),
    ('one_piece',     'dresses',   'ワンピース',         41),
    ('sneakers',      'shoes',     'スニーカー',         51),
    ('boots',         'shoes',     'ブーツ',             52),
    ('leather_shoes', 'shoes',     '革靴',               53),
    ('sandals',       'shoes',     'サンダル',           54);

INSERT INTO colors (code, name_ja, hex, sort_order) VALUES
    ('black',  'ブラック',   '#000000', 1),
    ('white',  'ホワイト',   '#FFFFFF', 2),
    ('gray',   'グレー',     '#808080', 3),
    ('navy',   'ネイビー',   '#1F2A44', 4),
    ('blue',   'ブルー',     '#2F6FD6', 5),
    ('green',  'グリーン',   '#2E8B57', 6),
    ('khaki',  'カーキ',     '#7C7A4A', 7),
    ('beige',  'ベージュ',   '#D8C3A5', 8),
    ('brown',  'ブラウン',   '#7B4A2D', 9),
    ('red',    'レッド',     '#D0312D', 10),
    ('pink',   'ピンク',     '#F4A6B7', 11),
    ('yellow', 'イエロー',   '#F2C94C', 12),
    ('purple', 'パープル',   '#7E57C2', 13),
    ('multi',  'マルチカラー', '#999999', 14);

-- 素材。需要の「行」は分けず、行の中の内訳として使う
CREATE TABLE materials (
    code       text     PRIMARY KEY,
    name_ja    text     NOT NULL,
    sort_order smallint NOT NULL DEFAULT 0
);

INSERT INTO materials (code, name_ja, sort_order) VALUES
    ('cotton',    'コットン',     1),
    ('wool',      'ウール',       2),
    ('cashmere',  'カシミヤ',     3),
    ('linen',     'リネン',       4),
    ('denim',     'デニム',       5),
    ('leather',   'レザー',       6),
    ('suede',     'スウェード',   7),
    ('nylon',     'ナイロン',     8),
    ('polyester', 'ポリエステル', 9),
    ('fleece',    'フリース',     10),
    ('corduroy',  'コーデュロイ', 11),
    ('canvas',    'キャンバス',   12),
    ('other',     'その他',       99);

-- =========================================================
-- ai_jobs（items より先に作る。items から参照されるため）
-- =========================================================
CREATE TABLE ai_jobs (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        uuid        REFERENCES users (id) ON DELETE SET NULL,
    job_type       text        NOT NULL
                               CHECK (job_type IN ('listing_draft_photo', 'listing_draft_video', 'search_normalize')),
    status         text        NOT NULL DEFAULT 'pending'
                               CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    model          text        NOT NULL,
    prompt_version text        NOT NULL,
    input          jsonb       NOT NULL DEFAULT '{}'::jsonb,
    output         jsonb,
    error_message  text,
    input_tokens   integer     CHECK (input_tokens >= 0),
    output_tokens  integer     CHECK (output_tokens >= 0),
    latency_ms     integer     CHECK (latency_ms >= 0),
    created_at     timestamptz NOT NULL DEFAULT now(),
    started_at     timestamptz,
    finished_at    timestamptz
);

CREATE INDEX ai_jobs_user_created_idx ON ai_jobs (user_id, created_at DESC);
CREATE INDEX ai_jobs_type_created_idx ON ai_jobs (job_type, created_at DESC);

-- =========================================================
-- items
-- =========================================================
CREATE TABLE items (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seller_id         uuid        NOT NULL REFERENCES users (id),
    status            text        NOT NULL
                                  CHECK (status IN ('standby', 'listed', 'sold', 'suspended')),
    title             text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 40),
    description       text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
    category_code     text        NOT NULL REFERENCES categories (code),
    color_code        text        REFERENCES colors (code),
    material_code     text        REFERENCES materials (code),
    brand             text        CHECK (char_length(brand) <= 50),
    size_label        text        CHECK (char_length(size_label) <= 20),
    condition         smallint    NOT NULL CHECK (condition BETWEEN 1 AND 6),
    price             integer     CHECK (price BETWEEN 300 AND 9999999),
    shipping_method   text        CHECK (shipping_method IN ('anonymous_small', 'anonymous_large', 'postal', 'courier')),
    gender_target     text        NOT NULL DEFAULT 'unisex'
                                  CHECK (gender_target IN ('mens', 'womens', 'unisex')),
    fit_height_min    smallint    CHECK (fit_height_min BETWEEN 100 AND 230),
    fit_height_max    smallint    CHECK (fit_height_max BETWEEN 100 AND 230),
    fit_height_source text        CHECK (fit_height_source IN ('ai', 'seller')),
    source_ai_job_id  uuid        REFERENCES ai_jobs (id) ON DELETE SET NULL,
    listed_at         timestamptz,
    sold_at           timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),

    -- transactions / dm_threads から (item_id, seller_id) の組で参照するため
    CONSTRAINT items_id_seller_uq UNIQUE (id, seller_id),
    -- 合う身長の幅は「両方ある」か「両方ない」のどちらか
    CONSTRAINT items_fit_height_pair CHECK ((fit_height_min IS NULL) = (fit_height_max IS NULL)),
    CONSTRAINT items_fit_height_order CHECK (fit_height_min IS NULL OR fit_height_min <= fit_height_max),
    CONSTRAINT items_fit_height_source_pair CHECK ((fit_height_min IS NULL) = (fit_height_source IS NULL)),
    -- スタンバイ以外（出品中・売り切れ）は価格と配送方法が必須
    CONSTRAINT items_price_required CHECK (
        status IN ('standby', 'suspended')
        OR (price IS NOT NULL AND shipping_method IS NOT NULL)
    ),
    CONSTRAINT items_listed_at_required CHECK (status IN ('standby', 'suspended') OR listed_at IS NOT NULL),
    CONSTRAINT items_sold_at_required CHECK (status <> 'sold' OR sold_at IS NOT NULL)
);

CREATE TRIGGER items_set_updated_at
    BEFORE UPDATE ON items
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX items_listed_new_idx      ON items (listed_at DESC) WHERE status = 'listed';
CREATE INDEX items_listed_price_idx    ON items (price) WHERE status = 'listed';
CREATE INDEX items_listed_filter_idx   ON items (category_code, color_code, gender_target) WHERE status = 'listed';
CREATE INDEX items_standby_match_idx   ON items (category_code, color_code, gender_target) WHERE status = 'standby';
CREATE INDEX items_seller_idx          ON items (seller_id, status, created_at DESC);
CREATE INDEX items_title_trgm_idx      ON items USING gin (title gin_trgm_ops);

-- =========================================================
-- item_media（写真・動画）
-- =========================================================
CREATE TABLE item_media (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id        uuid        REFERENCES items (id) ON DELETE CASCADE,
    media_type     text        NOT NULL CHECK (media_type IN ('photo', 'video')),
    storage_path   text        NOT NULL UNIQUE,
    content_type   text        NOT NULL,
    size_bytes     bigint      NOT NULL CHECK (size_bytes > 0),
    position       smallint    CHECK (position BETWEEN 0 AND 10),
    upload_status  text        NOT NULL DEFAULT 'pending' CHECK (upload_status IN ('pending', 'uploaded')),
    thumbnail_path text,
    duration_sec   smallint    CHECK (duration_sec BETWEEN 1 AND 180),
    created_at     timestamptz NOT NULL DEFAULT now(),

    -- 商品に紐づいたら並び順が必須
    CONSTRAINT item_media_position_required CHECK (item_id IS NULL OR position IS NOT NULL),
    -- 動画だけが長さを持つ
    CONSTRAINT item_media_duration_video_only CHECK (media_type = 'video' OR duration_sec IS NULL)
);

CREATE UNIQUE INDEX item_media_item_position_uq ON item_media (item_id, position)
    WHERE item_id IS NOT NULL;
CREATE UNIQUE INDEX item_media_one_video_uq ON item_media (item_id)
    WHERE item_id IS NOT NULL AND media_type = 'video';
CREATE INDEX item_media_unattached_idx ON item_media (created_at)
    WHERE item_id IS NULL;
CREATE INDEX item_media_owner_idx ON item_media (owner_id);

-- =========================================================
-- likes
-- =========================================================
CREATE TABLE likes (
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id    uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, item_id)
);

CREATE INDEX likes_user_created_idx ON likes (user_id, created_at DESC);
CREATE INDEX likes_item_idx         ON likes (item_id);

-- =========================================================
-- saved_searches（保存した検索条件）
-- =========================================================
CREATE TABLE saved_searches (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name            text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    keyword         text        CHECK (char_length(keyword) <= 100),
    category_code   text        REFERENCES categories (code),
    color_code      text        REFERENCES colors (code),
    size_label      text        CHECK (char_length(size_label) <= 20),
    height_cm       smallint    CHECK (height_cm BETWEEN 100 AND 230),
    gender_target   text        CHECK (gender_target IN ('mens', 'womens', 'unisex')),
    condition_min   smallint    CHECK (condition_min BETWEEN 1 AND 6),
    price_min       integer     CHECK (price_min >= 0),
    price_max       integer     CHECK (price_max >= 0),
    notify_enabled  boolean     NOT NULL DEFAULT false,
    last_checked_at timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT saved_searches_price_order CHECK (price_min IS NULL OR price_max IS NULL OR price_min <= price_max)
);

CREATE INDEX saved_searches_user_idx   ON saved_searches (user_id, created_at DESC);
CREATE INDEX saved_searches_notify_idx ON saved_searches (category_code) WHERE notify_enabled;

-- =========================================================
-- 需要ログ: demand_event_weights / search_events
-- =========================================================
CREATE TABLE demand_event_weights (
    event_type     text     PRIMARY KEY,
    weight         smallint NOT NULL CHECK (weight > 0),
    description_ja text     NOT NULL
);

INSERT INTO demand_event_weights (event_type, weight, description_ja) VALUES
    ('save',            3, '検索条件の保存'),
    ('zero_result',     3, '検索結果が0件だった'),
    ('like',            2, 'いいね'),
    ('filtered_search', 2, '絞り込み検索'),
    ('view',            1, '商品の閲覧');

CREATE TABLE search_events (
    id              bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id         uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    event_type      text        NOT NULL REFERENCES demand_event_weights (event_type),
    category_code   text        REFERENCES categories (code),
    color_code      text        REFERENCES colors (code),
    material_code   text        REFERENCES materials (code),
    height_bucket   smallint    CHECK (height_bucket BETWEEN 100 AND 230 AND height_bucket % 5 = 0),
    height_source   text        CHECK (height_source IN ('filter', 'profile')),
    gender_target   text        CHECK (gender_target IN ('mens', 'womens', 'unisex')),
    condition_min   smallint    CHECK (condition_min BETWEEN 1 AND 6),
    price_min       integer     CHECK (price_min >= 0),
    price_max       integer     CHECK (price_max >= 0),
    raw_keyword     text        CHECK (char_length(raw_keyword) <= 100),
    result_count    integer     CHECK (result_count >= 0),
    item_id         uuid        REFERENCES items (id) ON DELETE SET NULL,
    saved_search_id uuid        REFERENCES saved_searches (id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT search_events_height_source_pair CHECK ((height_bucket IS NULL) = (height_source IS NULL)),
    CONSTRAINT search_events_price_order CHECK (price_min IS NULL OR price_max IS NULL OR price_min <= price_max)
);

CREATE INDEX search_events_created_idx          ON search_events (created_at);
CREATE INDEX search_events_category_created_idx ON search_events (category_code, created_at);
CREATE INDEX search_events_user_created_idx     ON search_events (user_id, created_at DESC);

-- =========================================================
-- search_keyword_normalizations（キーワード正規化のキャッシュ）
-- =========================================================
CREATE TABLE search_keyword_normalizations (
    keyword_key       text        PRIMARY KEY,
    category_code     text        REFERENCES categories (code),
    color_code        text        REFERENCES colors (code),
    material_code     text        REFERENCES materials (code),
    gender_target     text        CHECK (gender_target IN ('mens', 'womens', 'unisex')),
    height_cm         smallint    CHECK (height_cm BETWEEN 100 AND 230),
    brand             text        CHECK (char_length(brand) <= 50),
    remaining_keyword text        NOT NULL DEFAULT '',
    ai_job_id         uuid        REFERENCES ai_jobs (id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL DEFAULT now()
);

-- =========================================================
-- 需要の集計: demand_scores_live（ビュー）/ demand_snapshots（保存用テーブル）
-- =========================================================

-- 「いまこの瞬間」の需要スコア。重い計算なので、画面からは直接読まず
-- 定期ジョブが demand_snapshots に書き写したものを読む。
CREATE VIEW demand_scores_live AS
WITH recent AS (
    SELECT
        e.user_id,
        e.category_code,
        e.color_code,
        e.height_bucket,
        e.gender_target,
        e.condition_min,
        CASE
            WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL THEN (e.price_min + e.price_max) / 2
            ELSE COALESCE(e.price_max, e.price_min)
        END AS budget_point,
        -- 重み × 時間の減衰（7日で半分になる）
        w.weight * power(0.5, EXTRACT(EPOCH FROM (now() - e.created_at)) / 86400.0 / 7.0) AS decayed_weight
    FROM search_events e
    JOIN demand_event_weights w ON w.event_type = e.event_type
    WHERE e.created_at >= now() - interval '30 days'
      AND e.category_code IS NOT NULL
),
per_user AS (
    -- 同じ人の繰り返しは 1 人として数える（その人の一番強い行動だけを採用）
    SELECT
        user_id,
        category_code,
        color_code,
        height_bucket,
        gender_target,
        max(decayed_weight)                              AS user_score,
        avg(budget_point)                                AS user_budget,
        mode() WITHIN GROUP (ORDER BY condition_min)     AS user_condition_min
    FROM recent
    GROUP BY user_id, category_code, color_code, height_bucket, gender_target
)
SELECT
    category_code,
    color_code,
    height_bucket,
    gender_target,
    count(*)::integer                                                              AS people_count,
    round(sum(user_score)::numeric, 3)                                             AS score,
    round(percentile_cont(0.5) WITHIN GROUP (ORDER BY user_budget::double precision))::integer AS budget_median,
    mode() WITHIN GROUP (ORDER BY user_condition_min)                              AS condition_min_mode
FROM per_user
GROUP BY category_code, color_code, height_bucket, gender_target;

-- ジャンルの中の素材の内訳（例：黒・アウター・170cm・男性 の中で レザー 3人・スウェード 1人）。
-- 素材を指定しなかった検索は material_code が NULL（画面では「素材の指定なし」）。
-- 同じ人が複数の素材で探していれば、それぞれに1人ずつ数える。
CREATE VIEW demand_material_breakdown_live AS
SELECT
    category_code,
    color_code,
    height_bucket,
    gender_target,
    material_code,
    count(DISTINCT user_id)::integer AS people_count
FROM search_events
WHERE created_at >= now() - interval '30 days'
  AND category_code IS NOT NULL
GROUP BY category_code, color_code, height_bucket, gender_target, material_code;

CREATE TABLE demand_snapshots (
    id                 bigint        GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    snapshot_at        timestamptz   NOT NULL,
    rank               integer       NOT NULL CHECK (rank >= 1),
    category_code      text          NOT NULL REFERENCES categories (code),
    color_code         text          REFERENCES colors (code),
    height_bucket      smallint      CHECK (height_bucket BETWEEN 100 AND 230 AND height_bucket % 5 = 0),
    gender_target      text          CHECK (gender_target IN ('mens', 'womens', 'unisex')),
    people_count       integer       NOT NULL CHECK (people_count >= 1),
    score              numeric(10,3) NOT NULL CHECK (score >= 0),
    budget_median      integer       CHECK (budget_median >= 0),
    condition_min_mode smallint      CHECK (condition_min_mode BETWEEN 1 AND 6),
    -- 素材の内訳。例: {"leather": 3, "suede": 1, "none": 5}（"none" = 素材の指定なし）
    material_breakdown jsonb         NOT NULL DEFAULT '{}'::jsonb,

    CONSTRAINT demand_snapshots_rank_uq UNIQUE (snapshot_at, rank),
    CONSTRAINT demand_snapshots_key_uq UNIQUE NULLS NOT DISTINCT
        (snapshot_at, category_code, color_code, height_bucket, gender_target)
);

CREATE INDEX demand_snapshots_match_idx ON demand_snapshots (snapshot_at, height_bucket, gender_target);

-- =========================================================
-- notifications
-- =========================================================
CREATE TABLE notifications (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    type       text        NOT NULL CHECK (type IN (
                               'likely_item', 'standby_demand', 'saved_search_match',
                               'transaction', 'dm_message', 'review')),
    title      text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
    body       text        NOT NULL DEFAULT '' CHECK (char_length(body) <= 500),
    link_path  text,
    payload    jsonb       NOT NULL DEFAULT '{}'::jsonb,
    dedupe_key text,
    read_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT notifications_dedupe_uq UNIQUE (user_id, type, dedupe_key)
);

CREATE INDEX notifications_user_created_idx ON notifications (user_id, created_at DESC);
CREATE INDEX notifications_user_unread_idx  ON notifications (user_id) WHERE read_at IS NULL;

-- =========================================================
-- transactions / reviews
-- =========================================================
CREATE TABLE transactions (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id            uuid        NOT NULL UNIQUE,
    buyer_id           uuid        NOT NULL REFERENCES users (id),
    seller_id          uuid        NOT NULL REFERENCES users (id),
    price              integer     NOT NULL CHECK (price BETWEEN 300 AND 9999999),
    shipping_method    text        NOT NULL
                                   CHECK (shipping_method IN ('anonymous_small', 'anonymous_large', 'postal', 'courier')),
    status             text        NOT NULL DEFAULT 'purchased'
                                   CHECK (status IN ('purchased', 'shipped', 'received', 'completed')),
    purchased_at       timestamptz NOT NULL DEFAULT now(),
    shipped_at         timestamptz,
    received_at        timestamptz,
    seller_reviewed_at timestamptz,
    completed_at       timestamptz,

    -- 出品者は必ず「その商品の出品者」
    CONSTRAINT transactions_item_seller_fk FOREIGN KEY (item_id, seller_id) REFERENCES items (id, seller_id),
    CONSTRAINT transactions_buyer_not_seller CHECK (buyer_id <> seller_id),
    -- 状態と時刻の組み合わせが矛盾しないように
    CONSTRAINT transactions_status_timestamps CHECK (
           (status = 'purchased' AND shipped_at IS NULL     AND received_at IS NULL     AND completed_at IS NULL)
        OR (status = 'shipped'   AND shipped_at IS NOT NULL AND received_at IS NULL     AND completed_at IS NULL)
        OR (status = 'received'  AND shipped_at IS NOT NULL AND received_at IS NOT NULL AND completed_at IS NULL)
        OR (status = 'completed' AND shipped_at IS NOT NULL AND received_at IS NOT NULL AND completed_at IS NOT NULL)
    ),
    CONSTRAINT transactions_seller_review_after_receive CHECK (seller_reviewed_at IS NULL OR received_at IS NOT NULL)
);

CREATE INDEX transactions_buyer_idx  ON transactions (buyer_id, purchased_at DESC);
CREATE INDEX transactions_seller_idx ON transactions (seller_id, purchased_at DESC);

CREATE TABLE reviews (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id uuid        NOT NULL REFERENCES transactions (id),
    reviewer_id    uuid        NOT NULL REFERENCES users (id),
    reviewee_id    uuid        NOT NULL REFERENCES users (id),
    reviewer_role  text        NOT NULL CHECK (reviewer_role IN ('buyer', 'seller')),
    rating         text        NOT NULL CHECK (rating IN ('good', 'bad')),
    comment        text        NOT NULL DEFAULT '' CHECK (char_length(comment) <= 300),
    created_at     timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT reviews_one_per_role UNIQUE (transaction_id, reviewer_role),
    CONSTRAINT reviews_not_self CHECK (reviewer_id <> reviewee_id)
);

CREATE INDEX reviews_reviewee_idx ON reviews (reviewee_id, created_at DESC);

-- =========================================================
-- dm_threads / dm_messages
-- =========================================================
CREATE TABLE dm_threads (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id             uuid        NOT NULL,
    buyer_id            uuid        NOT NULL REFERENCES users (id),
    seller_id           uuid        NOT NULL REFERENCES users (id),
    buyer_last_read_at  timestamptz,
    seller_last_read_at timestamptz,
    last_message_at     timestamptz NOT NULL DEFAULT now(),
    created_at          timestamptz NOT NULL DEFAULT now(),

    -- 出品者は必ず「その商品の出品者」。スレッドを始めた人＝buyer_id
    CONSTRAINT dm_threads_item_seller_fk FOREIGN KEY (item_id, seller_id) REFERENCES items (id, seller_id),
    CONSTRAINT dm_threads_item_buyer_uq UNIQUE (item_id, buyer_id),
    CONSTRAINT dm_threads_buyer_not_seller CHECK (buyer_id <> seller_id)
);

CREATE INDEX dm_threads_buyer_idx  ON dm_threads (buyer_id, last_message_at DESC);
CREATE INDEX dm_threads_seller_idx ON dm_threads (seller_id, last_message_at DESC);

CREATE TABLE dm_messages (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id  uuid        NOT NULL REFERENCES dm_threads (id) ON DELETE CASCADE,
    sender_id  uuid        NOT NULL REFERENCES users (id),
    body       text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1000),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX dm_messages_thread_created_idx ON dm_messages (thread_id, created_at DESC);

COMMIT;
