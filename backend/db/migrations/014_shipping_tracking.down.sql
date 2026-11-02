-- 014_shipping_tracking.down.sql（014 の取り消し）

BEGIN;

ALTER TABLE transactions
    DROP CONSTRAINT transactions_tracking_after_ship,
    DROP CONSTRAINT transactions_tracking_pair,
    DROP COLUMN tracking_number,
    DROP COLUMN carrier;

ALTER TABLE users DROP COLUMN prefecture;

COMMIT;
