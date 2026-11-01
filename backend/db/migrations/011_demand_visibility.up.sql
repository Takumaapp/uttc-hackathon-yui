-- 011_demand_visibility：需要の見える化（探している人のタグ・マイページの数字）のための足し算だけ。
-- 自分の出品の「保存 ○」を商品ごとに数えるためのインデックス。item_saves の主キーは (user_id, item_id) で、
-- 商品ごとに数えるには使えないため（likes には likes_item_idx がすでにある）。
-- 「探している人」は search_events_category_created_idx (category_code, created_at) で数えるので、需要ログには足さない。
CREATE INDEX IF NOT EXISTS item_saves_item_idx ON item_saves (item_id);
