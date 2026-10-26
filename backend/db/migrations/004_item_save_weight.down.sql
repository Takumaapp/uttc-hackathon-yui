-- 004_item_save_weight.down.sql（004 の取り消し）
-- item_save の需要ログ（search_events）が残っていると外部キーで止まるので、先に消すこと。

BEGIN;

DELETE FROM demand_event_weights WHERE event_type = 'item_save';

COMMIT;
