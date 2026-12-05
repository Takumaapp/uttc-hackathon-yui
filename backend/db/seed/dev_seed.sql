-- dev_seed.sql
-- 手元（ローカル）の開発・デモ用のサンプルデータ。本番 DB では実行しないこと。
-- 何度実行しても同じ状態になる：最初にこのファイルで入れたユーザーの行を消してから入れ直す。
-- 前提: 001〜007 のマイグレーションを適用済み。
--
-- 需要ランキングで見えるもの（search_events から作られるジャンル。人数はいま / 7 日前）:
--   ジャケット・ブラック・170・メンズ      8人 / 5人（+60%。素材の内訳：レザー・スウェード・ウール・指定なし。2 色の検索を含む）
--   ダウン・ネイビー・175・メンズ          7人 / 3人（+133%。急上昇）
--   ニット・レッド・155・レディース        5人 / 0人（ここ 3 日で急に増えた →「新しく入った」）
--   コート・ベージュ・160・レディース      5人 / 4人
--   スニーカー・ホワイト・175・メンズ      4人 / 4人
--   デニム・ブルー・170・ユニセックス      4人（古い検索ばかりなのでスコアは低め）
--   ジャケット・ネイビー・170・メンズ      3人（うち 1 人は「ブラックとネイビー」の 2 色の検索。重みは半分）
--   パーカー・ブラック/グレー、ワンピース・ブラック、ブーツ・ブラウン、ニット・ピンク → 「少数」
-- demand_snapshots は 7 日前・1 日前・いま の 3 回分を作る（急上昇と前回の順位が見えるように）。

BEGIN;

-- ---------------------------------------------------------
-- 入れ直しのため、前回のサンプルを消す（商品を消すと写真・いいねも一緒に消える）
-- ---------------------------------------------------------
DELETE FROM search_events WHERE user_id::text LIKE '00000000-0000-0000-0000-%';
DELETE FROM items         WHERE seller_id::text LIKE '00000000-0000-0000-0000-%';
DELETE FROM users         WHERE id::text LIKE '00000000-0000-0000-0000-%';

-- ---------------------------------------------------------
-- users（firebase_uid はダミー）
-- ---------------------------------------------------------
INSERT INTO users (id, firebase_uid, display_name, height_cm, gender, onboarded_at) VALUES
    ('00000000-0000-0000-0000-000000000001', 'dev-takuma', 'たくま', 172, 'male',        now()),
    ('00000000-0000-0000-0000-000000000002', 'dev-haruto', 'はると', 168, 'male',        now()),
    ('00000000-0000-0000-0000-000000000003', 'dev-sota',   'そうた', 178, 'male',        now()),
    ('00000000-0000-0000-0000-000000000004', 'dev-aoi',    'あおい', 158, 'female',      now()),
    ('00000000-0000-0000-0000-000000000005', 'dev-sakura', 'さくら', 162, 'female',      now()),
    ('00000000-0000-0000-0000-000000000006', 'dev-yui',    'ゆい',   165, 'unspecified', now()),
    ('00000000-0000-0000-0000-000000000007', 'dev-ren',    'れん',   170, 'male',        now()),
    ('00000000-0000-0000-0000-000000000008', 'dev-kaito',  'かいと', 169, 'male',        now()),
    ('00000000-0000-0000-0000-000000000009', 'dev-yuto',   'ゆうと', 174, 'male',        now()),
    ('00000000-0000-0000-0000-000000000010', 'dev-riku',   'りく',   171, 'male',        now()),
    ('00000000-0000-0000-0000-000000000011', 'dev-minato', 'みなと', 176, 'male',        now()),
    ('00000000-0000-0000-0000-000000000012', 'dev-mio',    'みお',   156, 'female',      now()),
    ('00000000-0000-0000-0000-000000000013', 'dev-hina',   'ひな',   160, 'female',      now()),
    ('00000000-0000-0000-0000-000000000014', 'dev-rin',    'りん',   154, 'other',       now());

-- ---------------------------------------------------------
-- items（出品中 15 件・売り切れ 1 件・スタンバイ 1 件）
-- 商品 ID は 00000000-0000-0000-0001-0000000000NN
-- ---------------------------------------------------------
INSERT INTO items (
    id, seller_id, status, title, description, category_code, color_code, material_code,
    brand, size_label, condition, price, shipping_method, gender_target,
    fit_height_min, fit_height_max, fit_height_source, listed_at, sold_at
) VALUES
    ('00000000-0000-0000-0001-000000000001', '00000000-0000-0000-0000-000000000001', 'listed',
     '黒のテーラードジャケット', '2回着用しました。', 'jacket', 'black', 'wool',
     'UNITED ARROWS', 'M', 3, 4800, 'anonymous_small', 'mens', 165, 175, 'ai', now() - interval '1 hour', NULL),
    ('00000000-0000-0000-0001-000000000002', '00000000-0000-0000-0000-000000000002', 'listed',
     '黒のレザーライダースジャケット', '本革です。', 'jacket', 'black', 'leather',
     'Schott', 'L', 2, 12800, 'anonymous_large', 'mens', 170, 180, 'ai', now() - interval '3 hours', NULL),
    ('00000000-0000-0000-0001-000000000003', '00000000-0000-0000-0000-000000000004', 'listed',
     'ベージュのトレンチコート', '春秋に使いやすい丈です。', 'coat', 'beige', 'cotton',
     'MACKINTOSH', 'S', 3, 9800, 'anonymous_large', 'womens', 155, 165, 'ai', now() - interval '5 hours', NULL),
    ('00000000-0000-0000-0001-000000000004', '00000000-0000-0000-0000-000000000003', 'listed',
     'ネイビーのダウンジャケット', 'ひと冬だけ着ました。', 'down_jacket', 'navy', 'nylon',
     'THE NORTH FACE', 'L', 2, 15800, 'anonymous_large', 'mens', 170, 185, 'seller', now() - interval '8 hours', NULL),
    ('00000000-0000-0000-0001-000000000005', '00000000-0000-0000-0000-000000000006', 'listed',
     'カーキのマウンテンパーカー', '撥水加工あり。', 'mountain_parka', 'khaki', 'nylon',
     'Patagonia', 'M', 3, 7800, 'anonymous_small', 'unisex', 160, 175, 'ai', now() - interval '12 hours', NULL),
    ('00000000-0000-0000-0001-000000000006', '00000000-0000-0000-0000-000000000005', 'listed',
     '白の無地Tシャツ', '新品・未使用です。', 'tshirt', 'white', 'cotton',
     'UNIQLO', 'M', 1, 990, 'anonymous_small', 'unisex', 160, 175, 'ai', now() - interval '1 day', NULL),
    ('00000000-0000-0000-0001-000000000007', '00000000-0000-0000-0000-000000000002', 'listed',
     'ブルーのオックスフォードシャツ', 'ボタンダウンです。', 'shirt', 'blue', 'cotton',
     'BEAMS', 'M', 3, 2800, 'anonymous_small', 'mens', 165, 175, 'ai', now() - interval '1 day 4 hours', NULL),
    ('00000000-0000-0000-0001-000000000008', '00000000-0000-0000-0000-000000000004', 'listed',
     'グレーのカシミヤニット', '毛玉なしです。', 'knit', 'gray', 'cashmere',
     NULL, 'S', 2, 6800, 'anonymous_small', 'womens', 150, 160, 'ai', now() - interval '1 day 8 hours', NULL),
    ('00000000-0000-0000-0001-000000000009', '00000000-0000-0000-0000-000000000003', 'listed',
     '黒のスウェットパーカー', '着用感あり。', 'hoodie', 'black', 'cotton',
     'Champion', 'L', 4, 2500, 'anonymous_small', 'unisex', 170, 180, 'ai', now() - interval '2 days', NULL),
    ('00000000-0000-0000-0001-000000000010', '00000000-0000-0000-0000-000000000001', 'listed',
     'ブルーのストレートデニム', '裾上げなし。', 'denim', 'blue', 'denim',
     'Levi''s', 'W30', 3, 5500, 'anonymous_small', 'unisex', 165, 175, 'ai', now() - interval '2 days 6 hours', NULL),
    ('00000000-0000-0000-0001-000000000011', '00000000-0000-0000-0000-000000000005', 'listed',
     'ベージュのリネンワイドパンツ', '夏に涼しいです。', 'pants', 'beige', 'linen',
     NULL, 'M', 2, 3200, 'anonymous_small', 'womens', 155, 165, 'ai', now() - interval '3 days', NULL),
    ('00000000-0000-0000-0001-000000000012', '00000000-0000-0000-0000-000000000006', 'listed',
     '黒のロングワンピース', '結婚式の二次会で 1 回だけ。', 'one_piece', 'black', 'polyester',
     NULL, 'M', 2, 4200, 'anonymous_small', 'womens', 155, 165, 'seller', now() - interval '3 days 12 hours', NULL),
    ('00000000-0000-0000-0001-000000000013', '00000000-0000-0000-0000-000000000003', 'listed',
     '白のレザースニーカー', '箱あり。', 'sneakers', 'white', 'leather',
     'adidas', '27.0cm', 2, 6500, 'anonymous_large', 'mens', NULL, NULL, NULL, now() - interval '4 days', NULL),
    ('00000000-0000-0000-0001-000000000014', '00000000-0000-0000-0000-000000000004', 'listed',
     'ブラウンのスウェードブーツ', 'つま先に小さな傷あり。', 'boots', 'brown', 'suede',
     'Clarks', '24.0cm', 4, 8800, 'anonymous_large', 'womens', NULL, NULL, NULL, now() - interval '5 days', NULL),
    ('00000000-0000-0000-0001-000000000015', '00000000-0000-0000-0000-000000000005', 'listed',
     'ピンクのプリーツスカート', 'タグ付きの新品です。', 'skirt', 'pink', 'polyester',
     NULL, 'S', 1, 3800, 'anonymous_small', 'womens', 150, 160, 'ai', now() - interval '6 days', NULL),
    -- 売り切れ（includeSold=true のときだけ出る）
    ('00000000-0000-0000-0001-000000000016', '00000000-0000-0000-0000-000000000002', 'sold',
     '黒のスウェードジャケット', '人気のため売り切れ。', 'jacket', 'black', 'suede',
     NULL, 'M', 3, 9500, 'anonymous_large', 'mens', 165, 175, 'ai', now() - interval '7 days', now() - interval '2 days'),
    -- スタンバイ（持ち物として登録しただけ。一覧には出ない）
    ('00000000-0000-0000-0001-000000000017', '00000000-0000-0000-0000-000000000001', 'standby',
     '黒のスウェードジャケット', '', 'jacket', 'black', 'suede',
     NULL, 'M', 3, NULL, NULL, 'mens', 165, 175, 'ai', NULL, NULL),
    -- 出品から日がたっているが、いま探している人が多い（おすすめ順で埋もれない例）
    ('00000000-0000-0000-0001-000000000018', '00000000-0000-0000-0000-000000000005', 'listed',
     'ボルドーのウールニット', '色はワインレッドに近いです。', 'knit', 'red', 'wool',
     NULL, 'S', 2, 3900, 'anonymous_small', 'womens', 150, 160, 'ai', now() - interval '20 days', NULL),
    ('00000000-0000-0000-0001-000000000019', '00000000-0000-0000-0000-000000000003', 'listed',
     'ネイビーのコットンブルゾン', '軽くて春先に便利です。', 'jacket', 'navy', 'cotton',
     'BEAMS', 'M', 3, 5200, 'anonymous_small', 'mens', 165, 175, 'ai', now() - interval '9 days', NULL);

-- 動画つきの商品（一覧の hasVideo が true になる）
INSERT INTO item_media (owner_id, item_id, media_type, storage_path, content_type, size_bytes,
                        position, upload_status, duration_sec) VALUES
    ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0001-000000000001', 'video',
     'media/dev-seed/item01.mp4', 'video/mp4', 5000000, 0, 'uploaded', 42),
    ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0001-000000000004', 'video',
     'media/dev-seed/item04.mp4', 'video/mp4', 6000000, 0, 'uploaded', 35),
    ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0001-000000000013', 'video',
     'media/dev-seed/item13.mp4', 'video/mp4', 4000000, 0, 'uploaded', 28);

-- いいね
INSERT INTO likes (user_id, item_id) VALUES
    ('00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0001-000000000001'),
    ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0001-000000000001'),
    ('00000000-0000-0000-0000-000000000006', '00000000-0000-0000-0001-000000000001'),
    ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0001-000000000002'),
    ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0001-000000000002'),
    ('00000000-0000-0000-0000-000000000005', '00000000-0000-0000-0001-000000000003'),
    ('00000000-0000-0000-0000-000000000006', '00000000-0000-0000-0001-000000000003'),
    ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0001-000000000004'),
    ('00000000-0000-0000-0000-000000000004', '00000000-0000-0000-0001-000000000012');

-- ---------------------------------------------------------
-- search_events（需要ログ）。時刻は「今から何日前」で入れるので、いつ実行しても過去 30 日に入る。
-- 色・素材は配列（007）。色を 2 つ選んだ検索は、それぞれの色のジャンルで 1 人に数え、重みは半分になる。
-- ---------------------------------------------------------
INSERT INTO search_events (
    user_id, event_type, category_code, color_codes, material_codes,
    height_bucket, height_source, gender_target, condition_min, price_min, price_max, source, created_at
)
SELECT ('00000000-0000-0000-0000-' || lpad(e.u::text, 12, '0'))::uuid,
       e.event_type, e.category, e.colors, e.materials,
       e.bucket, CASE WHEN e.bucket IS NULL THEN NULL ELSE 'filter' END, e.gender,
       e.cond, e.pmin, e.pmax, e.source,
       now() - make_interval(days => e.days, hours => e.u)  -- 同じ日でも人ごとに少しずらす
FROM (VALUES
    -- ジャケット・ブラック・170・メンズ（いま 8 人・7 日前は 5 人 → +60%。素材：レザー・スウェード・ウール・指定なし）
    (1,  'save',            'jacket', ARRAY['black'],          ARRAY['leather'], 170, 'mens', 3, 3000, 8000,  NULL, 1),
    (1,  'filtered_search', 'jacket', ARRAY['black'],          ARRAY['leather'], 170, 'mens', 3, 3000, 8000,  NULL, 9),
    (2,  'zero_result',     'jacket', ARRAY['black'],          ARRAY['leather'], 170, 'mens', 2, 5000, 10000, NULL, 2),
    (3,  'filtered_search', 'jacket', ARRAY['black'],          ARRAY['suede'],   170, 'mens', 3, NULL, 6000,  NULL, 12),
    (6,  'filtered_search', 'jacket', ARRAY['black'],          ARRAY[]::text[],  170, 'mens', 3, 2000, 5000,  NULL, 10),
    -- 色を 2 つ選んだ検索（ブラックとネイビーのジャンルにそれぞれ 1 人、重みは 1/2）
    (7,  'filtered_search', 'jacket', ARRAY['black', 'navy'],  ARRAY[]::text[],  170, 'mens', 3, 4000, 9000,  NULL, 3),
    (8,  'like',            'jacket', ARRAY['black'],          ARRAY['wool'],    170, 'mens', NULL, NULL, NULL, 'search', 15),
    (9,  'item_save',       'jacket', ARRAY['black'],          ARRAY['wool'],    170, 'mens', NULL, NULL, NULL, 'detail', 1),
    (10, 'filtered_search', 'jacket', ARRAY['black'],          ARRAY['leather', 'suede'], 170, 'mens', 3, 6000, 12000, NULL, 20),

    -- ジャケット・ネイビー・170・メンズ（3 人。うち 1 人は 2 色の検索）
    (11, 'filtered_search', 'jacket', ARRAY['navy'],           ARRAY[]::text[],  170, 'mens', 3, 3000, 7000,  NULL, 4),
    (2,  'view',            'jacket', ARRAY['navy'],           ARRAY['cotton'],  170, 'mens', NULL, NULL, NULL, 'detail', 6),

    -- コート・ベージュ・160・レディース（いま 5 人・7 日前は 4 人 → +25%）
    (4,  'save',            'coat', ARRAY['beige'],            ARRAY[]::text[],  160, 'womens', 3, 5000, 12000, NULL, 2),
    (4,  'filtered_search', 'coat', ARRAY['beige'],            ARRAY['wool'],    160, 'womens', 3, 5000, 12000, NULL, 14),
    (5,  'view',            'coat', ARRAY['beige'],            ARRAY['cotton'],  160, 'womens', NULL, NULL, NULL, 'detail', 16),
    (6,  'zero_result',     'coat', ARRAY['beige'],            ARRAY[]::text[],  160, 'womens', 3, NULL, 9000,  NULL, 5),
    (12, 'filtered_search', 'coat', ARRAY['beige'],            ARRAY['wool'],    160, 'womens', 2, 6000, 10000, NULL, 9),
    (13, 'view',            'coat', ARRAY['beige'],            ARRAY['cotton'],  160, 'womens', NULL, NULL, NULL, 'detail', 11),

    -- ニット・レッド・155・レディース（ここ 3 日で 5 人。7 日前は 0 人 → 急上昇の「新しく入った」）
    -- 「ボルドーのニット」のような検索を Gemini がレッドにまとめた想定
    (4,  'zero_result',     'knit', ARRAY['red'],              ARRAY['cashmere'], 155, 'womens', 2, 4000, 8000, NULL, 1),
    (5,  'filtered_search', 'knit', ARRAY['red'],              ARRAY['wool'],     155, 'womens', 3, 3000, 7000, NULL, 2),
    (12, 'filtered_search', 'knit', ARRAY['red', 'pink'],      ARRAY[]::text[],   155, 'womens', 3, 2000, 6000, NULL, 1),
    (13, 'like',            'knit', ARRAY['red'],              ARRAY['wool'],     155, 'womens', NULL, NULL, NULL, 'search', 2),
    (14, 'item_save',       'knit', ARRAY['red'],              ARRAY['wool'],     155, 'womens', NULL, NULL, NULL, 'detail', 3),

    -- スニーカー・ホワイト・175・メンズ（4 人。7 日前から変わらない）
    (3,  'save',            'sneakers', ARRAY['white'],        ARRAY['leather'], 175, 'mens', 2, 4000, 8000, NULL, 8),
    (1,  'filtered_search', 'sneakers', ARRAY['white'],        ARRAY[]::text[],  175, 'mens', 3, NULL, 7000, NULL, 18),
    (2,  'view',            'sneakers', ARRAY['white'],        ARRAY['leather'], 175, 'mens', NULL, NULL, NULL, 'detail', 9),
    (11, 'like',            'sneakers', ARRAY['white'],        ARRAY['leather'], 175, 'mens', NULL, NULL, NULL, 'feed', 25),

    -- ダウンジャケット・ネイビー・175・メンズ（いま 7 人・7 日前は 3 人 → +133%）
    (3,  'zero_result',     'down_jacket', ARRAY['navy'],      ARRAY['nylon'],   175, 'mens', 2, 10000, 20000, NULL, 1),
    (9,  'filtered_search', 'down_jacket', ARRAY['navy'],      ARRAY[]::text[],  175, 'mens', 3, 8000, 15000,  NULL, 2),
    (10, 'filtered_search', 'down_jacket', ARRAY['navy'],      ARRAY['nylon'],   175, 'mens', 3, 8000, 15000,  NULL, 3),
    (11, 'save',            'down_jacket', ARRAY['navy'],      ARRAY[]::text[],  175, 'mens', 3, 9000, 16000,  NULL, 1),
    (1,  'filtered_search', 'down_jacket', ARRAY['navy'],      ARRAY[]::text[],  175, 'mens', 3, 8000, 15000,  NULL, 10),
    (2,  'view',            'down_jacket', ARRAY['navy'],      ARRAY['nylon'],   175, 'mens', NULL, NULL, NULL, 'detail', 12),
    (7,  'filtered_search', 'down_jacket', ARRAY['navy'],      ARRAY[]::text[],  175, 'mens', 2, 10000, 18000, NULL, 11),

    -- デニム・ブルー・170・ユニセックス（4 人。古い検索ばかりなのでスコアは低め）
    (1,  'filtered_search', 'denim', ARRAY['blue'],            ARRAY['denim'],   170, 'unisex', 3, 3000, 6000, NULL, 20),
    (2,  'filtered_search', 'denim', ARRAY['blue'],            ARRAY['denim'],   170, 'unisex', 4, 2000, 5000, NULL, 22),
    (5,  'view',            'denim', ARRAY['blue'],            ARRAY['denim'],   170, 'unisex', NULL, NULL, NULL, 'detail', 25),
    (8,  'filtered_search', 'denim', ARRAY['blue'],            ARRAY[]::text[],  170, 'unisex', 3, 3000, 6000, NULL, 18),

    -- パーカー：グレーとブラックの 2 色の検索（どちらも少数）
    (9,  'filtered_search', 'hoodie', ARRAY['gray', 'black'],  ARRAY['cotton'],  175, 'unisex', 4, NULL, 4000, NULL, 2),
    (3,  'filtered_search', 'hoodie', ARRAY['black'],          ARRAY[]::text[],  175, 'unisex', 4, NULL, 3000, NULL, 4),

    -- ワンピース・ブラック・160・レディース（2 人 → 「少数」）
    (5,  'save',            'one_piece', ARRAY['black'],       ARRAY[]::text[],  160, 'womens', 2, 3000, 6000, NULL, 1),
    (4,  'filtered_search', 'one_piece', ARRAY['black'],       ARRAY[]::text[],  160, 'womens', 3, NULL, 5000, NULL, 2),

    -- ブーツ・ブラウン・165・レディース（1 人 → 「少数」）
    (6,  'zero_result',     'boots', ARRAY['brown'],           ARRAY['suede'],   165, 'womens', 3, 5000, 10000, NULL, 1)
) AS e(u, event_type, category, colors, materials, bucket, gender, cond, pmin, pmax, source, days);

-- ---------------------------------------------------------
-- 保存（ブックマーク）と閲覧（閲覧数は同じ人を 1 回と数える）
-- ---------------------------------------------------------
INSERT INTO item_saves (user_id, item_id, created_at) VALUES
    ('00000000-0000-0000-0000-000000000009', '00000000-0000-0000-0001-000000000001', now() - interval '1 day'),
    ('00000000-0000-0000-0000-000000000014', '00000000-0000-0000-0001-000000000018', now() - interval '3 days'),
    ('00000000-0000-0000-0000-000000000011', '00000000-0000-0000-0001-000000000004', now() - interval '1 day');

INSERT INTO item_views (item_id, user_id, first_viewed_at, last_viewed_at)
SELECT ('00000000-0000-0000-0001-' || lpad(v.item::text, 12, '0'))::uuid,
       ('00000000-0000-0000-0000-' || lpad(v.u::text, 12, '0'))::uuid,
       now() - make_interval(days => v.days), now() - make_interval(days => v.days)
FROM (VALUES
    (1, 2, 3), (1, 3, 2), (1, 7, 1), (1, 9, 1), (1, 10, 4),
    (2, 1, 2), (2, 8, 5),
    (4, 2, 12), (4, 9, 2), (4, 10, 3), (4, 11, 1),
    (18, 4, 1), (18, 5, 2), (18, 12, 1), (18, 13, 2), (18, 14, 3), (18, 6, 4),
    (3, 5, 16), (3, 13, 11)
) AS v(item, u, days);

-- ---------------------------------------------------------
-- 需要の集計回（demand_snapshots）：7 日前・1 日前・いま の 3 回分を作る。
-- 本物は 15 分ごとの定期ジョブが作るが、手元では「急上昇」（7 日前との比べ）と「前回の順位」を見せるために、
-- その時刻にジョブが動いていたら作ったはずの行を、ビュー（demand_scores_live）と同じ計算で作る。
-- ※ 手元の開発用なので、demand_snapshots は全部消してから入れ直す
-- ---------------------------------------------------------
DELETE FROM demand_snapshots;

CREATE FUNCTION pg_temp.seed_snapshot(as_of timestamptz) RETURNS void AS $$
    WITH recent AS (
        SELECT e.user_id, e.category_code, col.color_code, e.height_bucket, e.gender_target, e.condition_min,
               e.event_type <> 'view' AS seeking, -- 見ただけの人は人数に入れない（022 のビューと同じ）
               CASE WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL THEN (e.price_min + e.price_max) / 2
                    ELSE COALESCE(e.price_max, e.price_min) END AS budget_point,
               w.weight * power(0.5, EXTRACT(EPOCH FROM (as_of - e.created_at)) / 86400.0 / 7.0)
                   / GREATEST(cardinality(e.color_codes), 1) AS decayed_weight
        FROM search_events e
        JOIN demand_event_weights w ON w.event_type = e.event_type
        CROSS JOIN LATERAL unnest(CASE WHEN cardinality(e.color_codes) = 0 THEN ARRAY[NULL::text]
                                       ELSE e.color_codes END) AS col(color_code)
        WHERE e.created_at BETWEEN as_of - interval '30 days' AND as_of
          AND e.category_code IS NOT NULL
    ),
    per_user AS (
        SELECT user_id, category_code, color_code, height_bucket, gender_target,
               bool_or(seeking) AS seeking,
               max(decayed_weight) AS user_score, avg(budget_point) FILTER (WHERE seeking) AS user_budget,
               mode() WITHIN GROUP (ORDER BY condition_min) FILTER (WHERE seeking) AS user_condition_min
        FROM recent
        GROUP BY user_id, category_code, color_code, height_bucket, gender_target
    ),
    scores AS (
        SELECT category_code, color_code, height_bucket, gender_target,
               (count(*) FILTER (WHERE seeking))::integer AS people_count,
               round(sum(user_score)::numeric, 3) AS score,
               round(percentile_cont(0.5) WITHIN GROUP (ORDER BY user_budget::double precision))::integer AS budget_median,
               mode() WITHIN GROUP (ORDER BY user_condition_min) AS condition_min_mode
        FROM per_user
        GROUP BY category_code, color_code, height_bucket, gender_target
        HAVING count(*) FILTER (WHERE seeking) > 0
    ),
    materials AS (
        SELECT e.category_code, col.color_code, e.height_bucket, e.gender_target, mat.material_code,
               count(DISTINCT e.user_id)::integer AS people_count
        FROM search_events e
        CROSS JOIN LATERAL unnest(CASE WHEN cardinality(e.color_codes) = 0 THEN ARRAY[NULL::text]
                                       ELSE e.color_codes END) AS col(color_code)
        CROSS JOIN LATERAL unnest(CASE WHEN cardinality(e.material_codes) = 0 THEN ARRAY[NULL::text]
                                       ELSE e.material_codes END) AS mat(material_code)
        WHERE e.created_at BETWEEN as_of - interval '30 days' AND as_of
          AND e.category_code IS NOT NULL
          AND e.event_type <> 'view'
        GROUP BY e.category_code, col.color_code, e.height_bucket, e.gender_target, mat.material_code
    ),
    breakdown AS (
        SELECT category_code, color_code, height_bucket, gender_target,
               jsonb_object_agg(COALESCE(material_code, 'none'), people_count) AS material_breakdown
        FROM materials
        GROUP BY category_code, color_code, height_bucket, gender_target
    )
    INSERT INTO demand_snapshots
        (snapshot_at, rank, category_code, color_code, height_bucket, gender_target,
         people_count, score, budget_median, condition_min_mode, material_breakdown)
    SELECT as_of,
           row_number() OVER (ORDER BY s.score DESC, s.people_count DESC, s.category_code),
           s.category_code, s.color_code, s.height_bucket, s.gender_target,
           s.people_count, s.score, s.budget_median, s.condition_min_mode,
           COALESCE(b.material_breakdown, '{}'::jsonb)
    FROM scores s
    LEFT JOIN breakdown b
           ON b.category_code = s.category_code
          AND b.color_code    IS NOT DISTINCT FROM s.color_code
          AND b.height_bucket IS NOT DISTINCT FROM s.height_bucket
          AND b.gender_target IS NOT DISTINCT FROM s.gender_target;
$$ LANGUAGE sql;

SELECT pg_temp.seed_snapshot(date_trunc('second', now()) - interval '7 days');
SELECT pg_temp.seed_snapshot(date_trunc('second', now()) - interval '1 day');
SELECT pg_temp.seed_snapshot(date_trunc('second', now()));

COMMIT;
