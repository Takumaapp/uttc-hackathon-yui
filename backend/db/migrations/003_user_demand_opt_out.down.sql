-- 003_user_demand_opt_out.down.sql（003 の取り消し）

BEGIN;

ALTER TABLE users DROP COLUMN IF EXISTS demand_opt_out;

COMMIT;
