-- 002_more_colors.up.sql
-- 色の選択肢を見直し：服・靴でよく使う オレンジ・シルバー・ゴールド を足す。
-- マルチカラー（柄物）は「その他」に近いので、いちばん最後に並べる。
-- 色を細かくしすぎると需要が分散して人数が集まらないため、
-- ボルドー→レッド、キャメル→ブラウンのような近い色は Gemini の正規化でまとめる。

BEGIN;

INSERT INTO colors (code, name_ja, hex, sort_order) VALUES
    ('orange', 'オレンジ', '#E8833A', 14),
    ('silver', 'シルバー', '#B9BDC4', 15),
    ('gold',   'ゴールド', '#C9A44C', 16)
ON CONFLICT (code) DO NOTHING;

UPDATE colors SET sort_order = 17 WHERE code = 'multi';

COMMIT;
