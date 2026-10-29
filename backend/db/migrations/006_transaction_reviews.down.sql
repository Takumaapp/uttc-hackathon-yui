-- 006_transaction_reviews.down.sql（006 の取り消し）
-- ※ 'normal' の評価が入っていると、2 択の CHECK に戻せずに失敗する（先に消すか直す）。

BEGIN;

ALTER TABLE reviews DROP CONSTRAINT IF EXISTS reviews_parties_fk;
ALTER TABLE reviews DROP COLUMN IF EXISTS tx_seller_id;
ALTER TABLE reviews DROP COLUMN IF EXISTS tx_buyer_id;
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_parties_uq;

ALTER TABLE reviews DROP CONSTRAINT IF EXISTS reviews_rating_check;
ALTER TABLE reviews ADD CONSTRAINT reviews_rating_check CHECK (rating IN ('good', 'bad'));

COMMIT;
