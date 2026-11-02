-- offer モジュールの SQL（値下げ交渉。price_offers）。
-- items・item_media・users を読むのは「読み取り専用の JOIN」の例外（architecture.md）。書き込みは price_offers だけ。
-- 期限切れは行を変えない：approved の行の expires_at を now() と比べる（バックグラウンドの処理は持たない）。

-- name: GetOfferItem :one
-- 提案の前に読む商品：見せてよいか（出品者・状態・非表示・値下げ交渉の設定）、価格、需要ログに使うジャンル。
SELECT i.id, i.seller_id, i.status, i.hidden_at, i.title, i.price, i.price_negotiation,
       i.category_code, i.color_code, i.material_code, i.gender_target, i.fit_height_min, i.fit_height_max
FROM items i
WHERE i.id = sqlc.arg(id)
FOR SHARE OF i; -- 提案を入れる間、購入（sold への更新）を待たせる。売り切れの商品に提案が残らないように

-- name: UpsertOffer :one
-- 提案を出す。同じ人・同じ商品・同じ向きの提案があれば、同じ行を上書きして返事待ち（pending）に戻す
-- （「出し直すと古い提案は置きかわる」。承認済み・お断り済みのものも置きかわる）。
INSERT INTO price_offers (item_id, buyer_id, seller_id, listing_price, price, message)
VALUES (sqlc.arg(item_id), sqlc.arg(buyer_id), sqlc.arg(seller_id), sqlc.arg(listing_price), sqlc.arg(price), sqlc.arg(message))
ON CONFLICT (item_id, buyer_id, direction) DO UPDATE
SET listing_price = EXCLUDED.listing_price,
    price         = EXCLUDED.price,
    message       = EXCLUDED.message,
    status        = 'pending',
    responded_at  = NULL,
    expires_at    = NULL,
    updated_at    = now()
RETURNING id, updated_at;

-- name: GetOffer :one
-- 提案 1 件と、画面に出す商品名・サムネイル・買い手の名前。
SELECT
    o.id, o.item_id, o.buyer_id, o.seller_id, o.listing_price, o.price, o.message, o.status,
    o.responded_at, o.expires_at, o.created_at, o.updated_at,
    i.title AS item_title, i.status AS item_status,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = o.item_id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path,
    b.display_name AS buyer_display_name
FROM price_offers o
JOIN items i ON i.id = o.item_id
JOIN users b ON b.id = o.buyer_id
WHERE o.id = sqlc.arg(id);

-- name: GetMyOfferForItem :one
-- 買い手が自分の提案を見る（商品詳細・購入画面）。
SELECT
    o.id, o.item_id, o.buyer_id, o.seller_id, o.listing_price, o.price, o.message, o.status,
    o.responded_at, o.expires_at, o.created_at, o.updated_at,
    i.title AS item_title, i.status AS item_status,
    ''::text AS thumbnail_path,
    b.display_name AS buyer_display_name
FROM price_offers o
JOIN items i ON i.id = o.item_id
JOIN users b ON b.id = o.buyer_id
WHERE o.item_id = sqlc.arg(item_id) AND o.buyer_id = sqlc.arg(buyer_id) AND o.direction = 'buyer_to_seller';

-- name: ListOffersForSeller :many
-- 出品者の「届いた交渉」：返事待ちと、承認済み（期限内かは Go で見る）。item_id を渡すとその商品だけ。返事待ちが先、新しい順。
SELECT
    o.id, o.item_id, o.buyer_id, o.seller_id, o.listing_price, o.price, o.message, o.status,
    o.responded_at, o.expires_at, o.created_at, o.updated_at,
    i.title AS item_title, i.status AS item_status,
    COALESCE((SELECT m.storage_path FROM item_media m
              WHERE m.item_id = o.item_id AND m.media_type = 'photo'
              ORDER BY m.position LIMIT 1), '')::text AS thumbnail_path,
    b.display_name AS buyer_display_name
FROM price_offers o
JOIN items i ON i.id = o.item_id
JOIN users b ON b.id = o.buyer_id
WHERE o.seller_id = sqlc.arg(seller_id)
  AND o.status IN ('pending', 'approved')
  AND i.status = 'listed' AND i.hidden_at IS NULL
  AND (sqlc.narg(item_id)::uuid IS NULL OR o.item_id = sqlc.narg(item_id)::uuid)
ORDER BY (o.status = 'pending') DESC, o.updated_at DESC, o.id DESC
LIMIT sqlc.arg(row_limit);

-- name: AnswerOffer :one
-- 出品者の返事。返事待ち（pending）のときだけ（先に誰かが答えていたら 0 行）。承認なら expires_at を入れる。
UPDATE price_offers
SET status       = sqlc.arg(status),
    responded_at = now(),
    expires_at   = CASE WHEN sqlc.arg(status)::text = 'approved' THEN now() + make_interval(hours => sqlc.arg(valid_hours)::int) ELSE NULL END,
    updated_at   = now()
WHERE id = sqlc.arg(id) AND seller_id = sqlc.arg(seller_id) AND status = 'pending'
RETURNING id, updated_at, expires_at;

-- name: RedeemApprovedOffer :one
-- 購入のとき：この買い手の、期限内の承認済みの提案を「この値段で買われた」にして、値段を返す。
-- 商品の行を sold にした（MarkItemSold）あとに、同じ DB トランザクションの中で呼ぶ。
UPDATE price_offers
SET status = 'purchased', updated_at = now()
WHERE item_id = sqlc.arg(item_id) AND buyer_id = sqlc.arg(buyer_id) AND direction = 'buyer_to_seller'
  AND status = 'approved' AND expires_at > now()
RETURNING id, price;

-- name: CloseOpenOffersForItem :execrows
-- 購入されたとき：その商品の、まだ決まっていない提案（返事待ち・承認済み）を終わりにする。
UPDATE price_offers
SET status = 'closed', updated_at = now()
WHERE item_id = sqlc.arg(item_id) AND status IN ('pending', 'approved');
