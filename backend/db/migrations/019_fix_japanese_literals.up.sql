-- 019_fix_japanese_literals.up.sql
-- 本番 DB で日本語の値が文字化けしたものを、正しい文字に直す（2026-11-08）。
--
-- 原因：010・012・014・016 を本番に流したとき、Windows PowerShell 5.1 のパイプ（Get-Content | docker … psql）で
--       SQL を渡したため、日本語が UTF-8 のまま届かなかった。
-- 影響：users.prefecture の CHECK（014）が化けた文字の一覧になり、どの都道府県も保存できなかった。
--       demand_event_weights.description_ja（010・012・016）も化けた（画面には出ていない）。
-- 手元の DB など、もともと正しい DB に流しても、同じ値で作り直すだけなので変わらない。

BEGIN;

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_prefecture_check;
ALTER TABLE users
    ADD CONSTRAINT users_prefecture_check CHECK (prefecture IN (
        '北海道', '青森県', '岩手県', '宮城県', '秋田県', '山形県', '福島県',
        '茨城県', '栃木県', '群馬県', '埼玉県', '千葉県', '東京都', '神奈川県',
        '新潟県', '富山県', '石川県', '福井県', '山梨県', '長野県', '岐阜県', '静岡県', '愛知県',
        '三重県', '滋賀県', '京都府', '大阪府', '兵庫県', '奈良県', '和歌山県',
        '鳥取県', '島根県', '岡山県', '広島県', '山口県',
        '徳島県', '香川県', '愛媛県', '高知県',
        '福岡県', '佐賀県', '長崎県', '熊本県', '大分県', '宮崎県', '鹿児島県', '沖縄県'));

UPDATE demand_event_weights SET description_ja = '商品への公開の質問' WHERE event_type = 'comment';
UPDATE demand_event_weights SET description_ja = '探してます投稿' WHERE event_type = 'wanted_post';
UPDATE demand_event_weights SET description_ja = '値下げ交渉（値段つきの提案）' WHERE event_type = 'price_offer';

COMMIT;
