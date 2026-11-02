-- 014_shipping_tracking.up.sql
-- 配送の追跡番号と到着の目安（requirements.md「配送の追跡と到着目安の決定事項」、api-design.md 4.1・4.9、db-design.md 1.1・1.12）。
--
-- 1. users.prefecture：任意の都道府県（名前。47 のどれか）。住所は持たない。到着日数の目安にだけ使う。
-- 2. transactions.carrier / tracking_number：出品者が発送のとき（または発送のあと）に入れる運送会社と追跡番号。
--    2 つは「両方ある」か「両方ない」。発送の前には入れられない（shipped_at は 001 からある）。

BEGIN;

ALTER TABLE users
    ADD COLUMN prefecture text CHECK (prefecture IN (
        '北海道', '青森県', '岩手県', '宮城県', '秋田県', '山形県', '福島県',
        '茨城県', '栃木県', '群馬県', '埼玉県', '千葉県', '東京都', '神奈川県',
        '新潟県', '富山県', '石川県', '福井県', '山梨県', '長野県', '岐阜県', '静岡県', '愛知県',
        '三重県', '滋賀県', '京都府', '大阪府', '兵庫県', '奈良県', '和歌山県',
        '鳥取県', '島根県', '岡山県', '広島県', '山口県',
        '徳島県', '香川県', '愛媛県', '高知県',
        '福岡県', '佐賀県', '長崎県', '熊本県', '大分県', '宮崎県', '鹿児島県', '沖縄県'));

ALTER TABLE transactions
    ADD COLUMN carrier         text CHECK (carrier IN ('yamato', 'sagawa', 'japanpost', 'other')),
    ADD COLUMN tracking_number text CHECK (tracking_number ~ '^[0-9]([0-9-]*[0-9])?$' AND char_length(tracking_number) <= 30),
    ADD CONSTRAINT transactions_tracking_pair CHECK ((carrier IS NULL) = (tracking_number IS NULL)),
    ADD CONSTRAINT transactions_tracking_after_ship CHECK (carrier IS NULL OR shipped_at IS NOT NULL);

COMMIT;
