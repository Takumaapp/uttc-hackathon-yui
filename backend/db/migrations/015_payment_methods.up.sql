-- 015_payment_methods.up.sql
-- 支払い方法の選択（疑似決済のまま。requirements.md「支払い方法と売上金の決定事項」、api-design.md 4.9・4.10、db-design.md 1.12）。
--
-- transactions.payment_method：card（クレジットカード）/ konbini（コンビニ払い）/ balance（売上金）。
-- 'mock' は 015 より前の取引の値（既存の行はそのまま 'mock'）。新しい購入では使わない。
-- 売上金は保存せず、取引（完了した売上 − 売上金で払った購入）から計算する。

BEGIN;

ALTER TABLE transactions
    ADD COLUMN payment_method text NOT NULL DEFAULT 'mock'
        CHECK (payment_method IN ('mock', 'card', 'konbini', 'balance'));

-- 売上金の計算（完了した売上・売上金で払った購入）を速くする
CREATE INDEX transactions_balance_buyer_idx ON transactions (buyer_id) WHERE payment_method = 'balance';

COMMIT;
