-- wanted モジュールの SQL（「探してます」投稿。api-design.md 4.14。2026-11-01）。
-- wanted_posts の持ち主は wanted。ほかの表（search_events・transactions・items・users・notifications）は
-- 読み取り専用の JOIN の例外（architecture.md）で読むだけ。書き込みはそれぞれの持ち主（demand・notification）に頼む。
--
-- 「同じ条件を探している人」（seekers）は、出品フォームの「この条件を探している人」（demand の CountSeekersForCondition）と
-- 同じ考え方を、投稿の条件（色は複数・対象と身長は省略できる）に当てたもの：
--   過去 30 日・見ただけ（view）は数えない・同じ人は 1 人・書いた本人の投稿（wanted_post）も 1 人に数える
--   カテゴリ：同じカテゴリ、その親カテゴリ、または（投稿が親カテゴリなら）その子カテゴリで探した人
--   色　　　：投稿が色を問わない、探した人が色を指定していない、または色が 1 つでも重なる
--   対象　　：どちらかが指定なし・男女兼用、または同じ対象
--   身長　　：どちらかが身長なし、または同じ 5cm のまとまり
-- 正確な人数を返すので、外に出す前に demand.SeekerLabel で 3 人未満を「少数」にする（k = 3）。

-- name: LockWantedAuthor :exec
-- 同じ人の投稿を 1 つずつ順に通す（1 人 5 件・1 日 10 件を、同時に送られても超えないように）。トランザクションの終わりで外れる。
SELECT pg_advisory_xact_lock(hashtextextended('wanted_posts:' || sqlc.arg(author_id)::uuid::text, 0));

-- name: CountOpenWantedPostsByAuthor :one
-- 受付中（閉じていない・期限が来ていない）の投稿の数。
SELECT count(*)::integer
FROM wanted_posts
WHERE author_id = sqlc.arg(author_id) AND status = 'open' AND expires_at > now();

-- name: CountWantedPostsCreatedSince :one
-- since（日本時間の今日の 0 時）からの投稿の数（閉じたものも数える）。
SELECT count(*)::integer
FROM wanted_posts
WHERE author_id = sqlc.arg(author_id) AND created_at >= sqlc.arg(since)::timestamptz;

-- name: CreateWantedPost :one
INSERT INTO wanted_posts (author_id, category_code, color_codes, gender_target, height_cm, size_label, budget_max, note, expires_at)
VALUES (sqlc.arg(author_id), sqlc.arg(category_code), sqlc.arg(color_codes)::text[], sqlc.narg(gender_target),
        sqlc.narg(height_cm), sqlc.narg(size_label), sqlc.narg(budget_max), sqlc.arg(note), sqlc.arg(expires_at))
RETURNING id;

-- name: ListOpenWantedPosts :many
-- 受付中の投稿を新しい順に（GET /api/wanted-posts）。cursor は (created_at, id)。
-- category を渡したら、そのカテゴリ・その子カテゴリ・その親カテゴリの投稿（「アウター」の投稿は「ジャケット」で絞っても出る）。
-- 書いた人の ID は「見ている人の投稿か」を決めるためだけに返す（外には出さない）。
SELECT
    p.id, p.author_id, p.category_code, cat.name_ja AS category_name, p.color_codes, p.gender_target, p.height_cm,
    p.size_label, p.budget_max, p.note, p.status, p.expires_at, p.closed_at, p.created_at,
    COALESCE((SELECT array_agg(c.name_ja ORDER BY array_position(p.color_codes, c.code))
              FROM colors c WHERE c.code = ANY (p.color_codes)), '{}')::text[] AS color_names,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '30 days'
       AND e.event_type <> 'view'
       AND (e.category_code IN (p.category_code, cat.parent_code)
            OR e.category_code IN (SELECT ch.code FROM categories ch WHERE ch.parent_code = p.category_code))
       AND (cardinality(p.color_codes) = 0 OR cardinality(e.color_codes) = 0 OR e.color_codes && p.color_codes)
       AND (p.gender_target IS NULL OR p.gender_target = 'unisex' OR e.gender_target IS NULL
            OR e.gender_target = 'unisex' OR e.gender_target = p.gender_target)
       AND (p.height_cm IS NULL OR e.height_bucket IS NULL OR e.height_bucket = (p.height_cm + 2) / 5 * 5)
    )::integer AS seekers
FROM wanted_posts p
JOIN categories cat ON cat.code = p.category_code
WHERE p.status = 'open'
  AND p.expires_at > now()
  AND (sqlc.narg(category_code)::text IS NULL
       OR p.category_code IN (SELECT c2.code FROM categories c2
                              WHERE c2.code = sqlc.narg(category_code)::text OR c2.parent_code = sqlc.narg(category_code)::text)
       OR p.category_code = (SELECT c3.parent_code FROM categories c3 WHERE c3.code = sqlc.narg(category_code)::text))
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (p.created_at, p.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListWantedPostsByAuthor :many
-- 自分の投稿（受付中・閉じた・期限切れのすべて）を新しい順に（GET /api/users/me/wanted-posts）。
SELECT
    p.id, p.author_id, p.category_code, cat.name_ja AS category_name, p.color_codes, p.gender_target, p.height_cm,
    p.size_label, p.budget_max, p.note, p.status, p.expires_at, p.closed_at, p.created_at,
    COALESCE((SELECT array_agg(c.name_ja ORDER BY array_position(p.color_codes, c.code))
              FROM colors c WHERE c.code = ANY (p.color_codes)), '{}')::text[] AS color_names,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '30 days'
       AND e.event_type <> 'view'
       AND (e.category_code IN (p.category_code, cat.parent_code)
            OR e.category_code IN (SELECT ch.code FROM categories ch WHERE ch.parent_code = p.category_code))
       AND (cardinality(p.color_codes) = 0 OR cardinality(e.color_codes) = 0 OR e.color_codes && p.color_codes)
       AND (p.gender_target IS NULL OR p.gender_target = 'unisex' OR e.gender_target IS NULL
            OR e.gender_target = 'unisex' OR e.gender_target = p.gender_target)
       AND (p.height_cm IS NULL OR e.height_bucket IS NULL OR e.height_bucket = (p.height_cm + 2) / 5 * 5)
    )::integer AS seekers
FROM wanted_posts p
JOIN categories cat ON cat.code = p.category_code
WHERE p.author_id = sqlc.arg(author_id)
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (p.created_at, p.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT sqlc.arg(row_limit);

-- name: GetWantedPost :one
-- 投稿 1 件（作った直後・閉じた直後の返事に使う）。一覧と同じ列。
SELECT
    p.id, p.author_id, p.category_code, cat.name_ja AS category_name, p.color_codes, p.gender_target, p.height_cm,
    p.size_label, p.budget_max, p.note, p.status, p.expires_at, p.closed_at, p.created_at,
    COALESCE((SELECT array_agg(c.name_ja ORDER BY array_position(p.color_codes, c.code))
              FROM colors c WHERE c.code = ANY (p.color_codes)), '{}')::text[] AS color_names,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '30 days'
       AND e.event_type <> 'view'
       AND (e.category_code IN (p.category_code, cat.parent_code)
            OR e.category_code IN (SELECT ch.code FROM categories ch WHERE ch.parent_code = p.category_code))
       AND (cardinality(p.color_codes) = 0 OR cardinality(e.color_codes) = 0 OR e.color_codes && p.color_codes)
       AND (p.gender_target IS NULL OR p.gender_target = 'unisex' OR e.gender_target IS NULL
            OR e.gender_target = 'unisex' OR e.gender_target = p.gender_target)
       AND (p.height_cm IS NULL OR e.height_bucket IS NULL OR e.height_bucket = (p.height_cm + 2) / 5 * 5)
    )::integer AS seekers
FROM wanted_posts p
JOIN categories cat ON cat.code = p.category_code
WHERE p.id = sqlc.arg(id);

-- name: CloseWantedPost :execrows
-- 書いた人が閉じる。受付中のものだけ（ほかの人の投稿・もう閉じたものは 0 行）。
UPDATE wanted_posts
SET status = 'closed', closed_at = now()
WHERE id = sqlc.arg(id) AND author_id = sqlc.arg(author_id) AND status = 'open';

-- name: ListWantedCategories :many
-- カテゴリのマスタ（入力の確かめと、通知の文の名前に使う）。
SELECT code, parent_code, name_ja FROM categories;

-- name: ListWantedColors :many
-- 色のマスタ（入力の確かめに使う）。
SELECT code, name_ja FROM colors;

-- name: ListLikelyOwnersForWanted :many
-- 「持っていそうな人」：このアプリで、投稿の条件に合う服を買った（取引が完了した）人。1 人 1 件（いちばん新しく受け取ったもの）。
--   カテゴリ：投稿のカテゴリか、その子カテゴリ（「アウター」の投稿なら、買ったジャケットも合う）
--   色　　　：投稿が色を問わない、または買った服の色が投稿の色のどれか
--   対象　　：投稿が「どちらでも」・男女兼用、または買った服が同じ対象か男女兼用
-- 除く人：投稿した本人、「持っていそうな物」のお知らせをオフにした人（users.notification_frequency = 'off'）、
--         今日（日本時間）すでにこの種類のお知らせを受け取った人（1 人 1 日 1 件まで）、この投稿でもう受け取った人。
--         その服をもうワンタップ再出品して、出品中・売り切れの服（もう手もとにない・もう出している）。
-- 新しく受け取った人から、多くても row_limit 人（50）。transactions・items・users・notifications は読み取り専用の JOIN の例外。
SELECT b.buyer_id, b.item_id, b.title, b.category_code, b.color_code, b.gender_target, b.fit_height_min, b.fit_height_max
FROM (
    SELECT DISTINCT ON (t.buyer_id)
        t.buyer_id, i.id AS item_id, i.title, i.category_code, i.color_code, i.gender_target,
        i.fit_height_min, i.fit_height_max, t.completed_at
    FROM transactions t
    JOIN items i ON i.id = t.item_id
    JOIN users u ON u.id = t.buyer_id
    WHERE t.status = 'completed'
      AND t.buyer_id <> sqlc.arg(author_id)
      AND u.notification_frequency <> 'off'
      AND NOT EXISTS (SELECT 1 FROM items r
                      WHERE r.relisted_from_item_id = i.id AND r.seller_id = t.buyer_id
                        AND r.status IN ('listed', 'sold') AND r.hidden_at IS NULL)
      AND i.category_code IN (SELECT c.code FROM categories c
                              WHERE c.code = sqlc.arg(category_code)::text OR c.parent_code = sqlc.arg(category_code)::text)
      AND (cardinality(sqlc.arg(color_codes)::text[]) = 0 OR i.color_code = ANY (sqlc.arg(color_codes)::text[]))
      AND (sqlc.narg(gender_target)::text IS NULL OR sqlc.narg(gender_target)::text = 'unisex'
           OR i.gender_target IN (sqlc.narg(gender_target)::text, 'unisex'))
      AND NOT EXISTS (SELECT 1 FROM notifications n
                      WHERE n.user_id = t.buyer_id AND n.type = 'wanted_owner'
                        AND (n.created_at >= sqlc.arg(day_start)::timestamptz
                             OR n.payload->>'postId' = sqlc.arg(post_id)::uuid::text))
    ORDER BY t.buyer_id, t.completed_at DESC
) b
ORDER BY b.completed_at DESC
LIMIT sqlc.arg(row_limit);

-- name: ListWantedPostsMatchingItem :many
-- 新しく出品された商品に合う、受付中の探してます（出品者本人の投稿は除く）。書いた人ごとに 1 件（いちばん新しい投稿）。
--   カテゴリ：投稿が商品と同じカテゴリか、その親カテゴリ
--   色　　　：投稿が色を問わない、または商品の色が投稿の色のどれか
--   対象　　：どちらかが「どちらでも」・男女兼用、または同じ
--   身長　　：投稿に身長がない、商品に合う身長の幅がない、または投稿の身長が幅 ±2cm に入る
--   予算　　：投稿に予算がない、または商品の価格が予算の上限以下
-- 書いた人が多いときは、新しい投稿の人から row_limit 人（50）まで。
SELECT m.id, m.author_id
FROM (
    SELECT DISTINCT ON (p.author_id) p.id, p.author_id, p.created_at
    FROM wanted_posts p
    WHERE p.status = 'open'
      AND p.expires_at > now()
      AND p.author_id <> sqlc.arg(seller_id)
      AND p.category_code IN (sqlc.arg(category_code)::text,
                              (SELECT c.parent_code FROM categories c WHERE c.code = sqlc.arg(category_code)::text))
      AND (sqlc.narg(color_code)::text IS NULL OR cardinality(p.color_codes) = 0 OR sqlc.narg(color_code)::text = ANY (p.color_codes))
      AND (p.gender_target IS NULL OR p.gender_target = 'unisex' OR sqlc.arg(gender_target)::text = 'unisex'
           OR p.gender_target = sqlc.arg(gender_target)::text)
      AND (p.height_cm IS NULL OR sqlc.narg(fit_min)::integer IS NULL OR sqlc.narg(fit_max)::integer IS NULL
           OR p.height_cm BETWEEN sqlc.narg(fit_min)::integer - 2 AND sqlc.narg(fit_max)::integer + 2)
      AND (p.budget_max IS NULL OR sqlc.arg(price)::integer <= p.budget_max)
    ORDER BY p.author_id, p.created_at DESC
) m
ORDER BY m.created_at DESC
LIMIT sqlc.arg(row_limit);
