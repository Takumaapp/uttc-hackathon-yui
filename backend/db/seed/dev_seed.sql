-- dev_seed.sql
-- 手元（ローカル）の開発・デモ用のサンプルデータ。本番 DB では実行しないこと。
-- 何度実行しても同じ状態になる：最初にこのファイルで入れたユーザーの行を消してから入れ直す。
-- 前提: 001_init.up.sql を適用済み。
--
-- 需要ランキングで見えるもの（search_events から作られるジャンル）:
--   ジャケット・ブラック・170・メンズ   5人（素材の内訳：レザー 2・スウェード 1・指定なし 2）
--   コート・ベージュ・160・レディース   4人
--   スニーカー・ホワイト・175・メンズ   4人
--   デニム・ブルー・170・ユニセックス   3人
--   ニット・グレー・155・レディース     3人
--   ダウン・ネイビー・身長なし・メンズ  3人
--   ワンピース・ブラック・160・レディース 2人 → 「少数」
--   ブーツ・ブラウン・165・レディース   1人 → 「少数」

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
    ('00000000-0000-0000-0000-000000000006', 'dev-yui',    'ゆい',   165, 'unspecified', now());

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
     NULL, 'M', 3, NULL, NULL, 'mens', 165, 175, 'ai', NULL, NULL);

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
-- ---------------------------------------------------------
INSERT INTO search_events (
    user_id, event_type, category_code, color_code, material_code,
    height_bucket, height_source, gender_target, condition_min, price_min, price_max, created_at
) VALUES
    -- ジャケット・ブラック・170・メンズ（5人。素材：レザー 2・スウェード 1・指定なし 2）
    ('00000000-0000-0000-0000-000000000001', 'save',            'jacket', 'black', 'leather', 170, 'profile', 'mens', 3, 3000, 8000,  now() - interval '1 day'),
    ('00000000-0000-0000-0000-000000000001', 'filtered_search', 'jacket', 'black', 'leather', 170, 'profile', 'mens', 3, 3000, 8000,  now() - interval '2 days'),
    ('00000000-0000-0000-0000-000000000002', 'zero_result',     'jacket', 'black', 'leather', 170, 'profile', 'mens', 2, 5000, 10000, now() - interval '1 day'),
    ('00000000-0000-0000-0000-000000000003', 'filtered_search', 'jacket', 'black', 'suede',   170, 'filter',  'mens', 3, NULL, 6000,  now() - interval '3 days'),
    ('00000000-0000-0000-0000-000000000004', 'like',            'jacket', 'black', NULL,      170, 'filter',  'mens', NULL, NULL, NULL, now() - interval '12 hours'),
    ('00000000-0000-0000-0000-000000000006', 'filtered_search', 'jacket', 'black', NULL,      170, 'filter',  'mens', 3, 2000, 5000,  now() - interval '4 days'),

    -- コート・ベージュ・160・レディース（4人）
    ('00000000-0000-0000-0000-000000000004', 'save',            'coat', 'beige', NULL,     160, 'profile', 'womens', 3, 5000, 12000, now() - interval '2 days'),
    ('00000000-0000-0000-0000-000000000005', 'filtered_search', 'coat', 'beige', 'wool',   160, 'profile', 'womens', 2, 6000, 10000, now() - interval '1 day'),
    ('00000000-0000-0000-0000-000000000006', 'zero_result',     'coat', 'beige', NULL,     160, 'filter',  'womens', 3, NULL, 9000,  now() - interval '5 days'),
    ('00000000-0000-0000-0000-000000000002', 'view',            'coat', 'beige', 'cotton', 160, 'filter',  'womens', NULL, NULL, NULL, now() - interval '6 days'),

    -- スニーカー・ホワイト・175・メンズ（4人）
    ('00000000-0000-0000-0000-000000000003', 'save',            'sneakers', 'white', 'leather', 175, 'profile', 'mens', 2, 4000, 8000, now() - interval '3 days'),
    ('00000000-0000-0000-0000-000000000001', 'filtered_search', 'sneakers', 'white', NULL,      175, 'filter',  'mens', 3, NULL, 7000, now() - interval '8 days'),
    ('00000000-0000-0000-0000-000000000002', 'view',            'sneakers', 'white', NULL,      175, 'filter',  'mens', NULL, NULL, NULL, now() - interval '2 days'),
    ('00000000-0000-0000-0000-000000000006', 'like',            'sneakers', 'white', 'leather', 175, 'filter',  'mens', NULL, NULL, NULL, now() - interval '10 days'),

    -- デニム・ブルー・170・ユニセックス（3人）
    ('00000000-0000-0000-0000-000000000001', 'filtered_search', 'denim', 'blue', 'denim', 170, 'profile', 'unisex', 3, 3000, 6000, now() - interval '6 days'),
    ('00000000-0000-0000-0000-000000000002', 'filtered_search', 'denim', 'blue', 'denim', 170, 'profile', 'unisex', 4, 2000, 5000, now() - interval '9 days'),
    ('00000000-0000-0000-0000-000000000005', 'view',            'denim', 'blue', NULL,    170, 'filter',  'unisex', NULL, NULL, NULL, now() - interval '3 days'),

    -- ニット・グレー・155・レディース（3人）
    ('00000000-0000-0000-0000-000000000004', 'filtered_search', 'knit', 'gray', 'cashmere', 155, 'filter',  'womens', 2, 4000, 8000, now() - interval '2 days'),
    ('00000000-0000-0000-0000-000000000005', 'like',            'knit', 'gray', 'cashmere', 155, 'filter',  'womens', NULL, NULL, NULL, now() - interval '4 days'),
    ('00000000-0000-0000-0000-000000000006', 'view',            'knit', 'gray', 'wool',     155, 'filter',  'womens', NULL, NULL, NULL, now() - interval '7 days'),

    -- ダウンジャケット・ネイビー・身長の指定なし・メンズ（3人）
    ('00000000-0000-0000-0000-000000000001', 'filtered_search', 'down_jacket', 'navy', NULL,    NULL, NULL, 'mens', 3, 8000, 15000, now() - interval '5 days'),
    ('00000000-0000-0000-0000-000000000002', 'view',            'down_jacket', 'navy', NULL,    NULL, NULL, 'mens', NULL, NULL, NULL, now() - interval '11 days'),
    ('00000000-0000-0000-0000-000000000003', 'zero_result',     'down_jacket', 'navy', 'nylon', NULL, NULL, 'mens', 2, 10000, 20000, now() - interval '14 days'),

    -- ワンピース・ブラック・160・レディース（2人 → 少数）
    ('00000000-0000-0000-0000-000000000005', 'save',            'one_piece', 'black', NULL, 160, 'profile', 'womens', 2, 3000, 6000, now() - interval '1 day'),
    ('00000000-0000-0000-0000-000000000004', 'filtered_search', 'one_piece', 'black', NULL, 160, 'filter',  'womens', 3, NULL, 5000, now() - interval '2 days'),

    -- ブーツ・ブラウン・165・レディース（1人 → 少数）
    ('00000000-0000-0000-0000-000000000006', 'zero_result',     'boots', 'brown', 'suede', 165, 'profile', 'womens', 3, 5000, 10000, now() - interval '1 day');

COMMIT;
