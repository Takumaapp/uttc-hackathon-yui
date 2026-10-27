-- 005_item_hidden_at.up.sql
-- 商品の「非表示」（requirements.md「出品の取り下げ」：取引・DM の履歴がある商品は削除せず非表示にする）。
-- DELETE /api/items/{itemId} で、履歴がある商品は行を消さずに hidden_at を入れる。
-- 非表示の商品は、検索・詳細・自分の出品一覧のどこにも出さない（取引・DM の画面からは引き続き参照される）。

BEGIN;

ALTER TABLE items ADD COLUMN hidden_at timestamptz;

-- 非表示にした商品は買えないように、出品中のままにはしない
ALTER TABLE items ADD CONSTRAINT items_hidden_not_listed CHECK (hidden_at IS NULL OR status <> 'listed');

COMMIT;
