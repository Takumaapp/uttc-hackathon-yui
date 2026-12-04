-- demo_seed.sql
-- デモ（発表）用のサンプルデータ。本番 DB に流しても安全で、何度流しても同じ状態になる（入れ直し）。
-- 中身：8 人の出品者・40 人の探している人・商品 38 件・写真 45 枚・需要ログ 163 件・ピックアップの掲載 3 件
--
-- 安全のための決まり
--   * 触るのは「固定の ID を持つデモの行」だけ。本物のユーザー・商品・DM などは消さないし、書き換えない。
--       デモのユーザー  id が de000000-0000-4000-8000-… ／ firebase_uid が demo-seller-NN・demo-buyer-NNN
--       デモの商品      id が de000000-0000-4000-9000-…
--       デモの写真      storage_path が demo/…（バケットの demo/ フォルダ。fetch_photos.sh が置く）
--   * 流し直すと、デモのユーザーの需要ログ・いいね・保存・閲覧を消して作り直す（時刻は「いま」を基準に取り直す）。
--     デモの商品は消さずに上書きする（本物のユーザーが付けたいいね・コメント・DM が残るように）。
--     すでに売れたデモの商品は、売れたままにする（出品中に戻さない）。完全に戻したいときは demo_unseed.sql のあとに流す。
--   * demand_snapshots は全部消さない（dev_seed.sql との大きなちがい）。入れるのは「7〜5 日前の 1 時間ごと・1 日前・いま」の回だけ。
--     ただし急上昇の比べる前の回に選ばれうる範囲（いまの 9〜5 日前）の定期ジョブの回は消す（7. を見ること）。
--     これは 15 分ごとの定期ジョブが作る行と同じ計算（本物の検索ログ + デモのログ）で、snapshot_at の
--     マイクロ秒を 777777 にして目印にしてある。流し直すと、この目印の付いた行だけを消して作り直す。
--     定期ジョブが次に動けば、ランキングはジョブの最新の回に切りかわる。
--   * 需要の数は k = 3 を守っている：主なジャンルは 4〜12 人（3 人以上）。「少数」の表示を確かめるため、
--     2 人・1 人だけのジャンルも少しだけ入れてある。
--
-- 使い方（本番は README.md を見ること）：
--   psql -h 127.0.0.1 -p 6543 -U app -d fleamarket -v ON_ERROR_STOP=1 -f demo_seed.sql
-- 前提：001〜021 のマイグレーションを適用済み（021 はホームのピックアップの掲載 item_promotions）。

BEGIN;

-- ---------------------------------------------------------
-- 1. 前回のデモを消す（デモのユーザーの行だけ）
-- ---------------------------------------------------------
DELETE FROM demand_snapshots WHERE (extract(microseconds FROM snapshot_at))::bigint % 1000000 = 777777;
DELETE FROM search_events WHERE user_id::text LIKE 'de000000-0000-4000-8000-%';
DELETE FROM likes         WHERE user_id::text LIKE 'de000000-0000-4000-8000-%';
DELETE FROM item_saves    WHERE user_id::text LIKE 'de000000-0000-4000-8000-%';
DELETE FROM item_views    WHERE user_id::text LIKE 'de000000-0000-4000-8000-%';
DELETE FROM item_media    WHERE item_id::text LIKE 'de000000-0000-4000-9000-%';
DELETE FROM item_promotions WHERE item_id::text LIKE 'de000000-0000-4000-9000-%';

-- ---------------------------------------------------------
-- 2. ユーザー（出品者 8 人・探している人 40 人）。firebase_uid はダミー（ログインには使えない）
-- ---------------------------------------------------------
INSERT INTO users (id, firebase_uid, display_name, bio, height_cm, gender, prefecture, notification_frequency, onboarded_at, created_at)
SELECT v.id::uuid, v.firebase_uid, v.display_name, v.bio, v.height_cm, v.gender, v.prefecture, 'off', v.created_at, v.created_at
FROM (VALUES
    ('de000000-0000-4000-8000-000000000001', 'demo-seller-01', 'けんた', '古着とスニーカーが好きです。丁寧に梱包します。', 172, 'male', '東京都', now() - interval '60 days'),
    ('de000000-0000-4000-8000-000000000002', 'demo-seller-02', 'みさき', 'ニットとアウターを中心に出品しています。', 160, 'female', '神奈川県', now() - interval '63 days'),
    ('de000000-0000-4000-8000-000000000003', 'demo-seller-03', 'ゆうすけ', '着なくなった服を整理中。値下げ相談もどうぞ。', 178, 'male', '大阪府', now() - interval '66 days'),
    ('de000000-0000-4000-8000-000000000004', 'demo-seller-04', 'あやか', 'ワンピースやコートが多めです。', 157, 'female', '愛知県', now() - interval '69 days'),
    ('de000000-0000-4000-8000-000000000005', 'demo-seller-05', 'しゅん', 'メンズのカジュアル中心。即日〜2日以内に発送します。', 169, 'male', '福岡県', now() - interval '72 days'),
    ('de000000-0000-4000-8000-000000000006', 'demo-seller-06', 'ことね', 'ナチュラルな服が好きです。ペットはいません。', 163, 'female', '京都府', now() - interval '75 days'),
    ('de000000-0000-4000-8000-000000000007', 'demo-seller-07', 'だいき', 'アウターと革靴を出品中です。', 175, 'male', '北海道', now() - interval '78 days'),
    ('de000000-0000-4000-8000-000000000008', 'demo-seller-08', 'なな', '小柄な方向けのサイズ感の服が多いです。', 154, 'female', '東京都', now() - interval '81 days'),
    ('de000000-0000-4000-8000-000000000101', 'demo-buyer-001', 'はると', '', 173, 'male', '愛知県', now() - interval '20 days'),
    ('de000000-0000-4000-8000-000000000102', 'demo-buyer-002', 'そうた', '', 157, 'female', '神奈川県', now() - interval '21 days'),
    ('de000000-0000-4000-8000-000000000103', 'demo-buyer-003', 'あおい', '', 173, 'male', '東京都', now() - interval '22 days'),
    ('de000000-0000-4000-8000-000000000104', 'demo-buyer-004', 'さくら', '', 153, 'female', '東京都', now() - interval '23 days'),
    ('de000000-0000-4000-8000-000000000105', 'demo-buyer-005', 'ゆい', '', 175, 'male', '兵庫県', now() - interval '24 days'),
    ('de000000-0000-4000-8000-000000000106', 'demo-buyer-006', 'れん', '', 157, 'female', '千葉県', now() - interval '25 days'),
    ('de000000-0000-4000-8000-000000000107', 'demo-buyer-007', 'かいと', '', 168, 'male', '福岡県', now() - interval '26 days'),
    ('de000000-0000-4000-8000-000000000108', 'demo-buyer-008', 'ゆうと', '', 157, 'female', '京都府', now() - interval '27 days'),
    ('de000000-0000-4000-8000-000000000109', 'demo-buyer-009', 'りく', '', 175, 'male', '東京都', now() - interval '28 days'),
    ('de000000-0000-4000-8000-000000000110', 'demo-buyer-010', 'みなと', '', 158, 'female', '広島県', now() - interval '29 days'),
    ('de000000-0000-4000-8000-000000000111', 'demo-buyer-011', 'みお', '', 172, 'male', '広島県', now() - interval '30 days'),
    ('de000000-0000-4000-8000-000000000112', 'demo-buyer-012', 'ひな', '', 153, 'female', '広島県', now() - interval '31 days'),
    ('de000000-0000-4000-8000-000000000113', 'demo-buyer-013', 'りん', '', 168, 'male', '大阪府', now() - interval '32 days'),
    ('de000000-0000-4000-8000-000000000114', 'demo-buyer-014', 'たいが', '', 157, 'female', '大阪府', now() - interval '33 days'),
    ('de000000-0000-4000-8000-000000000115', 'demo-buyer-015', 'いつき', '', 172, 'male', '愛知県', now() - interval '34 days'),
    ('de000000-0000-4000-8000-000000000116', 'demo-buyer-016', 'ひろと', '', 163, 'female', '東京都', now() - interval '35 days'),
    ('de000000-0000-4000-8000-000000000117', 'demo-buyer-017', 'めい', '', 173, 'male', '愛知県', now() - interval '36 days'),
    ('de000000-0000-4000-8000-000000000118', 'demo-buyer-018', 'こはる', '', 158, 'female', '兵庫県', now() - interval '37 days'),
    ('de000000-0000-4000-8000-000000000119', 'demo-buyer-019', 'ゆうま', '', 176, 'male', '東京都', now() - interval '38 days'),
    ('de000000-0000-4000-8000-000000000120', 'demo-buyer-020', 'あかり', '', 165, 'female', '広島県', now() - interval '39 days'),
    ('de000000-0000-4000-8000-000000000121', 'demo-buyer-021', 'そら', '', 170, 'male', '北海道', now() - interval '40 days'),
    ('de000000-0000-4000-8000-000000000122', 'demo-buyer-022', 'りお', '', 163, 'female', '千葉県', now() - interval '41 days'),
    ('de000000-0000-4000-8000-000000000123', 'demo-buyer-023', 'はなた', '', 172, 'male', '埼玉県', now() - interval '42 days'),
    ('de000000-0000-4000-8000-000000000124', 'demo-buyer-024', 'まお', '', 153, 'female', '愛知県', now() - interval '43 days'),
    ('de000000-0000-4000-8000-000000000125', 'demo-buyer-025', 'だいち', '', 166, 'male', '兵庫県', now() - interval '44 days'),
    ('de000000-0000-4000-8000-000000000126', 'demo-buyer-026', 'けいた', '', 158, 'female', '埼玉県', now() - interval '45 days'),
    ('de000000-0000-4000-8000-000000000127', 'demo-buyer-027', 'ななみ', '', 178, 'male', '東京都', now() - interval '46 days'),
    ('de000000-0000-4000-8000-000000000128', 'demo-buyer-028', 'ゆいか', '', 157, 'female', '宮城県', now() - interval '47 days'),
    ('de000000-0000-4000-8000-000000000129', 'demo-buyer-029', 'しょう', '', 172, 'male', '神奈川県', now() - interval '48 days'),
    ('de000000-0000-4000-8000-000000000130', 'demo-buyer-030', 'あすか', '', 157, 'female', '宮城県', now() - interval '49 days'),
    ('de000000-0000-4000-8000-000000000131', 'demo-buyer-031', 'たける', '', 170, 'male', '北海道', now() - interval '50 days'),
    ('de000000-0000-4000-8000-000000000132', 'demo-buyer-032', 'みく', '', 158, 'female', '京都府', now() - interval '51 days'),
    ('de000000-0000-4000-8000-000000000133', 'demo-buyer-033', 'じん', '', 175, 'male', '千葉県', now() - interval '52 days'),
    ('de000000-0000-4000-8000-000000000134', 'demo-buyer-034', 'えみ', '', 153, 'female', '京都府', now() - interval '53 days'),
    ('de000000-0000-4000-8000-000000000135', 'demo-buyer-035', 'りょう', '', 166, 'male', '埼玉県', now() - interval '54 days'),
    ('de000000-0000-4000-8000-000000000136', 'demo-buyer-036', 'ちひろ', '', 157, 'female', '京都府', now() - interval '55 days'),
    ('de000000-0000-4000-8000-000000000137', 'demo-buyer-037', 'かずき', '', 178, 'male', '北海道', now() - interval '56 days'),
    ('de000000-0000-4000-8000-000000000138', 'demo-buyer-038', 'まりな', '', 153, 'female', '埼玉県', now() - interval '57 days'),
    ('de000000-0000-4000-8000-000000000139', 'demo-buyer-039', 'とおる', '', 172, 'male', '兵庫県', now() - interval '58 days'),
    ('de000000-0000-4000-8000-000000000140', 'demo-buyer-040', 'ふみ', '', 160, 'female', '大阪府', now() - interval '59 days')
) AS v(id, firebase_uid, display_name, bio, height_cm, gender, prefecture, created_at)
ON CONFLICT (id) DO UPDATE SET
    display_name = EXCLUDED.display_name, bio = EXCLUDED.bio, height_cm = EXCLUDED.height_cm,
    gender = EXCLUDED.gender, prefecture = EXCLUDED.prefecture,
    notification_frequency = 'off', demand_opt_out = false,
    onboarded_at = COALESCE(users.onboarded_at, EXCLUDED.onboarded_at);

-- ---------------------------------------------------------
-- 3. 商品（出品中）。出品した時刻は「いまから何時間前」で入れる
-- ---------------------------------------------------------
INSERT INTO items (
    id, seller_id, status, title, description, category_code, color_code, material_code, brand, size_label,
    condition, price, shipping_method, gender_target, fit_height_min, fit_height_max, fit_height_source, listed_at)
SELECT v.id::uuid, v.seller_id::uuid, 'listed', v.title, v.description, v.category_code, v.color_code, v.material_code,
       v.brand, v.size_label, v.condition, v.price, v.shipping_method, v.gender_target,
       v.fit_min, v.fit_max, CASE WHEN v.fit_min IS NULL THEN NULL ELSE 'seller' END,
       now() - make_interval(hours => v.hours_ago)
FROM (VALUES
    ('de000000-0000-4000-9000-000000000001', 'de000000-0000-4000-8000-000000000001', 'ブラックのレザーライダースジャケット', '本革のシングルライダースです。数回着用しましたが、目立つ傷はありません。肩幅は広めで、170cm前後の方にちょうどいいサイズ感です。', 'jacket', 'black', 'leather', NULL, 'M', 3, 14800, 'anonymous_large', 'mens', 165, 178, 4),
    ('de000000-0000-4000-9000-000000000002', 'de000000-0000-4000-8000-000000000005', 'ネイビーのボアカラーブルゾン', '襟元がボアになったあたたかいブルゾンです。秋から冬にかけて活躍します。ジッパーの動きもスムーズです。', 'jacket', 'navy', 'nylon', NULL, 'L', 2, 6800, 'anonymous_large', 'mens', 168, 180, 11),
    ('de000000-0000-4000-9000-000000000003', 'de000000-0000-4000-8000-000000000002', 'ホワイトのショートダウンジャケット', '軽くてふんわりしたダウンです。ひと冬だけ着ました。クリーニング済みです。', 'down_jacket', 'white', 'nylon', NULL, 'M', 2, 9800, 'anonymous_large', 'unisex', 160, 175, 14),
    ('de000000-0000-4000-9000-000000000004', 'de000000-0000-4000-8000-000000000003', 'グレーのパファージャケット', '保温性の高い中わたジャケットです。街着にも普段使いにもどうぞ。', 'down_jacket', 'gray', 'nylon', NULL, 'M', 3, 8500, 'anonymous_large', 'unisex', 165, 178, 21),
    ('de000000-0000-4000-9000-000000000005', 'de000000-0000-4000-8000-000000000006', 'ブラウンのワークジャケット', '少しゆったりしたシルエットのジャケットです。春と秋のはおりものに。', 'jacket', 'brown', 'cotton', NULL, 'M', 3, 5200, 'anonymous_large', 'unisex', 165, 178, 28),
    ('de000000-0000-4000-9000-000000000006', 'de000000-0000-4000-8000-000000000004', 'ブラウンのエコファーコート', 'ふわふわのエコファーです。軽くてあたたかく、写真より少し濃い茶色です。', 'coat', 'brown', 'polyester', NULL, 'M', 3, 7800, 'anonymous_large', 'womens', 155, 165, 35),
    ('de000000-0000-4000-9000-000000000007', 'de000000-0000-4000-8000-000000000007', 'キャメルのチェスターコート', 'きれいめにもカジュアルにも合う丈のコートです。着用は数回です。', 'coat', 'beige', 'wool', NULL, 'L', 3, 11800, 'anonymous_large', 'mens', 170, 182, 40),
    ('de000000-0000-4000-9000-000000000008', 'de000000-0000-4000-8000-000000000008', '白の無地クルーネックTシャツ', 'シンプルな白Tです。洗濯しても首元がよれにくいです。', 'tshirt', 'white', 'cotton', NULL, 'M', 2, 1200, 'anonymous_small', 'unisex', 160, 178, 44),
    ('de000000-0000-4000-9000-000000000009', 'de000000-0000-4000-8000-000000000001', 'ホワイトのヘビーウェイトTシャツ', '厚手で透けにくい白Tです。1 回だけ着ました。', 'tshirt', 'white', 'cotton', NULL, 'L', 3, 1500, 'anonymous_small', 'unisex', 168, 182, 52),
    ('de000000-0000-4000-9000-000000000010', 'de000000-0000-4000-8000-000000000005', 'ブルーのドレスシャツ', 'ビジネスにもカジュアルにも使えるシャツです。アイロン済みでお送りします。', 'shirt', 'blue', 'cotton', NULL, 'M', 3, 2400, 'anonymous_small', 'mens', 165, 178, 57),
    ('de000000-0000-4000-9000-000000000011', 'de000000-0000-4000-8000-000000000003', 'ブラックのプリントパーカー', '胸元のロゴがポイントのパーカーです。裏起毛であたたかいです。', 'hoodie', 'black', 'cotton', NULL, 'L', 3, 3200, 'anonymous_small', 'unisex', 170, 185, 65),
    ('de000000-0000-4000-9000-000000000012', 'de000000-0000-4000-8000-000000000006', 'ブラウンのクルーネックスウェット', 'ざっくり着られるスウェットです。チョコレートのような深い茶色です。', 'hoodie', 'brown', 'cotton', NULL, 'M', 2, 2800, 'anonymous_small', 'unisex', 160, 178, 69),
    ('de000000-0000-4000-9000-000000000013', 'de000000-0000-4000-8000-000000000002', 'ブラウンの手編み風ざっくりニット', 'あたたかみのある茶色のニットです。チクチクしにくいやわらかい素材です。', 'knit', 'brown', 'wool', NULL, 'M', 2, 4800, 'anonymous_small', 'womens', 150, 165, 78),
    ('de000000-0000-4000-9000-000000000014', 'de000000-0000-4000-8000-000000000004', 'ホワイトのローゲージニット', 'ゆったりした白のニットです。毛玉はほとんどありません。', 'knit', 'white', 'wool', NULL, 'S', 3, 3500, 'anonymous_small', 'womens', 150, 162, 80),
    ('de000000-0000-4000-9000-000000000015', 'de000000-0000-4000-8000-000000000008', 'グリーンのケーブルニット', '編み柄がきれいなグリーンのニットです。着るとやさしい印象になります。', 'knit', 'green', 'wool', NULL, 'M', 3, 4200, 'anonymous_small', 'womens', 152, 165, 86),
    ('de000000-0000-4000-9000-000000000016', 'de000000-0000-4000-8000-000000000006', 'マスタードイエローのざっくりニット', '差し色になるマスタードのニットです。デニムによく合います。', 'knit', 'yellow', 'wool', NULL, 'M', 2, 4600, 'anonymous_small', 'womens', 155, 168, 95),
    ('de000000-0000-4000-9000-000000000017', 'de000000-0000-4000-8000-000000000007', 'ネイビー×グレーのボーダーニット', 'しっかりした編みのボーダーニットです。春先まで使えます。', 'knit', 'navy', 'cotton', NULL, 'L', 3, 3900, 'anonymous_small', 'mens', 168, 180, 101),
    ('de000000-0000-4000-9000-000000000018', 'de000000-0000-4000-8000-000000000002', 'サックスブルーのクルーネックニット', 'やわらかい水色のニットです。白シャツに重ねてもきれいです。', 'knit', 'blue', 'cotton', NULL, 'M', 2, 3600, 'anonymous_small', 'unisex', 160, 175, 108),
    ('de000000-0000-4000-9000-000000000019', 'de000000-0000-4000-8000-000000000003', 'ブラックのVネックニット', 'シンプルな黒のVネックです。インナーにもアウターにも使えます。', 'knit', 'black', 'wool', NULL, 'L', 3, 2800, 'anonymous_small', 'mens', 170, 182, 114),
    ('de000000-0000-4000-9000-000000000020', 'de000000-0000-4000-8000-000000000001', 'ベージュのテーパードチノパン', '足元がすっきり見えるチノパンです。ウエストはゴム入りでラクです。', 'pants', 'beige', 'cotton', NULL, 'W30', 3, 3400, 'anonymous_small', 'mens', 168, 178, 119),
    ('de000000-0000-4000-9000-000000000021', 'de000000-0000-4000-8000-000000000005', 'ブルーのストレートデニム', '定番のストレートです。裾上げはしていません。', 'denim', 'blue', 'denim', NULL, 'W30', 3, 4200, 'anonymous_small', 'unisex', 165, 178, 124),
    ('de000000-0000-4000-9000-000000000022', 'de000000-0000-4000-8000-000000000003', 'Levi''s ブルーデニムパンツ', 'はき込んだ風合いのデニムです。色落ちがきれいです。', 'denim', 'blue', 'denim', 'Levi''s', 'W32', 3, 5800, 'anonymous_small', 'mens', 170, 182, 130),
    ('de000000-0000-4000-9000-000000000023', 'de000000-0000-4000-8000-000000000008', 'ブラックのキャミソールワンピース', 'ワンピース 1 枚でも、重ね着でも使えます。二次会で 1 回着ました。', 'one_piece', 'black', 'polyester', NULL, 'M', 2, 3200, 'anonymous_small', 'womens', 155, 168, 137),
    ('de000000-0000-4000-9000-000000000024', 'de000000-0000-4000-8000-000000000005', 'PUMA ホワイトスニーカー', 'シンプルな白のローカットです。ソールのすり減りは少なめです。箱はありません。', 'sneakers', 'white', 'leather', 'PUMA', '27.0cm', 2, 5500, 'anonymous_large', 'mens', NULL, NULL, 140),
    ('de000000-0000-4000-9000-000000000025', 'de000000-0000-4000-8000-000000000003', 'adidas スタンスミス ホワイト', '定番のスタンスミスです。かかとにすこしスレがあります。', 'sneakers', 'white', 'leather', 'adidas', '26.5cm', 3, 6200, 'anonymous_large', 'mens', NULL, NULL, 146),
    ('de000000-0000-4000-9000-000000000026', 'de000000-0000-4000-8000-000000000001', 'NIKE エアフォース1 ホワイト', 'オールホワイトのエアフォース1です。数回履いただけです。', 'sneakers', 'white', 'leather', 'NIKE', '27.5cm', 2, 7800, 'anonymous_large', 'mens', NULL, NULL, 154),
    ('de000000-0000-4000-9000-000000000027', 'de000000-0000-4000-8000-000000000007', 'NIKE エアジョーダン1 ホワイト×グレー', 'ハイカットのバスケットシューズです。ひもは新しいものに替えてあります。', 'sneakers', 'white', 'leather', 'NIKE', '28.0cm', 3, 12800, 'anonymous_large', 'mens', NULL, NULL, 161),
    ('de000000-0000-4000-9000-000000000028', 'de000000-0000-4000-8000-000000000005', 'NIKE ホワイト ハイカットスニーカー', '白のハイカットです。ソールの黄ばみはありません。', 'sneakers', 'white', 'leather', 'NIKE', '27.0cm', 3, 6800, 'anonymous_large', 'unisex', NULL, NULL, 168),
    ('de000000-0000-4000-9000-000000000029', 'de000000-0000-4000-8000-000000000001', 'LACOSTE ホワイトレザースニーカー', 'きれいめコーデに合う白のレザースニーカーです。', 'sneakers', 'white', 'leather', 'LACOSTE', '26.0cm', 2, 5900, 'anonymous_large', 'mens', NULL, NULL, 172),
    ('de000000-0000-4000-9000-000000000030', 'de000000-0000-4000-8000-000000000003', 'NIKE ホワイトローカットスニーカー', '軽くて歩きやすいローカットです。かるい使用感があります。', 'sneakers', 'white', 'other', 'NIKE', '27.0cm', 3, 4800, 'anonymous_large', 'mens', NULL, NULL, 176),
    ('de000000-0000-4000-9000-000000000031', 'de000000-0000-4000-8000-000000000007', 'ブラックのレザーサイドゴアブーツ', '足を入れやすいサイドゴアのブーツです。ソールは交換せず使えます。', 'boots', 'black', 'leather', NULL, '26.5cm', 3, 8800, 'anonymous_large', 'mens', NULL, NULL, 183),
    ('de000000-0000-4000-9000-000000000032', 'de000000-0000-4000-8000-000000000005', 'ブラウンのレザーワークブーツ', '使い込んだ味のあるブーツです。傷や色ムラは写真のとおりです。', 'boots', 'brown', 'leather', NULL, '27.0cm', 4, 7200, 'anonymous_large', 'mens', NULL, NULL, 189),
    ('de000000-0000-4000-9000-000000000033', 'de000000-0000-4000-8000-000000000007', 'ブラウンのホースビットローファー', 'つま先に光沢のあるローファーです。数回の着用です。', 'leather_shoes', 'brown', 'leather', NULL, '26.0cm', 3, 6500, 'anonymous_large', 'mens', NULL, NULL, 197),
    ('de000000-0000-4000-9000-000000000034', 'de000000-0000-4000-8000-000000000003', 'ブラウンのウイングチップシューズ', 'クラシックなウイングチップです。靴クリームでお手入れ済みです。', 'leather_shoes', 'brown', 'leather', NULL, '26.5cm', 3, 7400, 'anonymous_large', 'mens', NULL, NULL, 204),
    ('de000000-0000-4000-9000-000000000035', 'de000000-0000-4000-8000-000000000001', 'ブラウンのレザードレスシューズ', '冠婚葬祭以外にも使いやすい茶色の革靴です。', 'leather_shoes', 'brown', 'leather', NULL, '27.0cm', 3, 6900, 'anonymous_large', 'mens', NULL, NULL, 210),
    ('de000000-0000-4000-9000-000000000036', 'de000000-0000-4000-8000-000000000006', 'BIRKENSTOCK グレーのサンダル', 'コルクのフットベッドがなじんでいて歩きやすいです。', 'sandals', 'gray', 'suede', 'BIRKENSTOCK', '25.0cm', 3, 5400, 'anonymous_small', 'unisex', NULL, NULL, 212),
    ('de000000-0000-4000-9000-000000000037', 'de000000-0000-4000-8000-000000000007', 'ブラックのレザーサンダル', '革のストラップのシンプルなサンダルです。', 'sandals', 'black', 'leather', NULL, '27.0cm', 3, 3600, 'anonymous_small', 'mens', NULL, NULL, 220),
    ('de000000-0000-4000-9000-000000000038', 'de000000-0000-4000-8000-000000000004', 'ブラックのレザーオープントゥサンダル', '足元がすっきり見えるサンダルです。', 'sandals', 'black', 'leather', NULL, '24.0cm', 2, 3800, 'anonymous_small', 'womens', NULL, NULL, 227)
) AS v(id, seller_id, title, description, category_code, color_code, material_code, brand, size_label,
       condition, price, shipping_method, gender_target, fit_min, fit_max, hours_ago)
ON CONFLICT (id) DO UPDATE SET
    title = EXCLUDED.title, description = EXCLUDED.description, category_code = EXCLUDED.category_code,
    color_code = EXCLUDED.color_code, material_code = EXCLUDED.material_code, brand = EXCLUDED.brand,
    size_label = EXCLUDED.size_label, condition = EXCLUDED.condition, price = EXCLUDED.price,
    shipping_method = EXCLUDED.shipping_method, gender_target = EXCLUDED.gender_target,
    fit_height_min = EXCLUDED.fit_height_min, fit_height_max = EXCLUDED.fit_height_max,
    fit_height_source = EXCLUDED.fit_height_source,
    listed_at = CASE WHEN items.status = 'listed' THEN EXCLUDED.listed_at ELSE items.listed_at END;

-- ---------------------------------------------------------
-- 4. 写真（Unsplash / Pexels の無料写真。ファイルはバケットの demo/ に置く。CREDITS.md 参照）
-- ---------------------------------------------------------
INSERT INTO item_media (id, owner_id, item_id, media_type, storage_path, content_type, size_bytes, position, upload_status)
SELECT v.id::uuid, v.owner_id::uuid, v.item_id::uuid, 'photo', v.storage_path, 'image/jpeg', v.size_bytes, v.position, 'uploaded'
FROM (VALUES
    ('de000000-0000-4000-a000-000000000001', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000001', 'demo/jacket-leather-1.jpg', 366581, 0),
    ('de000000-0000-4000-a000-000000000002', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000001', 'demo/jacket-leather-2.jpg', 213856, 1),
    ('de000000-0000-4000-a000-000000000003', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000001', 'demo/jacket-leather-3.jpg', 405365, 2),
    ('de000000-0000-4000-a000-000000000004', 'de000000-0000-4000-8000-000000000005', 'de000000-0000-4000-9000-000000000002', 'demo/jacket-bomber-1.jpg', 146708, 0),
    ('de000000-0000-4000-a000-000000000005', 'de000000-0000-4000-8000-000000000002', 'de000000-0000-4000-9000-000000000003', 'demo/down-white-1.jpg', 125675, 0),
    ('de000000-0000-4000-a000-000000000006', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000004', 'demo/down-gray-1.jpg', 297889, 0),
    ('de000000-0000-4000-a000-000000000007', 'de000000-0000-4000-8000-000000000006', 'de000000-0000-4000-9000-000000000005', 'demo/jacket-brown-1.jpg', 272551, 0),
    ('de000000-0000-4000-a000-000000000008', 'de000000-0000-4000-8000-000000000004', 'de000000-0000-4000-9000-000000000006', 'demo/coat-fur-1.jpg', 277714, 0),
    ('de000000-0000-4000-a000-000000000009', 'de000000-0000-4000-8000-000000000007', 'de000000-0000-4000-9000-000000000007', 'demo/coat-chester-1.jpg', 189294, 0),
    ('de000000-0000-4000-a000-000000000010', 'de000000-0000-4000-8000-000000000008', 'de000000-0000-4000-9000-000000000008', 'demo/tee-white-1-1.jpg', 59560, 0),
    ('de000000-0000-4000-a000-000000000011', 'de000000-0000-4000-8000-000000000008', 'de000000-0000-4000-9000-000000000008', 'demo/tee-white-1-2.jpg', 558856, 1),
    ('de000000-0000-4000-a000-000000000012', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000009', 'demo/tee-white-2-1.jpg', 115798, 0),
    ('de000000-0000-4000-a000-000000000013', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000009', 'demo/tee-white-2-2.jpg', 128965, 1),
    ('de000000-0000-4000-a000-000000000014', 'de000000-0000-4000-8000-000000000005', 'de000000-0000-4000-9000-000000000010', 'demo/shirt-blue-1.jpg', 135512, 0),
    ('de000000-0000-4000-a000-000000000015', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000011', 'demo/hoodie-print-1.jpg', 286641, 0),
    ('de000000-0000-4000-a000-000000000016', 'de000000-0000-4000-8000-000000000006', 'de000000-0000-4000-9000-000000000012', 'demo/sweat-brown-1.jpg', 115510, 0),
    ('de000000-0000-4000-a000-000000000017', 'de000000-0000-4000-8000-000000000002', 'de000000-0000-4000-9000-000000000013', 'demo/knit-brown-1.jpg', 269237, 0),
    ('de000000-0000-4000-a000-000000000018', 'de000000-0000-4000-8000-000000000002', 'de000000-0000-4000-9000-000000000013', 'demo/knit-brown-2.jpg', 203787, 1),
    ('de000000-0000-4000-a000-000000000019', 'de000000-0000-4000-8000-000000000004', 'de000000-0000-4000-9000-000000000014', 'demo/knit-white-1.jpg', 148048, 0),
    ('de000000-0000-4000-a000-000000000020', 'de000000-0000-4000-8000-000000000008', 'de000000-0000-4000-9000-000000000015', 'demo/knit-green-1.jpg', 720567, 0),
    ('de000000-0000-4000-a000-000000000021', 'de000000-0000-4000-8000-000000000006', 'de000000-0000-4000-9000-000000000016', 'demo/knit-mustard-1.jpg', 478131, 0),
    ('de000000-0000-4000-a000-000000000022', 'de000000-0000-4000-8000-000000000007', 'de000000-0000-4000-9000-000000000017', 'demo/knit-stripe-1.jpg', 158293, 0),
    ('de000000-0000-4000-a000-000000000023', 'de000000-0000-4000-8000-000000000002', 'de000000-0000-4000-9000-000000000018', 'demo/knit-blue-1.jpg', 534620, 0),
    ('de000000-0000-4000-a000-000000000024', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000019', 'demo/knit-black-1.jpg', 104852, 0),
    ('de000000-0000-4000-a000-000000000025', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000020', 'demo/pants-beige-1.jpg', 268875, 0),
    ('de000000-0000-4000-a000-000000000026', 'de000000-0000-4000-8000-000000000005', 'de000000-0000-4000-9000-000000000021', 'demo/denim-1-1.jpg', 97632, 0),
    ('de000000-0000-4000-a000-000000000027', 'de000000-0000-4000-8000-000000000005', 'de000000-0000-4000-9000-000000000021', 'demo/denim-1-2.jpg', 188763, 1),
    ('de000000-0000-4000-a000-000000000028', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000022', 'demo/denim-2-1.jpg', 123942, 0),
    ('de000000-0000-4000-a000-000000000029', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000022', 'demo/denim-2-2.jpg', 495235, 1),
    ('de000000-0000-4000-a000-000000000030', 'de000000-0000-4000-8000-000000000008', 'de000000-0000-4000-9000-000000000023', 'demo/dress-black-1.jpg', 422273, 0),
    ('de000000-0000-4000-a000-000000000031', 'de000000-0000-4000-8000-000000000005', 'de000000-0000-4000-9000-000000000024', 'demo/sneaker-puma-1.jpg', 114074, 0),
    ('de000000-0000-4000-a000-000000000032', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000025', 'demo/sneaker-stan-1.jpg', 82076, 0),
    ('de000000-0000-4000-a000-000000000033', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000026', 'demo/sneaker-af1-1.jpg', 312058, 0),
    ('de000000-0000-4000-a000-000000000034', 'de000000-0000-4000-8000-000000000007', 'de000000-0000-4000-9000-000000000027', 'demo/sneaker-aj1-1.jpg', 81742, 0),
    ('de000000-0000-4000-a000-000000000035', 'de000000-0000-4000-8000-000000000005', 'de000000-0000-4000-9000-000000000028', 'demo/sneaker-hightop-1.jpg', 346595, 0),
    ('de000000-0000-4000-a000-000000000036', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000029', 'demo/sneaker-lacoste-1.jpg', 78731, 0),
    ('de000000-0000-4000-a000-000000000037', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000030', 'demo/sneaker-lowtop-1.jpg', 57007, 0),
    ('de000000-0000-4000-a000-000000000038', 'de000000-0000-4000-8000-000000000007', 'de000000-0000-4000-9000-000000000031', 'demo/boots-chelsea-1.jpg', 46803, 0),
    ('de000000-0000-4000-a000-000000000039', 'de000000-0000-4000-8000-000000000005', 'de000000-0000-4000-9000-000000000032', 'demo/boots-work-1.jpg', 189821, 0),
    ('de000000-0000-4000-a000-000000000040', 'de000000-0000-4000-8000-000000000007', 'de000000-0000-4000-9000-000000000033', 'demo/shoes-loafer-1.jpg', 124702, 0),
    ('de000000-0000-4000-a000-000000000041', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000034', 'demo/shoes-oxford-1.jpg', 197243, 0),
    ('de000000-0000-4000-a000-000000000042', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000035', 'demo/shoes-wingtip-1.jpg', 162884, 0),
    ('de000000-0000-4000-a000-000000000043', 'de000000-0000-4000-8000-000000000006', 'de000000-0000-4000-9000-000000000036', 'demo/sandal-birken-1.jpg', 326349, 0),
    ('de000000-0000-4000-a000-000000000044', 'de000000-0000-4000-8000-000000000007', 'de000000-0000-4000-9000-000000000037', 'demo/sandal-slide-1.jpg', 278583, 0),
    ('de000000-0000-4000-a000-000000000045', 'de000000-0000-4000-8000-000000000004', 'de000000-0000-4000-9000-000000000038', 'demo/sandal-opentoe-1.jpg', 351661, 0)
) AS v(id, owner_id, item_id, storage_path, size_bytes, position);

-- 「動画で探す」に出す動画（8 件）。デモの写真をゆっくり寄せてつないだ、音なしの縦動画（make_videos.sh で作って demo/ に置く）。
-- 並び順は写真のうしろ。動画の表紙は 1 枚目の写真（GET /api/feed/videos の poster）。
INSERT INTO item_media (id, owner_id, item_id, media_type, storage_path, content_type, size_bytes, position, upload_status, duration_sec)
SELECT v.id::uuid, v.owner_id::uuid, v.item_id::uuid, 'video', v.storage_path, 'video/mp4', v.size_bytes, v.position, 'uploaded', v.duration_sec
FROM (VALUES
    ('de000000-0000-4000-a000-000000000101', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000001', 'demo/v-jacket-leather.mp4', 779077, 3, 9),
    ('de000000-0000-4000-a000-000000000102', 'de000000-0000-4000-8000-000000000002', 'de000000-0000-4000-9000-000000000003', 'demo/v-down-white.mp4',     251132, 1, 6),
    ('de000000-0000-4000-a000-000000000103', 'de000000-0000-4000-8000-000000000004', 'de000000-0000-4000-9000-000000000006', 'demo/v-coat-fur.mp4',       372603, 1, 6),
    ('de000000-0000-4000-a000-000000000104', 'de000000-0000-4000-8000-000000000003', 'de000000-0000-4000-9000-000000000011', 'demo/v-hoodie-print.mp4',   408868, 1, 6),
    ('de000000-0000-4000-a000-000000000105', 'de000000-0000-4000-8000-000000000002', 'de000000-0000-4000-9000-000000000013', 'demo/v-knit-brown.mp4',     548870, 2, 7),
    ('de000000-0000-4000-a000-000000000106', 'de000000-0000-4000-8000-000000000005', 'de000000-0000-4000-9000-000000000021', 'demo/v-denim-1.mp4',        296878, 2, 7),
    ('de000000-0000-4000-a000-000000000107', 'de000000-0000-4000-8000-000000000001', 'de000000-0000-4000-9000-000000000026', 'demo/v-sneaker-af1.mp4',    378176, 1, 6),
    ('de000000-0000-4000-a000-000000000108', 'de000000-0000-4000-8000-000000000007', 'de000000-0000-4000-9000-000000000031', 'demo/v-boots-chelsea.mp4',  131896, 1, 6)
) AS v(id, owner_id, item_id, storage_path, size_bytes, position, duration_sec);

-- ---------------------------------------------------------
-- 5. いいね・保存・閲覧（探している人の中から、商品ごとに決まった人たちが付ける）
-- ---------------------------------------------------------
CREATE TEMP TABLE demo_pop (n integer, likes integer, saves integer, views integer) ON COMMIT DROP;
INSERT INTO demo_pop VALUES
    (1, 6, 3, 32),
    (2, 5, 3, 33),
    (3, 9, 5, 41),
    (4, 9, 5, 37),
    (5, 8, 5, 39),
    (6, 9, 5, 43),
    (7, 5, 2, 27),
    (8, 11, 5, 42),
    (9, 5, 3, 21),
    (10, 5, 1, 31),
    (11, 6, 2, 36),
    (12, 3, 1, 19),
    (13, 5, 3, 22),
    (14, 6, 2, 31),
    (15, 6, 4, 32),
    (16, 10, 6, 44),
    (17, 10, 6, 44),
    (18, 9, 3, 39),
    (19, 7, 2, 29),
    (20, 5, 1, 25),
    (21, 10, 6, 46),
    (22, 9, 5, 35),
    (23, 3, 1, 25),
    (24, 8, 5, 42),
    (25, 10, 4, 48),
    (26, 11, 5, 48),
    (27, 9, 3, 44),
    (28, 8, 3, 36),
    (29, 7, 4, 27),
    (30, 8, 4, 32),
    (31, 5, 2, 25),
    (32, 2, 1, 20),
    (33, 3, 2, 20),
    (34, 2, 2, 22),
    (35, 3, 2, 25),
    (36, 6, 4, 26),
    (37, 2, 2, 24),
    (38, 6, 2, 28);

INSERT INTO likes (user_id, item_id, created_at)
SELECT b.id, i.id, now() - make_interval(hours => 1 + (abs(hashtext(i.id::text || b.id::text)) % 200))
FROM demo_pop p
JOIN items i ON i.id = ('de000000-0000-4000-9000-' || lpad(p.n::text, 12, '0'))::uuid
CROSS JOIN LATERAL (
    SELECT u.id FROM users u
    WHERE u.id::text LIKE 'de000000-0000-4000-8000-0000000001%' AND u.id <> i.seller_id
    ORDER BY md5(i.id::text || u.id::text) LIMIT p.likes
) AS b;

INSERT INTO item_saves (user_id, item_id, created_at)
SELECT b.id, i.id, now() - make_interval(hours => 1 + (abs(hashtext(b.id::text || i.id::text)) % 200))
FROM demo_pop p
JOIN items i ON i.id = ('de000000-0000-4000-9000-' || lpad(p.n::text, 12, '0'))::uuid
CROSS JOIN LATERAL (
    SELECT u.id FROM users u
    WHERE u.id::text LIKE 'de000000-0000-4000-8000-0000000001%' AND u.id <> i.seller_id
    ORDER BY md5(u.id::text || i.id::text) LIMIT p.saves
) AS b;

INSERT INTO item_views (item_id, user_id, first_viewed_at, last_viewed_at)
SELECT i.id, b.id,
       now() - make_interval(hours => 2 + (abs(hashtext(i.id::text || b.id::text)) % 240)),
       now() - make_interval(hours => 1 + (abs(hashtext(b.id::text || i.id::text)) % 100))
FROM demo_pop p
JOIN items i ON i.id = ('de000000-0000-4000-9000-' || lpad(p.n::text, 12, '0'))::uuid
CROSS JOIN LATERAL (
    SELECT u.id FROM users u
    WHERE u.id::text LIKE 'de000000-0000-4000-8000-0000000001%' AND u.id <> i.seller_id
    ORDER BY md5(i.id::text || u.id::text || 'v') LIMIT LEAST(p.views, 40)
) AS b;

-- ---------------------------------------------------------
-- 6. 需要ログ（search_events）。ここ 14 日で「探している人」が増えていく形：
--    前の週（8〜13 日前）は少なく、今週（0〜6 日前）は多い → 需要インデックスは ▲、ホットのジャンルは「+○%」か「新しく入った」
--    人は 1 行につき 1 人（同じ人は何度検索しても 1 人と数える）。keyword は検索候補（3 人以上が入力したものだけ出る）に使われる。
-- ---------------------------------------------------------
INSERT INTO search_events (
    user_id, event_type, category_code, color_codes, material_codes, height_bucket, height_source, gender_target,
    condition_min, price_min, price_max, source, raw_keyword, created_at)
SELECT ('de000000-0000-4000-8000-' || lpad(e.u::text, 12, '0'))::uuid,
       e.event_type, e.category_code, e.colors, e.materials, e.bucket, e.height_source, e.gender,
       e.cond, e.pmin, e.pmax, e.source, e.keyword,
       now() - make_interval(days => e.days, hours => e.hours)
FROM (VALUES
    (101, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 7400, 15400, NULL, 'レザージャケット', 8, 18),
    (101, 'like', 'jacket', ARRAY['black']::text[], ARRAY['leather']::text[], 170, 'item', 'mens', NULL, NULL, NULL, 'feed', NULL, 4, 19),
    (103, 'zero_result', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 8800, 16200, NULL, 'ライダース', 10, 16),
    (103, 'like', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'item', 'mens', NULL, NULL, NULL, 'search', NULL, 3, 15),
    (105, 'save', 'jacket', ARRAY['black']::text[], ARRAY['leather']::text[], 170, 'filter', 'mens', 3, 7200, 17100, NULL, 'レザージャケット', 8, 15),
    (107, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 8000, 14600, NULL, 'ライダース', 10, 9),
    (107, 'item_save', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'item', 'mens', NULL, NULL, NULL, 'detail', NULL, 4, 13),
    (109, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 8500, 15700, NULL, 'レザージャケット', 8, 19),
    (109, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 8200, 16600, NULL, 'レザージャケット', 0, 5),
    (111, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 8500, 17200, NULL, 'ライダース', 9, 13),
    (111, 'item_save', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'item', 'mens', NULL, NULL, NULL, 'detail', NULL, 0, 4),
    (113, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY['leather']::text[], 170, 'filter', 'mens', 3, 7400, 15700, NULL, 'レザージャケット', 9, 9),
    (117, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 8700, 16300, NULL, 'ライダース', 4, 9),
    (117, 'like', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'item', 'mens', NULL, NULL, NULL, 'search', NULL, 0, 17),
    (118, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 7500, 17100, NULL, NULL, 2, 4),
    (119, 'filtered_search', 'jacket', ARRAY['black']::text[], ARRAY['leather']::text[], 170, 'filter', 'mens', 3, 7600, 16000, NULL, 'ライダース', 2, 11),
    (120, 'zero_result', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 8700, 16200, NULL, NULL, 0, 2),
    (121, 'zero_result', 'jacket', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 7900, 16300, NULL, 'ライダース', 2, 7),
    (104, 'filtered_search', 'knit', ARRAY['brown']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 2900, 6500, NULL, '茶色 ニット', 10, 12),
    (104, 'item_save', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'item', 'womens', NULL, NULL, NULL, 'detail', NULL, 1, 14),
    (106, 'filtered_search', 'knit', ARRAY['brown']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 2800, 6400, NULL, 'ブラウン ニット', 10, 5),
    (108, 'filtered_search', 'knit', ARRAY['brown']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 3100, 5900, NULL, '茶色 ニット', 8, 9),
    (110, 'filtered_search', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 2700, 5400, NULL, 'ブラウン ニット', 11, 17),
    (112, 'filtered_search', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 3300, 6200, NULL, '茶色 ニット', 11, 18),
    (112, 'like', 'knit', ARRAY['brown']::text[], ARRAY['wool']::text[], 155, 'item', 'womens', NULL, NULL, NULL, 'feed', NULL, 5, 5),
    (122, 'zero_result', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 3100, 6400, NULL, 'ブラウン ニット', 2, 16),
    (122, 'like', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'item', 'womens', NULL, NULL, NULL, 'feed', NULL, 5, 11),
    (123, 'filtered_search', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 3000, 5900, NULL, '茶色 ニット', 2, 12),
    (123, 'like', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'item', 'womens', NULL, NULL, NULL, 'feed', NULL, 2, 3),
    (124, 'filtered_search', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 3200, 5500, NULL, 'ブラウン ニット', 0, 15),
    (125, 'zero_result', 'knit', ARRAY['brown']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 2800, 5800, NULL, '茶色 ニット', 0, 3),
    (125, 'item_save', 'knit', ARRAY['brown']::text[], ARRAY[]::text[], 155, 'item', 'womens', NULL, NULL, NULL, 'detail', NULL, 4, 14),
    (107, 'save', 'sneakers', ARRAY['white']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 3700, 8200, NULL, NULL, 9, 17),
    (109, 'filtered_search', 'sneakers', ARRAY['white']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 3700, 8500, NULL, 'ホワイト スニーカー', 11, 17),
    (109, 'item_save', 'sneakers', ARRAY['white']::text[], ARRAY[]::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'detail', NULL, 0, 2),
    (111, 'save', 'sneakers', ARRAY['white']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 4100, 9100, NULL, '白 スニーカー', 9, 6),
    (113, 'filtered_search', 'sneakers', ARRAY['white']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 4400, 9500, NULL, 'ホワイト スニーカー', 9, 0),
    (113, 'item_save', 'sneakers', ARRAY['white']::text[], ARRAY['leather']::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'detail', NULL, 0, 6),
    (115, 'filtered_search', 'sneakers', ARRAY['white']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 4100, 9400, NULL, '白 スニーカー', 12, 14),
    (115, 'filtered_search', 'sneakers', ARRAY['white']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 4000, 9400, NULL, '白 スニーカー', 0, 3),
    (101, 'filtered_search', 'sneakers', ARRAY['white']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 4300, 8300, NULL, 'ホワイト スニーカー', 9, 11),
    (103, 'save', 'sneakers', ARRAY['white']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 3900, 8200, NULL, '白 スニーカー', 9, 9),
    (105, 'filtered_search', 'sneakers', ARRAY['white']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 4200, 9600, NULL, 'ホワイト スニーカー', 13, 1),
    (126, 'filtered_search', 'sneakers', ARRAY['white']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 4300, 8500, NULL, '白 スニーカー', 6, 3),
    (127, 'filtered_search', 'sneakers', ARRAY['white']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 4100, 9500, NULL, 'ホワイト スニーカー', 2, 8),
    (127, 'item_save', 'sneakers', ARRAY['white']::text[], ARRAY[]::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'detail', NULL, 4, 14),
    (128, 'zero_result', 'sneakers', ARRAY['white']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 3700, 8600, NULL, '白 スニーカー', 2, 15),
    (128, 'like', 'sneakers', ARRAY['white']::text[], ARRAY[]::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'feed', NULL, 3, 17),
    (110, 'zero_result', 'denim', ARRAY['blue']::text[], ARRAY['denim']::text[], 170, 'filter', 'unisex', 3, 3300, 6200, NULL, NULL, 9, 20),
    (110, 'filtered_search', 'denim', ARRAY['blue']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 3100, 6000, NULL, 'デニム', 0, 12),
    (112, 'filtered_search', 'denim', ARRAY['blue']::text[], ARRAY['denim']::text[], 170, 'filter', 'unisex', 3, 3000, 6700, NULL, 'デニム', 13, 19),
    (112, 'like', 'denim', ARRAY['blue']::text[], ARRAY['denim']::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'search', NULL, 1, 19),
    (114, 'filtered_search', 'denim', ARRAY['blue']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 3100, 6800, NULL, 'デニム', 10, 23),
    (114, 'like', 'denim', ARRAY['blue']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'feed', NULL, 4, 10),
    (116, 'save', 'denim', ARRAY['blue']::text[], ARRAY['denim']::text[], 170, 'filter', 'unisex', 3, 3000, 7100, NULL, 'デニム', 7, 11),
    (102, 'filtered_search', 'denim', ARRAY['blue']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 3000, 6200, NULL, 'デニム', 7, 15),
    (102, 'like', 'denim', ARRAY['blue']::text[], ARRAY['denim']::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'feed', NULL, 2, 7),
    (129, 'filtered_search', 'denim', ARRAY['blue']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 3300, 6400, NULL, NULL, 5, 1),
    (130, 'zero_result', 'denim', ARRAY['blue']::text[], ARRAY['denim']::text[], 170, 'filter', 'unisex', 3, 3000, 7000, NULL, 'デニム', 0, 1),
    (130, 'item_save', 'denim', ARRAY['blue']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'detail', NULL, 3, 17),
    (131, 'save', 'denim', ARRAY['blue']::text[], ARRAY['denim']::text[], 170, 'filter', 'unisex', 3, 3300, 6500, NULL, 'デニム', 6, 3),
    (131, 'like', 'denim', ARRAY['blue']::text[], ARRAY['denim']::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'search', NULL, 5, 3),
    (113, 'filtered_search', 'coat', ARRAY['brown']::text[], ARRAY[]::text[], 160, 'filter', 'womens', 3, 4700, 10200, NULL, 'ファーコート', 8, 13),
    (113, 'filtered_search', 'coat', ARRAY['brown']::text[], ARRAY['polyester']::text[], 160, 'filter', 'womens', 3, 5000, 10300, NULL, 'ファーコート', 6, 5),
    (115, 'save', 'coat', ARRAY['brown']::text[], ARRAY[]::text[], 160, 'filter', 'womens', 3, 4500, 9600, NULL, 'ファーコート', 11, 13),
    (115, 'filtered_search', 'coat', ARRAY['brown']::text[], ARRAY[]::text[], 160, 'filter', 'womens', 3, 5300, 10400, NULL, 'ファーコート', 3, 20),
    (101, 'filtered_search', 'coat', ARRAY['brown']::text[], ARRAY[]::text[], 160, 'filter', 'womens', 3, 5200, 10400, NULL, 'ファーコート', 10, 22),
    (101, 'like', 'coat', ARRAY['brown']::text[], ARRAY[]::text[], 160, 'item', 'womens', NULL, NULL, NULL, 'feed', NULL, 5, 17),
    (132, 'save', 'coat', ARRAY['brown']::text[], ARRAY['polyester']::text[], 160, 'filter', 'womens', 3, 4700, 9600, NULL, 'ファーコート', 3, 2),
    (133, 'filtered_search', 'coat', ARRAY['brown']::text[], ARRAY['polyester']::text[], 160, 'filter', 'womens', 3, 5500, 9300, NULL, 'ファーコート', 5, 12),
    (133, 'like', 'coat', ARRAY['brown']::text[], ARRAY[]::text[], 160, 'item', 'womens', NULL, NULL, NULL, 'feed', NULL, 0, 17),
    (134, 'filtered_search', 'coat', ARRAY['brown']::text[], ARRAY['polyester']::text[], 160, 'filter', 'womens', 3, 5100, 10000, NULL, 'ファーコート', 0, 9),
    (135, 'save', 'coat', ARRAY['brown']::text[], ARRAY['polyester']::text[], 160, 'filter', 'womens', 3, 4700, 10800, NULL, 'ファーコート', 2, 18),
    (116, 'filtered_search', 'down_jacket', ARRAY['white']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 2, 7400, 12700, NULL, '白 ダウン', 8, 14),
    (102, 'zero_result', 'down_jacket', ARRAY['white']::text[], ARRAY['nylon']::text[], 170, 'filter', 'unisex', 2, 7600, 12200, NULL, 'ダウンジャケット', 7, 11),
    (102, 'item_save', 'down_jacket', ARRAY['white']::text[], ARRAY['nylon']::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'detail', NULL, 4, 19),
    (104, 'filtered_search', 'down_jacket', ARRAY['white']::text[], ARRAY['nylon']::text[], 170, 'filter', 'unisex', 2, 7000, 11900, NULL, '白 ダウン', 9, 1),
    (136, 'save', 'down_jacket', ARRAY['white']::text[], ARRAY['nylon']::text[], 170, 'filter', 'unisex', 2, 6600, 12100, NULL, 'ダウンジャケット', 1, 10),
    (137, 'zero_result', 'down_jacket', ARRAY['white']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 2, 7200, 13400, NULL, NULL, 6, 10),
    (137, 'item_save', 'down_jacket', ARRAY['white']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'detail', NULL, 3, 3),
    (138, 'filtered_search', 'down_jacket', ARRAY['white']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 2, 6700, 13100, NULL, 'ダウンジャケット', 3, 13),
    (139, 'filtered_search', 'down_jacket', ARRAY['white']::text[], ARRAY['nylon']::text[], 170, 'filter', 'unisex', 2, 6800, 13500, NULL, '白 ダウン', 2, 11),
    (139, 'item_save', 'down_jacket', ARRAY['white']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'detail', NULL, 3, 4),
    (140, 'save', 'down_jacket', ARRAY['white']::text[], ARRAY['nylon']::text[], 170, 'filter', 'unisex', 2, 7600, 12000, NULL, 'ダウンジャケット', 4, 2),
    (140, 'like', 'down_jacket', ARRAY['white']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'search', NULL, 2, 13),
    (103, 'save', 'tshirt', ARRAY['white']::text[], ARRAY['cotton']::text[], 170, 'filter', 'unisex', 3, 800, 2400, NULL, '白T', 10, 14),
    (103, 'like', 'tshirt', ARRAY['white']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'feed', NULL, 3, 12),
    (105, 'zero_result', 'tshirt', ARRAY['white']::text[], ARRAY['cotton']::text[], 170, 'filter', 'unisex', 3, 800, 2500, NULL, '無地 Tシャツ', 8, 17),
    (105, 'like', 'tshirt', ARRAY['white']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'search', NULL, 1, 1),
    (107, 'filtered_search', 'tshirt', ARRAY['white']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 800, 2700, NULL, '白T', 10, 8),
    (107, 'filtered_search', 'tshirt', ARRAY['white']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 800, 2300, NULL, '白T', 1, 10),
    (109, 'filtered_search', 'tshirt', ARRAY['white']::text[], ARRAY['cotton']::text[], 170, 'filter', 'unisex', 3, 900, 2400, NULL, '無地 Tシャツ', 7, 21),
    (111, 'filtered_search', 'tshirt', ARRAY['white']::text[], ARRAY['cotton']::text[], 170, 'filter', 'unisex', 3, 700, 2500, NULL, '白T', 8, 7),
    (117, 'filtered_search', 'tshirt', ARRAY['white']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 700, 2500, NULL, '無地 Tシャツ', 5, 5),
    (117, 'item_save', 'tshirt', ARRAY['white']::text[], ARRAY['cotton']::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'detail', NULL, 6, 7),
    (118, 'filtered_search', 'tshirt', ARRAY['white']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 700, 2400, NULL, '白T', 6, 8),
    (119, 'filtered_search', 'tshirt', ARRAY['white']::text[], ARRAY['cotton']::text[], 170, 'filter', 'unisex', 3, 800, 2300, NULL, '無地 Tシャツ', 3, 3),
    (120, 'filtered_search', 'tshirt', ARRAY['white']::text[], ARRAY['cotton']::text[], 170, 'filter', 'unisex', 3, 800, 2700, NULL, '白T', 1, 8),
    (106, 'filtered_search', 'hoodie', ARRAY['black']::text[], ARRAY['cotton']::text[], 175, 'filter', 'unisex', 3, 2000, 4400, NULL, '黒 パーカー', 8, 18),
    (106, 'filtered_search', 'hoodie', ARRAY['black']::text[], ARRAY['cotton']::text[], 175, 'filter', 'unisex', 3, 2000, 4300, NULL, '黒 パーカー', 0, 4),
    (108, 'save', 'hoodie', ARRAY['black']::text[], ARRAY[]::text[], 175, 'filter', 'unisex', 3, 2100, 4300, NULL, '黒 パーカー', 9, 17),
    (110, 'filtered_search', 'hoodie', ARRAY['black']::text[], ARRAY['cotton']::text[], 175, 'filter', 'unisex', 3, 2000, 4300, NULL, '黒 パーカー', 11, 15),
    (121, 'save', 'hoodie', ARRAY['black']::text[], ARRAY['cotton']::text[], 175, 'filter', 'unisex', 3, 2100, 4300, NULL, '黒 パーカー', 3, 3),
    (122, 'filtered_search', 'hoodie', ARRAY['black']::text[], ARRAY[]::text[], 175, 'filter', 'unisex', 3, 2100, 4200, NULL, '黒 パーカー', 4, 17),
    (122, 'like', 'hoodie', ARRAY['black']::text[], ARRAY['cotton']::text[], 175, 'item', 'unisex', NULL, NULL, NULL, 'feed', NULL, 4, 7),
    (123, 'filtered_search', 'hoodie', ARRAY['black']::text[], ARRAY['cotton']::text[], 175, 'filter', 'unisex', 3, 2100, 4600, NULL, '黒 パーカー', 3, 4),
    (123, 'like', 'hoodie', ARRAY['black']::text[], ARRAY[]::text[], 175, 'item', 'unisex', NULL, NULL, NULL, 'search', NULL, 1, 6),
    (109, 'filtered_search', 'pants', ARRAY['beige']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 2600, 5400, NULL, 'チノパン', 11, 19),
    (111, 'filtered_search', 'pants', ARRAY['beige']::text[], ARRAY['cotton']::text[], 170, 'filter', 'mens', 3, 2700, 5100, NULL, NULL, 8, 22),
    (124, 'filtered_search', 'pants', ARRAY['beige']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 2400, 4900, NULL, NULL, 0, 18),
    (125, 'filtered_search', 'pants', ARRAY['beige']::text[], ARRAY['cotton']::text[], 170, 'filter', 'mens', 3, 2300, 5100, NULL, 'チノパン', 1, 17),
    (125, 'item_save', 'pants', ARRAY['beige']::text[], ARRAY[]::text[], 170, 'item', 'mens', NULL, NULL, NULL, 'detail', NULL, 6, 13),
    (126, 'save', 'pants', ARRAY['beige']::text[], ARRAY['cotton']::text[], 170, 'filter', 'mens', 3, 2500, 5300, NULL, 'チノパン', 6, 8),
    (112, 'save', 'leather_shoes', ARRAY['brown']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 4600, 8800, NULL, '革靴', 13, 20),
    (114, 'filtered_search', 'leather_shoes', ARRAY['brown']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 5000, 9100, NULL, NULL, 11, 22),
    (116, 'zero_result', 'leather_shoes', ARRAY['brown']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 4500, 8500, NULL, NULL, 8, 8),
    (127, 'filtered_search', 'leather_shoes', ARRAY['brown']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 5200, 9200, NULL, '革靴', 1, 6),
    (128, 'zero_result', 'leather_shoes', ARRAY['brown']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 5100, 9400, NULL, '革靴', 2, 17),
    (128, 'like', 'leather_shoes', ARRAY['brown']::text[], ARRAY['leather']::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'search', NULL, 0, 8),
    (129, 'zero_result', 'leather_shoes', ARRAY['brown']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 4700, 9700, NULL, '革靴', 0, 6),
    (115, 'filtered_search', 'boots', ARRAY['black']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 5500, 10600, NULL, NULL, 9, 10),
    (115, 'like', 'boots', ARRAY['black']::text[], ARRAY['leather']::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'feed', NULL, 1, 7),
    (130, 'filtered_search', 'boots', ARRAY['black']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 5900, 10800, NULL, 'ブーツ', 2, 18),
    (131, 'filtered_search', 'boots', ARRAY['black']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 6500, 10200, NULL, 'ブーツ', 2, 10),
    (131, 'like', 'boots', ARRAY['black']::text[], ARRAY[]::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'feed', NULL, 1, 10),
    (132, 'filtered_search', 'boots', ARRAY['black']::text[], ARRAY['leather']::text[], 175, 'filter', 'mens', 3, 6000, 11300, NULL, 'ブーツ', 2, 12),
    (132, 'item_save', 'boots', ARRAY['black']::text[], ARRAY[]::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'detail', NULL, 0, 6),
    (133, 'zero_result', 'sandals', ARRAY['black']::text[], ARRAY['leather']::text[], 170, 'filter', 'unisex', 3, 2500, 5300, NULL, NULL, 2, 8),
    (133, 'like', 'sandals', ARRAY['black']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'feed', NULL, 4, 6),
    (134, 'filtered_search', 'sandals', ARRAY['black']::text[], ARRAY[]::text[], 170, 'filter', 'unisex', 3, 2300, 4800, NULL, NULL, 5, 17),
    (134, 'like', 'sandals', ARRAY['black']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'search', NULL, 0, 18),
    (135, 'filtered_search', 'sandals', ARRAY['black']::text[], ARRAY['leather']::text[], 170, 'filter', 'unisex', 3, 2600, 5200, NULL, 'サンダル', 2, 10),
    (135, 'like', 'sandals', ARRAY['black']::text[], ARRAY[]::text[], 170, 'item', 'unisex', NULL, NULL, NULL, 'search', NULL, 4, 11),
    (136, 'filtered_search', 'sandals', ARRAY['black']::text[], ARRAY['leather']::text[], 170, 'filter', 'unisex', 3, 2400, 5500, NULL, 'サンダル', 0, 15),
    (105, 'filtered_search', 'one_piece', ARRAY['black']::text[], ARRAY[]::text[], 160, 'filter', 'womens', 2, 2600, 5800, NULL, '黒 ワンピース', 8, 7),
    (107, 'save', 'one_piece', ARRAY['black']::text[], ARRAY['polyester']::text[], 160, 'filter', 'womens', 2, 2600, 5600, NULL, '黒 ワンピース', 11, 15),
    (137, 'zero_result', 'one_piece', ARRAY['black']::text[], ARRAY['polyester']::text[], 160, 'filter', 'womens', 2, 2400, 5100, NULL, '黒 ワンピース', 2, 4),
    (137, 'like', 'one_piece', ARRAY['black']::text[], ARRAY[]::text[], 160, 'item', 'womens', NULL, NULL, NULL, 'feed', NULL, 0, 11),
    (138, 'filtered_search', 'one_piece', ARRAY['black']::text[], ARRAY['polyester']::text[], 160, 'filter', 'womens', 2, 2700, 5200, NULL, '黒 ワンピース', 3, 17),
    (138, 'item_save', 'one_piece', ARRAY['black']::text[], ARRAY['polyester']::text[], 160, 'item', 'womens', NULL, NULL, NULL, 'detail', NULL, 1, 1),
    (139, 'filtered_search', 'one_piece', ARRAY['black']::text[], ARRAY[]::text[], 160, 'filter', 'womens', 2, 2700, 5200, NULL, '黒 ワンピース', 6, 11),
    (108, 'zero_result', 'knit', ARRAY['white']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 3200, 5800, NULL, '白 ニット', 13, 5),
    (110, 'zero_result', 'knit', ARRAY['white']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 3100, 5200, NULL, '白 ニット', 9, 0),
    (110, 'like', 'knit', ARRAY['white']::text[], ARRAY[]::text[], 155, 'item', 'womens', NULL, NULL, NULL, 'feed', NULL, 0, 12),
    (140, 'filtered_search', 'knit', ARRAY['white']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 3000, 5700, NULL, '白 ニット', 0, 5),
    (117, 'filtered_search', 'knit', ARRAY['white']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 2700, 5000, NULL, '白 ニット', 0, 20),
    (111, 'filtered_search', 'knit', ARRAY['green']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 2900, 5800, NULL, 'グリーン ニット', 13, 16),
    (118, 'filtered_search', 'knit', ARRAY['green']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 3200, 5200, NULL, 'グリーン ニット', 0, 1),
    (118, 'like', 'knit', ARRAY['green']::text[], ARRAY[]::text[], 155, 'item', 'womens', NULL, NULL, NULL, 'search', NULL, 2, 18),
    (119, 'filtered_search', 'knit', ARRAY['green']::text[], ARRAY['wool']::text[], 155, 'filter', 'womens', 3, 2700, 5300, NULL, 'グリーン ニット', 1, 10),
    (120, 'zero_result', 'knit', ARRAY['green']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 3200, 5100, NULL, 'グリーン ニット', 3, 3),
    (120, 'item_save', 'knit', ARRAY['green']::text[], ARRAY['wool']::text[], 155, 'item', 'womens', NULL, NULL, NULL, 'detail', NULL, 1, 2),
    (114, 'zero_result', 'coat', ARRAY['beige']::text[], ARRAY['wool']::text[], 175, 'filter', 'mens', 3, 8500, 14800, NULL, 'チェスターコート', 11, 7),
    (114, 'filtered_search', 'coat', ARRAY['beige']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 7800, 15400, NULL, 'チェスターコート', 4, 18),
    (116, 'filtered_search', 'coat', ARRAY['beige']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 8700, 15300, NULL, 'チェスターコート', 7, 20),
    (116, 'like', 'coat', ARRAY['beige']::text[], ARRAY['wool']::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'feed', NULL, 0, 5),
    (121, 'filtered_search', 'coat', ARRAY['beige']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 8000, 12700, NULL, 'チェスターコート', 3, 5),
    (122, 'filtered_search', 'coat', ARRAY['beige']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 8600, 13200, NULL, 'チェスターコート', 5, 14),
    (122, 'item_save', 'coat', ARRAY['beige']::text[], ARRAY['wool']::text[], 175, 'item', 'mens', NULL, NULL, NULL, 'detail', NULL, 1, 1),
    (123, 'save', 'coat', ARRAY['beige']::text[], ARRAY[]::text[], 175, 'filter', 'mens', 3, 8300, 14400, NULL, 'チェスターコート', 1, 3),
    (131, 'filtered_search', 'skirt', ARRAY['pink']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 2500, 4500, NULL, 'プリーツスカート', 1, 8),
    (132, 'filtered_search', 'skirt', ARRAY['pink']::text[], ARRAY[]::text[], 155, 'filter', 'womens', 3, 2500, 5200, NULL, 'プリーツスカート', 0, 10),
    (133, 'filtered_search', 'mountain_parka', ARRAY['khaki']::text[], ARRAY[]::text[], 170, 'filter', 'mens', 3, 6400, 10100, NULL, NULL, 0, 13)
) AS e(u, event_type, category_code, colors, materials, bucket, height_source, gender, cond, pmin, pmax, source, keyword, days, hours);

-- ---------------------------------------------------------
-- 7. 需要の集計回（demand_snapshots）：7 日前・1 日前・いま の 3 回分
--    本物は 15 分ごとの定期ジョブが作る。定期ジョブが動く前でも、ホームの「いまホット」と「急上昇」が見えるように、
--    その時刻にジョブが動いていたら作ったはずの行を、ビューと同じ計算（本物の検索ログも含む）で作る。
--    snapshot_at の末尾を 777777 マイクロ秒にして目印にする（消すのはこの目印の行だけ）。
-- ---------------------------------------------------------
CREATE FUNCTION pg_temp.demo_snapshot(as_of timestamptz) RETURNS void AS $$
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

-- 急上昇の「1 週間前の回」（GET /demand/rankings の growthBase=7d。いちばん新しい回の 7 日前に、前後 2 日でいちばん近い回）：
-- 流し直したとき、その範囲に定期ジョブの回が残っていると、それは前回のデモのログを数えた回なので、いまと同じ人数になり
-- すべて「横ばい」に見えてしまう（2026-11-16 に本番で確認）。そこで、比べる前の回に選ばれうる範囲（いまの 9〜5 日前）の
-- 回を消し、7〜5 日前に 1 時間ごとのデモの回を作り直す。流してから約 2 日のあいだ、急上昇が正しく見える
-- （発表の前日に流し直す）。集計回は検索ログから作った「まとめ」なので、消しても本物のユーザーの検索ログは消えない。
-- 集計回を読むのは「いちばん新しい回」「その前の回」「比べる前の回」だけで、日ごとの履歴を出す画面はない。
DELETE FROM demand_snapshots
WHERE snapshot_at BETWEEN now() - interval '9 days' AND now() - interval '5 days';
SELECT pg_temp.demo_snapshot(date_trunc('second', now()) - interval '7 days' + h * interval '1 hour' + interval '777777 microseconds')
FROM generate_series(0, 48) AS h;
SELECT pg_temp.demo_snapshot(date_trunc('second', now()) - interval '1 day'  + interval '777777 microseconds');
SELECT pg_temp.demo_snapshot(date_trunc('second', now()) - interval '1 second' + interval '777777 microseconds');

-- ---------------------------------------------------------
-- 8. ピックアップの掲載（PR 枠）。デモの商品 3 件を「掲載中」にする（出品者 1 が 2 件・出品者 3 が 1 件。上限は 1 人 3 件）
--    ホームの、カテゴリが合う行（ジャケット・ニット・スニーカー）に「PR」付きで混ざる。1 日前に始めた 30 日の掲載。
--    固定の商品 ID だけを入れる（本物の商品には触らない）。流し直しは、冒頭で消してからここで入れ直す
-- ---------------------------------------------------------
INSERT INTO item_promotions (item_id, seller_id, started_at, ends_at)
SELECT i.id, i.seller_id, now() - interval '1 day', now() + interval '29 days'
FROM items i
WHERE i.id IN ('de000000-0000-4000-9000-000000000001',   -- ブラックのレザーライダースジャケット
               'de000000-0000-4000-9000-000000000019',   -- ブラックのVネックニット
               'de000000-0000-4000-9000-000000000026')   -- NIKE エアフォース1 ホワイト
  AND i.status = 'listed'
ON CONFLICT (item_id) DO UPDATE SET started_at = EXCLUDED.started_at, ends_at = EXCLUDED.ends_at;

COMMIT;
