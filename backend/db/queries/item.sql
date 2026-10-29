-- name: SearchItems :many
-- 商品の検索・一覧（GET /api/items）。
-- 絞り込みは「パラメータが NULL ならその条件は使わない」形にして、1 本の SQL にまとめている。
-- 並び替えも CASE で切り替える（並び替えごとに SQL を分けると、同じ絞り込みを 4 回書くことになるため）。
WITH matched AS (
    SELECT
        i.id,
        i.title,
        i.price,
        i.status,
        i.listed_at,
        (SELECT count(*) FROM likes l WHERE l.item_id = i.id)::integer AS like_count,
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
      AND (sqlc.narg(color)::text IS NULL OR i.color_code = sqlc.narg(color)::text)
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
      -- keyword は Go 側で % と _ を無効化（エスケープ）してから渡す
      AND (sqlc.narg(keyword)::text IS NULL
           OR i.title ILIKE '%' || sqlc.narg(keyword)::text || '%'
           OR i.brand ILIKE '%' || sqlc.narg(keyword)::text || '%')
)
SELECT
    m.id,
    m.title,
    m.price,
    m.status,
    m.listed_at,
    m.like_count,
    m.has_video,
    m.thumbnail_path,
    (SELECT count(*) FROM matched)::integer AS total_count
FROM matched m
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
-- 選ばれていない並び替えの CASE は NULL になり、並び順に影響しない。
-- 最後の id は「同じ価格・同じ時刻」の行の順番を毎回同じにするため（keyset 方式に必要）。
ORDER BY
    CASE WHEN sqlc.arg(sort)::text = 'price_asc'  THEN m.price END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'price_asc'  THEN m.id END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'price_desc' THEN m.price END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'likes'      THEN m.like_count END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'new'        THEN m.listed_at END DESC,
    m.id DESC
LIMIT sqlc.arg(row_limit)::integer;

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
INSERT INTO items (
    seller_id, status, title, description, category_code, color_code, material_code,
    brand, size_label, condition, price, shipping_method, gender_target,
    fit_height_min, fit_height_max, fit_height_source, source_ai_job_id, listed_at)
VALUES (
    sqlc.arg(seller_id), sqlc.arg(status), sqlc.arg(title), sqlc.arg(description),
    sqlc.arg(category_code), sqlc.narg(color_code), sqlc.narg(material_code),
    sqlc.narg(brand), sqlc.narg(size_label), sqlc.arg(condition), sqlc.narg(price),
    sqlc.narg(shipping_method), sqlc.arg(gender_target),
    sqlc.narg(fit_height_min), sqlc.narg(fit_height_max), sqlc.narg(fit_height_source), sqlc.narg(source_ai_job_id),
    CASE WHEN sqlc.arg(status)::text = 'listed' THEN now() END)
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
    i.listed_at, i.created_at, i.hidden_at,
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
    EXISTS (SELECT 1 FROM likes l WHERE l.item_id = i.id AND l.user_id = sqlc.narg(viewer_id)::uuid) AS liked_by_me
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
    status            = COALESCE(sqlc.narg(status), status)
WHERE id = sqlc.arg(id);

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
LIMIT sqlc.arg(row_limit)::integer;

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
