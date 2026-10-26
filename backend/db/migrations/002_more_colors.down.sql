-- 002_more_colors.down.sql
-- 足した色を消す。その色を使っている商品・検索ログがあると外部キーで止まるので、先に付け替えること。

BEGIN;

UPDATE colors SET sort_order = 14 WHERE code = 'multi';
DELETE FROM colors WHERE code IN ('orange', 'silver', 'gold');

COMMIT;
