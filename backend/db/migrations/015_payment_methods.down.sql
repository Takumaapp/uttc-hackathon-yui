-- 015_payment_methods.down.sql
BEGIN;

DROP INDEX IF EXISTS transactions_balance_buyer_idx;
ALTER TABLE transactions DROP COLUMN payment_method;

COMMIT;
