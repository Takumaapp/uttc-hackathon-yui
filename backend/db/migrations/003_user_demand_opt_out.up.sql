-- 003_user_demand_opt_out.up.sql
-- 「自分の検索を需要に含めない」設定（requirements.md の「需要に含めない設定」）を users に足す。
-- 001 は直さず、足したい列はこのように新しい番号のファイルで追加する。

BEGIN;

-- true の人の行動は search_events に記録しない（「あなたの検索から生まれた新着」も届かなくなる）
ALTER TABLE users ADD COLUMN demand_opt_out boolean NOT NULL DEFAULT false;

COMMIT;
