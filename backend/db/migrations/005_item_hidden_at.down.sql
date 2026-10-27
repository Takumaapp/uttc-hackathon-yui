-- 005_item_hidden_at.down.sql（005 の取り消し）

BEGIN;

ALTER TABLE items DROP CONSTRAINT IF EXISTS items_hidden_not_listed;
ALTER TABLE items DROP COLUMN IF EXISTS hidden_at;

COMMIT;
