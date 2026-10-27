-- 004_item_save_weight.up.sql
-- 需要の行動に「商品の保存（ブックマーク）」を足す（2026-10-26 オーナー決定、requirements.md 5 章）。
-- 重みは検索条件の保存と同じ 3（「この商品が欲しい」というはっきりした合図のため）。
-- search_events.event_type は demand_event_weights への外部キーなので、行を足すだけで記録できるようになる
-- （event_type に CHECK 制約はない）。保存の機能そのものは別の PR で作る。

BEGIN;

INSERT INTO demand_event_weights (event_type, weight, description_ja) VALUES
    ('item_save', 3, '商品の保存')
ON CONFLICT (event_type) DO NOTHING;

COMMIT;
