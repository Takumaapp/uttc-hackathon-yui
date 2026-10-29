-- 006_transaction_reviews.up.sql
-- 購入・取引の PR で足したもの（db-design.md「追記（2026-10-29）：購入・取引の PR」）。
--   1. 評価を「良い・普通・悪い」の 3 段階にする（requirements.md「取引の評価」）。001 では good / bad の 2 択だった。
--   2. 「評価は実際に取引した相手しか付けられない」を DB で保証する（requirements.md のリスク表）。
--      001 の reviews は「どの取引か」は持っていたが、評価した人・された人がその取引の買い手・出品者かは確かめていなかった。

BEGIN;

-- 1. 3 段階の評価
ALTER TABLE reviews DROP CONSTRAINT IF EXISTS reviews_rating_check;
ALTER TABLE reviews ADD CONSTRAINT reviews_rating_check CHECK (rating IN ('good', 'normal', 'bad'));

-- 2. 評価した人・された人は、その取引の当事者だけ
--    立場（reviewer_role）から「この評価の買い手・出品者」を自動で計算する列を作り、
--    (取引 ID, 買い手, 出品者) の組が transactions に本当にあることを外部キーで確かめる。
--    アプリはこの 2 列を書かない（GENERATED なので DB が埋める）。
ALTER TABLE transactions ADD CONSTRAINT transactions_parties_uq UNIQUE (id, buyer_id, seller_id);

ALTER TABLE reviews
    ADD COLUMN tx_buyer_id  uuid GENERATED ALWAYS AS
        (CASE WHEN reviewer_role = 'buyer' THEN reviewer_id ELSE reviewee_id END) STORED,
    ADD COLUMN tx_seller_id uuid GENERATED ALWAYS AS
        (CASE WHEN reviewer_role = 'buyer' THEN reviewee_id ELSE reviewer_id END) STORED;

ALTER TABLE reviews ADD CONSTRAINT reviews_parties_fk
    FOREIGN KEY (transaction_id, tx_buyer_id, tx_seller_id)
    REFERENCES transactions (id, buyer_id, seller_id);

COMMIT;
