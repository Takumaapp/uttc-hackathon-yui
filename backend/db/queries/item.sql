-- name: SearchItems :many
-- 商品の検索・一覧（GET /api/items）。
-- 絞り込みは「パラメータが NULL ならその条件は使わない」形にして、1 本の SQL にまとめている。
-- 並び替えも CASE で切り替える（並び替えごとに SQL を分けると、同じ絞り込みを 7 回書くことになるため）。
--
-- 並び替えに使う「需要」（demand_people）は、as_of 以前でいちばん新しい需要の集計回（demand_snapshots）から、
-- この商品に合うジャンルの「探している人数」のいちばん大きい値をとる（読み取り専用の JOIN の例外。architecture.md）。
-- as_of は 1 ページ目を読んだ時刻（2 ページ目以降はカーソルに入れて同じ値を送る）。こうすると、途中で集計が
-- 更新されても・時間がたっても、おすすめ順の点数がページの間で変わらず、keyset の続きが正しく読める。
-- 人数そのものは返さない（3 人未満を「少数」にする決まりは demand usecase の 1 か所だけにするため）。
WITH matched AS (
    SELECT
        i.id,
        i.title,
        i.price,
        i.status,
        i.listed_at,
        i.category_code,
        i.color_code,
        i.gender_target,
        i.fit_height_min,
        i.fit_height_max,
        (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS like_count,
        -- 閲覧数：見た人の数（同じ人は 1 回。item_views は 1 人 1 行）
        (SELECT count(*) FROM item_views v WHERE v.item_id = i.id)::integer AS view_count,
        EXISTS (SELECT 1 FROM likes l WHERE l.item_id = i.id AND l.user_id = sqlc.narg(viewer_id)::uuid) AS liked_by_me,
        EXISTS (SELECT 1 FROM item_saves s WHERE s.item_id = i.id AND s.user_id = sqlc.narg(viewer_id)::uuid) AS saved_by_me,
        EXISTS (
            SELECT 1 FROM item_media m WHERE m.item_id = i.id AND m.media_type = 'video'
        ) AS has_video,
        -- 一覧のサムネイル：1 枚目（position がいちばん小さい）の写真。写真がなければ空文字（''）。
        -- sqlc は「サブクエリが NULL になりうる」を見分けられず string にしてしまうので、NULL ではなく '' を返す
        -- TODO(動画): 写真のない動画だけの商品は、動画のサムネイル（thumbnail_path）を作る処理ができたらそれを使う
        COALESCE((SELECT m.storage_path FROM item_media m
                  WHERE m.item_id = i.id AND m.media_type = 'photo'
                  ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
    FROM items i
    WHERE i.hidden_at IS NULL -- 非表示にした商品（005）は出さない
      AND (i.status = 'listed' OR (sqlc.arg(include_sold)::boolean AND i.status = 'sold'))
      -- 親カテゴリ（例: outerwear）を選んだら、その子カテゴリ（jacket, coat …）も含める
      AND (sqlc.narg(category)::text IS NULL
           OR i.category_code = sqlc.narg(category)::text
           OR i.category_code IN (SELECT c.code FROM categories c WHERE c.parent_code = sqlc.narg(category)::text))
      -- 色は複数選べる（例: 黒か紺）。どれか 1 つに当てはまれば出す。
      -- TODO(マルチカラー): 「その色を含むマルチカラーの商品」も出すには、商品が含まれている色を持つ必要がある（まだ列がない）
      AND (sqlc.narg(colors)::text[] IS NULL OR i.color_code = ANY (sqlc.narg(colors)::text[]))
      AND (sqlc.narg(size)::text IS NULL OR lower(i.size_label) = lower(sqlc.narg(size)::text))
      AND (sqlc.narg(height)::smallint IS NULL
           OR sqlc.narg(height)::smallint BETWEEN i.fit_height_min AND i.fit_height_max)
      -- メンズ・レディースを選んでも、男女兼用（unisex）は着られるので一緒に出す
      AND (sqlc.narg(gender)::text IS NULL OR i.gender_target IN (sqlc.narg(gender)::text, 'unisex'))
      -- 素材は複数選べる（例: レザーかスウェード）。どれか 1 つに当てはまれば出す。
      -- 素材を選んだときは、素材が登録されていない（NULL の）商品は出ない。
      AND (sqlc.narg(materials)::text[] IS NULL OR i.material_code = ANY (sqlc.narg(materials)::text[]))
      -- 状態は数字が小さいほど良い。「3 以上に良い」= condition <= 3
      AND (sqlc.narg(condition_min)::smallint IS NULL OR i.condition <= sqlc.narg(condition_min)::smallint)
      AND (sqlc.narg(price_min)::integer IS NULL OR i.price >= sqlc.narg(price_min)::integer)
      AND (sqlc.narg(price_max)::integer IS NULL OR i.price <= sqlc.narg(price_max)::integer)
      -- キーワード（正規化で絞り込みにできなかった残りの言葉）。言葉ごとに、タイトルかブランドに含まれていれば OK。
      -- 言葉は Go 側で % と _ を無効化（エスケープ）してから渡す
      AND (sqlc.narg(keywords)::text[] IS NULL
           OR NOT EXISTS (
               SELECT 1 FROM unnest(sqlc.narg(keywords)::text[]) AS k(word)
               WHERE NOT (i.title ILIKE '%' || k.word || '%' OR COALESCE(i.brand, '') ILIKE '%' || k.word || '%')))
),
latest_snapshot AS (
    SELECT max(snapshot_at) AS at
    FROM demand_snapshots
    WHERE snapshot_at <= sqlc.arg(as_of)::timestamptz
),
with_demand AS (
    SELECT
        m.*,
        -- 需要の人数は「需要の多い順」「おすすめ順」のときだけ数える（CASE なので、ほかの並び順では計算しない）
        CASE WHEN sqlc.arg(sort)::text IN ('demand', 'rec') THEN
            COALESCE((
                SELECT max(s.people_count)
                FROM demand_snapshots s
                WHERE s.snapshot_at = (SELECT at FROM latest_snapshot)
                  AND s.category_code = m.category_code
                  -- 色・対象・身長を指定しなかった需要（NULL）は、どの商品にも合うとみなす
                  AND (s.color_code IS NULL OR s.color_code = m.color_code)
                  AND (s.gender_target IS NULL OR s.gender_target = 'unisex' OR m.gender_target = 'unisex'
                       OR s.gender_target = m.gender_target)
                  AND (s.height_bucket IS NULL OR m.fit_height_min IS NULL
                       OR s.height_bucket BETWEEN m.fit_height_min - 2 AND m.fit_height_max + 2)
            ), 0)
        ELSE 0 END::integer AS demand_people
    FROM matched m
),
scored AS (
    SELECT
        d.*,
        -- おすすめ順の点数（大きいほど上）。小数 6 桁に丸めて、カーソルとの比べ方を毎回同じにする。
        --   体に合う（見ている人の身長が合う身長の幅に入る）     1.0
        --   対象が合う（男女兼用・本人向け。性別が未回答なら全部） 0.5
        --   需要（探している人数。20 人で頭打ち）                 0〜1.5
        --   新しさ（出品から 14 日で半分）                         0〜1.0
        -- 需要の重みを新しさより大きくしているので、探している人が多い古い商品は埋もれない（requirements.md「並び替え」）
        CASE WHEN sqlc.arg(sort)::text = 'rec' THEN
            round((
                CASE WHEN sqlc.narg(viewer_height)::smallint IS NOT NULL
                          AND sqlc.narg(viewer_height)::smallint BETWEEN d.fit_height_min AND d.fit_height_max
                     THEN 1.0 ELSE 0.0 END
                + CASE WHEN sqlc.narg(viewer_target)::text IS NULL OR d.gender_target = 'unisex'
                            OR d.gender_target = sqlc.narg(viewer_target)::text
                       THEN 0.5 ELSE 0.0 END
                + 1.5 * least(d.demand_people, 20) / 20.0
                + power(0.5, GREATEST(EXTRACT(EPOCH FROM (sqlc.arg(as_of)::timestamptz - d.listed_at)), 0) / 86400.0 / 14.0)
            )::numeric, 6)
        ELSE 0 END::numeric AS rec_score
    FROM with_demand d
)
SELECT
    m.id,
    m.title,
    m.price,
    m.status,
    m.listed_at,
    m.like_count,
    m.view_count,
    m.liked_by_me,
    m.saved_by_me,
    m.has_video,
    m.thumbnail_path,
    m.demand_people,
    m.rec_score::text AS rec_score,
    (SELECT count(*) FROM matched)::integer AS total_count
FROM scored m
-- 続きの読み込み（keyset 方式）：前のページの最後の行より「後ろ」の行だけを取る。
-- OFFSET と違い、ページが深くなっても遅くならず、途中で新着が入っても行がずれない。
WHERE sqlc.narg(cursor_id)::uuid IS NULL
   OR (sqlc.arg(sort)::text = 'new'
       AND (m.listed_at, m.id) < (sqlc.narg(cursor_listed_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'price_asc'
       AND (m.price, m.id) > (sqlc.narg(cursor_price)::integer, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'price_desc'
       AND (m.price, m.id) < (sqlc.narg(cursor_price)::integer, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'likes'
       AND (m.like_count, m.id) < (sqlc.narg(cursor_likes)::integer, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'views'
       AND (m.view_count, m.id) < (sqlc.narg(cursor_views)::integer, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'demand'
       AND (m.demand_people, m.id) < (sqlc.narg(cursor_demand)::integer, sqlc.narg(cursor_id)::uuid))
   OR (sqlc.arg(sort)::text = 'rec'
       AND (m.rec_score, m.id) < ((sqlc.narg(cursor_score)::text)::numeric, sqlc.narg(cursor_id)::uuid))
-- 選ばれていない並び替えの CASE は NULL になり、並び順に影響しない。
-- 最後の id は「同じ価格・同じ時刻」の行の順番を毎回同じにするため（keyset 方式に必要）。
ORDER BY
    CASE WHEN sqlc.arg(sort)::text = 'price_asc'  THEN m.price END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'price_asc'  THEN m.id END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'price_desc' THEN m.price END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'likes'      THEN m.like_count END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'views'      THEN m.view_count END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'demand'     THEN m.demand_people END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'rec'        THEN m.rec_score END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'new'        THEN m.listed_at END DESC,
    m.id DESC
LIMIT sqlc.arg(row_limit);

-- =========================================================
-- マスタ（GET /api/categories・/colors・/materials と、出品の入力チェック）
-- マスタは読み取り専用の共通の表なので、どのモジュールから読んでもよい（architecture.md）。
-- =========================================================

-- name: ListCategories :many
SELECT code, parent_code, name_ja
FROM categories
ORDER BY sort_order, code;

-- name: ListColors :many
SELECT code, name_ja, hex
FROM colors
ORDER BY sort_order, code;

-- name: ListMaterials :many
SELECT code, name_ja
FROM materials
ORDER BY sort_order, code;

-- =========================================================
-- item_media（写真・動画。api-design.md 4.3）
-- =========================================================

-- name: CreateMedia :exec
-- アップロード用の URL を出すときに pending で 1 行作る（まだ商品には紐づかない）。
INSERT INTO item_media (id, owner_id, media_type, storage_path, content_type, size_bytes, duration_sec)
VALUES (sqlc.arg(id), sqlc.arg(owner_id), sqlc.arg(media_type), sqlc.arg(storage_path),
        sqlc.arg(content_type), sqlc.arg(size_bytes), sqlc.narg(duration_sec));

-- name: GetMediaByIDs :many
-- 指定した ID のメディアをまとめて取る（complete と、出品のときの持ち主・状態の確認）。
SELECT id, owner_id, item_id, media_type, storage_path, content_type, size_bytes, upload_status, duration_sec
FROM item_media
WHERE id = ANY (sqlc.arg(ids)::uuid[]);

-- name: MarkMediaUploaded :one
-- アップロードを確かめたら uploaded にする。大きさは実際のファイルの大きさに直す。
UPDATE item_media
SET upload_status = 'uploaded',
    size_bytes    = sqlc.arg(size_bytes)
WHERE id = sqlc.arg(id)
RETURNING id, owner_id, item_id, media_type, storage_path, content_type, size_bytes, upload_status, duration_sec;

-- name: AttachMedia :execrows
-- メディアを商品に紐づける。「自分の・アップロード済みの・まだどこにも紐づいていない」ものだけが変わる。
-- 変わった行が 0 なら、同時に別の商品に紐づけられたなど（usecase が 409 にする）。
UPDATE item_media
SET item_id  = sqlc.arg(item_id),
    position = sqlc.arg(position)
WHERE id = sqlc.arg(id)
  AND owner_id = sqlc.arg(owner_id)
  AND upload_status = 'uploaded'
  AND item_id IS NULL;

-- name: DetachAllMedia :exec
-- 商品の写真を並べ直す・入れ替えるときに、いったん全部はずす（同じトランザクションで AttachMedia し直す）。
-- はずれたまま残ったものは、24 時間後に掃除のジョブが消す（api-design.md 4.12）。
UPDATE item_media
SET item_id  = NULL,
    position = NULL
WHERE item_id = sqlc.arg(item_id);

-- name: ListItemMedia :many
-- 商品の写真・動画を表示順に。
SELECT id, media_type, storage_path, thumbnail_path, duration_sec, position
FROM item_media
WHERE item_id = sqlc.arg(item_id)
ORDER BY position;

-- =========================================================
-- items の書き込み・読み出し（api-design.md 4.4）
-- =========================================================

-- name: InsertItem :one
-- 出品・スタンバイ登録。出品（listed）なら listed_at に今の時刻を入れる。
-- AI の下書きを使ったときは source_ai_job_id にその ai_jobs の ID を入れる（本人の成功したジョブかは usecase で確認済み）。
-- 新品参考価格（013）は、出品者が「新品の参考価格を調べる」で得た値を referencePriceJobId の記録から読んで入れる（なければ全部 NULL）。
INSERT INTO items (
    seller_id, status, title, description, category_code, color_code, material_code,
    brand, size_label, condition, price, shipping_method, gender_target,
    fit_height_min, fit_height_max, fit_height_source, source_ai_job_id, listed_at,
    price_negotiation, price_negotiation_min,
    reference_price, reference_price_source, reference_price_url, reference_price_at)
VALUES (
    sqlc.arg(seller_id), sqlc.arg(status), sqlc.arg(title), sqlc.arg(description),
    sqlc.arg(category_code), sqlc.narg(color_code), sqlc.narg(material_code),
    sqlc.narg(brand), sqlc.narg(size_label), sqlc.arg(condition), sqlc.narg(price),
    sqlc.narg(shipping_method), sqlc.arg(gender_target),
    sqlc.narg(fit_height_min), sqlc.narg(fit_height_max), sqlc.narg(fit_height_source), sqlc.narg(source_ai_job_id),
    CASE WHEN sqlc.arg(status)::text = 'listed' THEN now() END,
    sqlc.arg(price_negotiation), sqlc.narg(price_negotiation_min),
    sqlc.narg(reference_price), sqlc.narg(reference_price_source), sqlc.narg(reference_price_url), sqlc.narg(reference_price_at))
RETURNING id;

-- name: GetItemDetail :one
-- 商品詳細。名前のついたマスタ・出品者の公開プロフィール・いいねの数を 1 本で取る。
-- users と reviews を読むのは「読み取り専用の JOIN」の例外（architecture.md）。書き込みはしない。
SELECT
    i.id, i.seller_id, i.status, i.title, i.description,
    i.category_code, c.name_ja AS category_name,
    i.color_code, col.name_ja AS color_name, col.hex AS color_hex,
    i.material_code, mat.name_ja AS material_name,
    i.brand, i.size_label, i.condition, i.price, i.shipping_method, i.gender_target,
    i.fit_height_min, i.fit_height_max, i.fit_height_source,
    i.listed_at, i.created_at, i.hidden_at, i.price_negotiation, i.price_negotiation_min,
    i.reference_price, i.reference_price_source, i.reference_price_url, i.reference_price_at,
    (i.relisted_from_item_id IS NOT NULL)::boolean AS relisted,
    u.display_name AS seller_display_name, u.avatar_url AS seller_avatar_url,
    (SELECT count(*) FROM reviews r WHERE r.reviewee_id = i.seller_id AND r.rating = 'good')::integer AS seller_good,
    (SELECT count(*) FROM reviews r WHERE r.reviewee_id = i.seller_id AND r.rating = 'normal')::integer AS seller_normal,
    (SELECT count(*) FROM reviews r WHERE r.reviewee_id = i.seller_id AND r.rating = 'bad')::integer  AS seller_bad,
    -- 見ている人がこの商品の取引の当事者（買い手か出品者）なら、その取引 ID（取引画面へのリンク用）。読み取り専用の例外。
    -- sqlc はサブクエリが NULL になりうるのを見分けられないので、取引がなければ「全部 0 の UUID」を返す
    COALESCE((SELECT t.id FROM transactions t
              WHERE t.item_id = i.id AND sqlc.narg(viewer_id)::uuid IN (t.buyer_id, t.seller_id)),
             '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS my_transaction_id,
    (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS like_count,
    EXISTS (SELECT 1 FROM likes l WHERE l.item_id = i.id AND l.user_id = sqlc.narg(viewer_id)::uuid) AS liked_by_me,
    EXISTS (SELECT 1 FROM item_saves s WHERE s.item_id = i.id AND s.user_id = sqlc.narg(viewer_id)::uuid) AS saved_by_me
FROM items i
JOIN categories c       ON c.code = i.category_code
LEFT JOIN colors col    ON col.code = i.color_code
LEFT JOIN materials mat ON mat.code = i.material_code
JOIN users u            ON u.id = i.seller_id
WHERE i.id = sqlc.arg(id);

-- name: UpdateItem :exec
-- 編集・出品・出品の取りやめ（PATCH /api/items/{itemId}）。NULL の項目は「変えない」。
-- brand・size_label・合う身長は「消す」こともできるように、set_* が true のときだけ値（NULL も）を入れる。
-- standby → listed にしたときだけ listed_at を今の時刻にする（SET の右側の status は更新前の値）。
UPDATE items
SET title             = COALESCE(sqlc.narg(title), title),
    description       = COALESCE(sqlc.narg(description), description),
    category_code     = COALESCE(sqlc.narg(category_code), category_code),
    color_code        = COALESCE(sqlc.narg(color_code), color_code),
    material_code     = COALESCE(sqlc.narg(material_code), material_code),
    brand             = CASE WHEN sqlc.arg(set_brand)::boolean THEN sqlc.narg(brand) ELSE brand END,
    size_label        = CASE WHEN sqlc.arg(set_size_label)::boolean THEN sqlc.narg(size_label) ELSE size_label END,
    condition         = COALESCE(sqlc.narg(condition), condition),
    price             = COALESCE(sqlc.narg(price), price),
    shipping_method   = COALESCE(sqlc.narg(shipping_method), shipping_method),
    gender_target     = COALESCE(sqlc.narg(gender_target), gender_target),
    fit_height_min    = CASE WHEN sqlc.arg(set_fit_height)::boolean THEN sqlc.narg(fit_height_min) ELSE fit_height_min END,
    fit_height_max    = CASE WHEN sqlc.arg(set_fit_height)::boolean THEN sqlc.narg(fit_height_max) ELSE fit_height_max END,
    fit_height_source = CASE WHEN sqlc.arg(set_fit_height)::boolean THEN sqlc.narg(fit_height_source) ELSE fit_height_source END,
    listed_at         = CASE
                            WHEN sqlc.narg(status)::text = 'listed' AND status <> 'listed' THEN now()
                            ELSE listed_at
                        END,
    status            = COALESCE(sqlc.narg(status), status),
    -- 値下げ交渉の設定（008）。usecase がいつも「いまの値 ＋ 送られた値」をそろえて渡すので、そのまま書く
    price_negotiation     = sqlc.arg(price_negotiation),
    price_negotiation_min = sqlc.narg(price_negotiation_min)
WHERE id = sqlc.arg(id);

-- name: ListPriceDropRecipients :many
-- 値下げの通知を送る人：この商品をいいね・保存した人（出品者本人は除く）。saved は保存した人か（通知の文面を変える）。
-- 多すぎるときは row_limit 人まで（保存した人 → 新しくいいね・保存した人 を先に。2026-11-01）。
-- likes・item_saves は item の持ち物。likes_item_idx・item_saves_item_idx で商品ごとに引く（users を全部なめない）。
WITH reacted AS (
    SELECT l.user_id AS rid, false AS is_saved, l.created_at AS reacted_at FROM likes l
    WHERE l.item_id = sqlc.arg(item_id)
    UNION ALL
    SELECT s.user_id AS rid, true AS is_saved, s.created_at AS reacted_at FROM item_saves s
    WHERE s.item_id = sqlc.arg(item_id)
)
SELECT r.rid::uuid AS user_id, bool_or(r.is_saved)::boolean AS saved
FROM reacted r
WHERE r.rid <> sqlc.arg(seller_id)::uuid
GROUP BY r.rid
ORDER BY bool_or(r.is_saved) DESC, max(r.reacted_at) DESC, r.rid
LIMIT sqlc.arg(row_limit)::integer;

-- name: CountPriceDropRecipients :one
-- 編集画面の「値下げすると、いいね・保存した ○人にお知らせが届きます」の人数（出品者本人は除く。2026-11-01）。
WITH reacted AS (
    SELECT l.user_id AS rid FROM likes l WHERE l.item_id = sqlc.arg(item_id)
    UNION
    SELECT s.user_id AS rid FROM item_saves s WHERE s.item_id = sqlc.arg(item_id)
)
SELECT count(*)::integer AS people
FROM reacted r
WHERE r.rid <> sqlc.arg(seller_id)::uuid;

-- name: GetItemHistory :one
-- 削除の前に、取引・DM が残っていないかを見る（読み取り専用の EXISTS の例外。architecture.md）。
SELECT
    EXISTS (SELECT 1 FROM transactions t WHERE t.item_id = sqlc.arg(id)::uuid) AS has_transaction,
    EXISTS (SELECT 1 FROM transactions t
            WHERE t.item_id = sqlc.arg(id)::uuid AND t.status <> 'completed') AS has_active_transaction,
    EXISTS (SELECT 1 FROM dm_threads d WHERE d.item_id = sqlc.arg(id)::uuid) AS has_dm;

-- name: DeleteItem :exec
-- 履歴のない商品は行ごと消す（写真の行・いいねは ON DELETE CASCADE で一緒に消える）。
DELETE FROM items WHERE id = sqlc.arg(id);

-- name: HideItem :exec
-- 履歴のある商品は消さずに非表示にする（requirements.md「出品の取り下げ」）。出品中なら買えないようにスタンバイに戻す。
UPDATE items
SET hidden_at = now(),
    status    = CASE WHEN status = 'listed' THEN 'standby' ELSE status END
WHERE id = sqlc.arg(id);

-- name: ListSellerItems :many
-- 自分の出品（GET /api/users/me/items）。スタンバイ・売り切れも含む。新しく作った順。
SELECT
    i.id, i.title, i.price, i.status, i.listed_at, i.created_at,
    (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS like_count,
    -- 出品者本人にだけ見せる数（マイページ。2026-11-01）：閲覧（見た人の数）・保存（保存した人の数。item_saves_item_idx）
    (SELECT count(*) FROM item_views v WHERE v.item_id = i.id)::integer AS view_count,
    (SELECT count(*) FROM item_saves s WHERE s.item_id = i.id)::integer AS save_count,
    EXISTS (SELECT 1 FROM item_media m WHERE m.item_id = i.id AND m.media_type = 'video') AS has_video,
    -- 1 枚目の写真（なければ ''。SearchItems と同じ理由）
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = i.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM items i
WHERE i.seller_id = sqlc.arg(seller_id)
  AND i.hidden_at IS NULL
  AND (sqlc.narg(status)::text IS NULL OR i.status = sqlc.narg(status)::text)
  AND (sqlc.narg(cursor_id)::uuid IS NULL
       OR (i.created_at, i.id) < (sqlc.narg(cursor_created_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY i.created_at DESC, i.id DESC
LIMIT sqlc.arg(row_limit);

-- name: MarkItemSold :one
-- 購入（POST /api/items/{itemId}/purchase）。transaction の usecase が始めた DB トランザクションの中で呼ばれる
-- （architecture.md「書き込みの例外」）。「出品中・非表示でない・買う人の商品でない」ときだけ sold にする。
-- 同時に 2 人が買っても、WHERE status = 'listed' のおかげで 2 人目は 0 行（行なし）になる。
UPDATE items
SET status  = 'sold',
    sold_at = now()
WHERE id = sqlc.arg(id)
  AND status = 'listed'
  AND hidden_at IS NULL
  AND seller_id <> sqlc.arg(buyer_id)
RETURNING id, seller_id, price, shipping_method;

-- name: GetItemSaleState :one
-- MarkItemSold が 0 行だったときに「なぜ買えないか」（ない・自分の商品・売り切れなど）を見分けるために読む。
SELECT seller_id, status, hidden_at
FROM items
WHERE id = sqlc.arg(id);

-- =========================================================
-- いいね・保存・閲覧（api-design.md 4.5、需要の PR）
-- =========================================================

-- name: GetItemReactionTarget :one
-- いいね・保存の前に、商品の持ち主・状態と、需要ログに使うジャンル（カテゴリ・色・素材・対象・合う身長）を読む。
SELECT id, seller_id, status, hidden_at, category_code, color_code, material_code, gender_target,
       fit_height_min, fit_height_max
FROM items
WHERE id = sqlc.arg(id);

-- name: AddLike :execrows
-- いいねする。すでにいいね済みなら何もしない（0 行。何度呼んでも 1 回分）。
INSERT INTO likes (user_id, item_id)
VALUES (sqlc.arg(user_id), sqlc.arg(item_id))
ON CONFLICT (user_id, item_id) DO NOTHING;

-- name: RemoveLike :exec
DELETE FROM likes WHERE user_id = sqlc.arg(user_id) AND item_id = sqlc.arg(item_id);

-- name: CountLikes :one
SELECT count(*)::integer FROM likes WHERE item_id = sqlc.arg(item_id);

-- name: AddSave :execrows
-- 商品を保存する（ブックマーク）。すでに保存済みなら何もしない（0 行）。
INSERT INTO item_saves (user_id, item_id)
VALUES (sqlc.arg(user_id), sqlc.arg(item_id))
ON CONFLICT (user_id, item_id) DO NOTHING;

-- name: RemoveSave :exec
DELETE FROM item_saves WHERE user_id = sqlc.arg(user_id) AND item_id = sqlc.arg(item_id);

-- name: TouchItemView :one
-- 商品を見たことを記録する（同じ人は 1 行。閲覧数の並び替えに使う）。
-- 返す new_today は「この人がこの商品を今日（日本時間）はじめて見た」か。true のときだけ view の需要ログを書く。
-- 今日すでに見ていれば行を変えず、行なし（pgx.ErrNoRows）になる。
INSERT INTO item_views AS v (item_id, user_id)
VALUES (sqlc.arg(item_id), sqlc.arg(user_id))
ON CONFLICT (item_id, user_id) DO UPDATE
SET last_viewed_at = now()
WHERE v.last_viewed_at < (date_trunc('day', now() AT TIME ZONE 'Asia/Tokyo') AT TIME ZONE 'Asia/Tokyo')
RETURNING true AS new_today;

-- name: AddFeedView :exec
-- 動画フィードで 2 秒見たことを記録する（閲覧数だけ。需要ログは書かない）。すでに見ていれば何もしない。
-- last_viewed_at は「今日はじめて詳細を見たか」の判定用なので、フィードだけで見た人は -infinity にしておく
-- （あとで詳細を開けば、その日の view の需要ログが書かれる）。
INSERT INTO item_views (item_id, user_id, last_viewed_at)
VALUES (sqlc.arg(item_id), sqlc.arg(user_id), '-infinity')
ON CONFLICT (item_id, user_id) DO NOTHING;

-- name: ListReactedItems :many
-- いいねした商品（kind = 'like'）・保存した商品（kind = 'save'）の一覧。押した順（新しい順）。
-- 出品中と売り切れだけを出す（スタンバイに戻った・非表示の商品は出さない）。
WITH reacted AS (
    SELECT l.item_id, l.created_at AS reacted_at FROM likes l
    WHERE sqlc.arg(kind)::text = 'like' AND l.user_id = sqlc.arg(user_id)
    UNION ALL
    SELECT s.item_id, s.created_at AS reacted_at FROM item_saves s
    WHERE sqlc.arg(kind)::text = 'save' AND s.user_id = sqlc.arg(user_id)
)
SELECT
    i.id, i.title, i.price, i.status, i.listed_at, r.reacted_at,
    (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS like_count,
    EXISTS (SELECT 1 FROM likes l WHERE l.item_id = i.id AND l.user_id = sqlc.arg(user_id)) AS liked_by_me,
    EXISTS (SELECT 1 FROM item_saves s WHERE s.item_id = i.id AND s.user_id = sqlc.arg(user_id)) AS saved_by_me,
    EXISTS (SELECT 1 FROM item_media m WHERE m.item_id = i.id AND m.media_type = 'video') AS has_video,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = i.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM reacted r
JOIN items i ON i.id = r.item_id
WHERE i.hidden_at IS NULL
  AND i.status IN ('listed', 'sold')
  AND (sqlc.narg(cursor_id)::uuid IS NULL
       OR (r.reacted_at, i.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY r.reacted_at DESC, i.id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListVideoFeed :many
-- 動画フィード（GET /api/feed/videos。ホームの「動画で探す」）。出品中で動画のある商品だけ。見ている人の出品は出さない。
-- 並び順：見ている人に合う商品を先に（match_score の大きい順）→ 新しい順 → ID。
--   match_score = 対象が合う（男女兼用・本人向け。性別が「どちらも」・未ログインなら全部）1
--               ＋ 身長が合う（本人の身長が、商品の合う身長の幅 ±5cm に入る）1
-- 点数は見ている人だけで決まり、時間で変わらないので、keyset のカーソルにそのまま入れられる。
-- users（出品者の表示名）を読むのは「読み取り専用の JOIN」の例外（architecture.md）。
WITH feed AS (
    SELECT
        i.id,
        i.title,
        i.price,
        i.brand,
        i.size_label,
        i.gender_target,
        i.fit_height_min,
        i.fit_height_max,
        i.listed_at,
        u.display_name AS seller_name,
        v.storage_path AS video_path,
        v.duration_sec AS video_duration_sec,
        COALESCE((SELECT m.storage_path FROM item_media m
                  WHERE m.item_id = i.id AND m.media_type = 'photo'
                  ORDER BY m.position LIMIT 1), '')::text AS poster_path,
        (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS like_count,
        EXISTS (SELECT 1 FROM likes l WHERE l.item_id = i.id AND l.user_id = sqlc.narg(viewer_id)::uuid) AS liked_by_me,
        EXISTS (SELECT 1 FROM item_saves s WHERE s.item_id = i.id AND s.user_id = sqlc.narg(viewer_id)::uuid) AS saved_by_me,
        -- 「質問」ボタンの数：人が書いた・消していないコメント（質問 ＋ 返信）。AI の回答は数えない（010。item_comments は
        -- comment の持ち物なので、読み取り専用の例外）。GET /items/{id}/comments の count と同じ数え方
        (SELECT count(*) FROM item_comments ic
         WHERE ic.item_id = i.id AND ic.deleted_at IS NULL AND ic.author_kind = 'user')::integer AS comment_count,
        (sqlc.narg(viewer_height)::smallint IS NOT NULL
         AND sqlc.narg(viewer_height)::smallint BETWEEN i.fit_height_min - 5 AND i.fit_height_max + 5) AS fits_me,
        (CASE WHEN sqlc.narg(viewer_target)::text IS NULL OR i.gender_target = 'unisex'
                   OR i.gender_target = sqlc.narg(viewer_target)::text THEN 1 ELSE 0 END
         + CASE WHEN sqlc.narg(viewer_height)::smallint IS NOT NULL
                     AND sqlc.narg(viewer_height)::smallint BETWEEN i.fit_height_min - 5 AND i.fit_height_max + 5
                THEN 1 ELSE 0 END)::integer AS match_score
    FROM items i
    JOIN item_media v ON v.item_id = i.id AND v.media_type = 'video'
    JOIN users u      ON u.id = i.seller_id
    WHERE i.status = 'listed'
      AND i.hidden_at IS NULL
      AND (sqlc.narg(viewer_id)::uuid IS NULL OR i.seller_id <> sqlc.narg(viewer_id)::uuid)
)
SELECT *
FROM feed f
WHERE sqlc.narg(cursor_id)::uuid IS NULL
   OR (f.match_score, f.listed_at, f.id)
      < (sqlc.narg(cursor_score)::integer, sqlc.narg(cursor_listed_at)::timestamptz, sqlc.narg(cursor_id)::uuid)
ORDER BY f.match_score DESC, f.listed_at DESC, f.id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListFromMySearches :many
-- あなたの検索から生まれた新着（GET /api/feed/from-my-searches。ホーム）。
-- 本人の過去 30 日の検索・0 件・検索条件の保存（search_events。demand の表なので読み取り専用の例外）の条件に合い、
-- その検索の「あと」に出品された、出品中の他人の商品。新しい順。
-- 「合う」は demand の CountSeekersForItems と同じ決まり（カテゴリ（親も）・色・対象・身長）。
WITH mine AS (
    SELECT e.category_code, e.color_codes, e.gender_target, e.height_bucket, e.created_at
    FROM search_events e
    WHERE e.user_id = sqlc.arg(user_id)
      AND e.created_at >= now() - interval '30 days'
      AND e.category_code IS NOT NULL
      AND e.event_type IN ('filtered_search', 'zero_result', 'save')
)
SELECT
    i.id, i.title, i.price, i.status, i.listed_at,
    (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS like_count,
    EXISTS (SELECT 1 FROM likes l WHERE l.item_id = i.id AND l.user_id = sqlc.arg(user_id)) AS liked_by_me,
    EXISTS (SELECT 1 FROM item_saves s WHERE s.item_id = i.id AND s.user_id = sqlc.arg(user_id)) AS saved_by_me,
    EXISTS (SELECT 1 FROM item_media m WHERE m.item_id = i.id AND m.media_type = 'video') AS has_video,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = i.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM items i
JOIN categories c ON c.code = i.category_code
WHERE i.status = 'listed'
  AND i.hidden_at IS NULL
  AND i.seller_id <> sqlc.arg(user_id)
  AND EXISTS (
      SELECT 1 FROM mine e
      WHERE i.listed_at > e.created_at
        AND e.category_code IN (i.category_code, c.parent_code)
        AND (cardinality(e.color_codes) = 0 OR i.color_code = ANY (e.color_codes))
        AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR i.gender_target = 'unisex'
             OR e.gender_target = i.gender_target)
        AND (e.height_bucket IS NULL OR i.fit_height_min IS NULL
             OR e.height_bucket BETWEEN i.fit_height_min - 2 AND i.fit_height_max + 2))
ORDER BY i.listed_at DESC, i.id DESC
LIMIT sqlc.arg(row_limit);

-- =========================================================
-- 買った服・ワンタップ再出品（api-design.md 4.15。2026-11-01）
-- transactions は transaction の表なので、読み取り専用の JOIN の例外（architecture.md）。
-- =========================================================

-- name: ListPurchasedItems :many
-- 自分が買って取引が完了した服を、受け取った（完了した）新しい順に。cursor は (completed_at, item_id)。
-- 表紙の写真（いちばん前の写真）と、この服からの自分の再出品の状態（出品中 → listed、売れた → sold、下書き → standby、なし → ''）も付ける。
SELECT
    i.id, i.title, t.price, i.category_code, i.color_code, i.gender_target, i.fit_height_min, i.fit_height_max,
    t.completed_at::timestamptz AS completed_at,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = i.id AND m.media_type = 'photo' ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path,
    COALESCE((SELECT r.status FROM items r
              WHERE r.relisted_from_item_id = i.id AND r.seller_id = t.buyer_id AND r.hidden_at IS NULL
              ORDER BY CASE r.status WHEN 'listed' THEN 0 WHEN 'sold' THEN 1 ELSE 2 END, r.created_at DESC
              LIMIT 1), '')::text AS relist_status
FROM transactions t
JOIN items i ON i.id = t.item_id
WHERE t.buyer_id = sqlc.arg(buyer_id)
  AND t.status = 'completed'
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (t.completed_at, i.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY t.completed_at DESC, i.id DESC
LIMIT sqlc.arg(row_limit);

-- name: GetRelistSource :one
-- 再出品の元（買った服）。その人が買い手で、取引が完了しているときだけ行が返る。
SELECT
    i.id, i.title, i.description, i.category_code, i.color_code, i.material_code, i.brand, i.size_label,
    i.condition, i.gender_target, i.fit_height_min, i.fit_height_max, i.fit_height_source
FROM transactions t
JOIN items i ON i.id = t.item_id
WHERE t.item_id = sqlc.arg(item_id) AND t.buyer_id = sqlc.arg(buyer_id) AND t.status = 'completed';

-- name: ListRelistsOf :many
-- 同じ買った服から、この人がもう作った再出品（消していないもの）。新しい順。
SELECT id, status
FROM items
WHERE relisted_from_item_id = sqlc.arg(source_id) AND seller_id = sqlc.arg(seller_id) AND hidden_at IS NULL
ORDER BY created_at DESC;

-- name: SetRelistedFrom :exec
-- 作った下書きに、元の商品を記録する（InsertItem と同じトランザクションで）。
UPDATE items SET relisted_from_item_id = sqlc.arg(source_id) WHERE id = sqlc.arg(id);

-- name: GetRelistedFrom :one
-- 商品の再出品の元（なければ全部 0 の UUID）。
SELECT COALESCE(relisted_from_item_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS source_id
FROM items WHERE id = sqlc.arg(id);

-- name: InsertCopiedMedia :exec
-- 再出品のために写した写真を、アップロード済み・商品に紐づいた形で入れる。
INSERT INTO item_media (id, owner_id, item_id, media_type, storage_path, content_type, size_bytes, position, upload_status)
VALUES (sqlc.arg(id), sqlc.arg(owner_id), sqlc.arg(item_id), 'photo', sqlc.arg(storage_path), sqlc.arg(content_type),
        sqlc.arg(size_bytes), sqlc.arg(position), 'uploaded');

-- name: ListItemPhotosForCopy :many
-- 再出品で写す元の写真（並び順。動画は写さない）。
SELECT storage_path, content_type, size_bytes
FROM item_media
WHERE item_id = sqlc.arg(item_id) AND media_type = 'photo' AND upload_status = 'uploaded'
ORDER BY position;

-- name: LockRelist :exec
-- 同じ人・同じ買った服の再出品を 1 つずつ順に作る（同時に 2 回押されても下書きを 2 つ作らない）。トランザクションの終わりで外れる。
SELECT pg_advisory_xact_lock(hashtextextended('relist:' || sqlc.arg(source_id)::uuid::text || ':' || sqlc.arg(seller_id)::uuid::text, 0));

-- =========================================================
-- おすすめ（商品詳細の下の 2 つの横の列。api-design.md 4.4「GET /items/{itemId}/recommendations」。2026-11-02）
-- likes・item_saves・item_views は item の表。users（需要に含めない設定）を読むのは読み取り専用の JOIN の例外（architecture.md）。
-- 一覧と同じ ItemSummary の形にする。いいねの数・写真などは LIMIT のあとの最大 10 行だけで数える。
-- =========================================================

-- name: ListCoViewedItems :many
-- 「この商品を見た人は、こんな商品も見ています」。
--   1. 商品 X を見た・いいねした・保存した人（＝一緒に見た人）を集める。見ている本人・X の出品者・「需要に含めない」の人は除く。
--      見た人が多い商品でも重くならないよう、閲覧は新しい順に 1000 人まで（いいね・保存はそのまま）
--   2. その人たちが見た・いいねした・保存したほかの商品を、「一緒に見た人の数（同じ人は 1 人）」で数える
--   3. 出品中・非表示でない・X ではない・X の出品者のものではない・見ている本人のものではない商品だけ。
--      1 人だけの行動が見えないよう、一緒に見た人が min_co_viewers 人以上の商品だけを返す（件数の決まりは Go の側）
-- 使う索引：item_views の主キー (item_id, user_id)・likes_item_idx・item_saves_item_idx（X 側）、
--          item_views_user_idx・likes と item_saves の主キー (user_id, item_id)（一緒に見た人の側）。
WITH x AS (
    SELECT id, seller_id FROM items WHERE id = sqlc.arg(item_id)::uuid
),
raw_viewers AS (
    (SELECT v.user_id FROM item_views v WHERE v.item_id = sqlc.arg(item_id)::uuid
     ORDER BY v.last_viewed_at DESC LIMIT 1000)
    UNION
    SELECT l.user_id FROM likes l WHERE l.item_id = sqlc.arg(item_id)::uuid
    UNION
    SELECT s.user_id FROM item_saves s WHERE s.item_id = sqlc.arg(item_id)::uuid
),
co_viewers AS (
    SELECT r.user_id
    FROM raw_viewers r
    JOIN users u ON u.id = r.user_id
    CROSS JOIN x
    WHERE NOT u.demand_opt_out
      AND r.user_id <> x.seller_id
      AND (sqlc.narg(viewer_id)::uuid IS NULL OR r.user_id <> sqlc.narg(viewer_id)::uuid)
),
touched AS (
    SELECT v.user_id, v.item_id FROM item_views v WHERE v.user_id IN (SELECT user_id FROM co_viewers)
    UNION
    SELECT l.user_id, l.item_id FROM likes l WHERE l.user_id IN (SELECT user_id FROM co_viewers)
    UNION
    SELECT s.user_id, s.item_id FROM item_saves s WHERE s.user_id IN (SELECT user_id FROM co_viewers)
),
ranked AS (
    SELECT i.id, i.title, i.price, i.status, i.listed_at, count(DISTINCT t.user_id)::integer AS co_viewers
    FROM touched t
    JOIN items i ON i.id = t.item_id
    CROSS JOIN x
    WHERE i.id <> x.id
      AND i.status = 'listed'
      AND i.hidden_at IS NULL
      AND i.seller_id <> x.seller_id
      AND (sqlc.narg(viewer_id)::uuid IS NULL OR i.seller_id <> sqlc.narg(viewer_id)::uuid)
    GROUP BY i.id
    HAVING count(DISTINCT t.user_id) >= sqlc.arg(min_co_viewers)::integer
    ORDER BY co_viewers DESC, i.listed_at DESC, i.id DESC
    LIMIT sqlc.arg(row_limit)
)
SELECT
    r.id, r.title, r.price, r.status, r.listed_at, r.co_viewers,
    (SELECT count(*) FROM likes l WHERE l.item_id = r.id)::integer AS like_count,
    EXISTS (SELECT 1 FROM likes l WHERE l.item_id = r.id AND l.user_id = sqlc.narg(viewer_id)::uuid) AS liked_by_me,
    EXISTS (SELECT 1 FROM item_saves s WHERE s.item_id = r.id AND s.user_id = sqlc.narg(viewer_id)::uuid) AS saved_by_me,
    EXISTS (SELECT 1 FROM item_media m WHERE m.item_id = r.id AND m.media_type = 'video') AS has_video,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = r.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM ranked r
ORDER BY r.co_viewers DESC, r.listed_at DESC, r.id DESC;

-- name: ListSimilarItems :many
-- 「似た商品」。商品 X と同じ親カテゴリの中（同じカテゴリ ＋ 兄弟のカテゴリ）から、項目の近さの点数で選ぶ。
--   同じカテゴリ                      4（兄弟のカテゴリなら 2。候補はこのどちらかだけ）
--   同じ色                            2
--   同じブランド（大文字・小文字・前後の空白は無視） 2
--   どちら向けが同じか、どちらかが男女兼用 1
--   合う身長の幅が重なる（両方にあるとき）  1
--   価格が X の ±40% 以内              1
-- 並び順：点数 → 新しい順 → ID。出品中・非表示でない・X ではない・見ている本人のものではない商品だけ。
-- 候補を同じ親カテゴリに絞るので、items_listed_filter_idx（category_code が先頭。status = 'listed' の部分索引）が使える。
WITH x AS (
    SELECT i.id, i.category_code, c.parent_code, i.color_code, i.gender_target,
           i.fit_height_min, i.fit_height_max, NULLIF(lower(btrim(i.brand)), '') AS brand, i.price
    FROM items i
    JOIN categories c ON c.code = i.category_code
    WHERE i.id = sqlc.arg(item_id)::uuid
),
family AS (
    SELECT c.code
    FROM categories c CROSS JOIN x
    WHERE c.code = x.category_code
       OR (x.parent_code IS NOT NULL AND c.parent_code = x.parent_code)
       OR c.parent_code = x.category_code -- X が親カテゴリのとき（ふつうはない）は、その子カテゴリ
),
scored AS (
    SELECT
        i.id, i.title, i.price, i.status, i.listed_at,
        (CASE WHEN i.category_code = x.category_code THEN 4 ELSE 2 END
         + CASE WHEN i.color_code IS NOT NULL AND i.color_code = x.color_code THEN 2 ELSE 0 END
         + CASE WHEN x.brand IS NOT NULL AND lower(btrim(i.brand)) = x.brand THEN 2 ELSE 0 END
         + CASE WHEN i.gender_target = x.gender_target OR i.gender_target = 'unisex' OR x.gender_target = 'unisex'
                THEN 1 ELSE 0 END
         + CASE WHEN i.fit_height_min IS NOT NULL AND x.fit_height_min IS NOT NULL
                     AND i.fit_height_min <= x.fit_height_max AND x.fit_height_min <= i.fit_height_max
                THEN 1 ELSE 0 END
         + CASE WHEN x.price IS NOT NULL AND i.price BETWEEN x.price * 0.6 AND x.price * 1.4 THEN 1 ELSE 0 END
        )::integer AS score
    FROM items i
    CROSS JOIN x
    WHERE i.status = 'listed'
      AND i.hidden_at IS NULL
      AND i.id <> x.id
      AND i.category_code IN (SELECT code FROM family)
      AND (sqlc.narg(viewer_id)::uuid IS NULL OR i.seller_id <> sqlc.narg(viewer_id)::uuid)
    ORDER BY score DESC, i.listed_at DESC, i.id DESC
    LIMIT sqlc.arg(row_limit)
)
SELECT
    s.id, s.title, s.price, s.status, s.listed_at, s.score,
    (SELECT count(*) FROM likes l WHERE l.item_id = s.id)::integer AS like_count,
    EXISTS (SELECT 1 FROM likes l WHERE l.item_id = s.id AND l.user_id = sqlc.narg(viewer_id)::uuid) AS liked_by_me,
    EXISTS (SELECT 1 FROM item_saves s2 WHERE s2.item_id = s.id AND s2.user_id = sqlc.narg(viewer_id)::uuid) AS saved_by_me,
    EXISTS (SELECT 1 FROM item_media m WHERE m.item_id = s.id AND m.media_type = 'video') AS has_video,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = s.id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path
FROM scored s
ORDER BY s.score DESC, s.listed_at DESC, s.id DESC;

-- name: ListReferencePrices :many
-- 一覧の「○%お得」のため、商品の新品参考価格（013）をまとめて読む。参考価格がない商品の行は reference_price が NULL。
SELECT id, reference_price
FROM items
WHERE id = ANY (sqlc.arg(ids)::uuid[]);
