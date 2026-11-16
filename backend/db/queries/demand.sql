-- name: LatestSnapshotAt :one
-- いちばん新しい集計回の時刻。1 回も集計していなければ行なし（pgx.ErrNoRows）。
SELECT snapshot_at
FROM demand_snapshots
ORDER BY snapshot_at DESC
LIMIT 1;

-- name: ListSnapshotGenres :many
-- 指定した集計回のランキング（GET /api/demand/rankings）。
-- previousRank のために「24 時間前にいちばん近い回」の同じジャンルの順位もつなぐ（db-design.md 4.5）。
-- people_count は正確な人数。外に出す前に demand usecase で 3 人未満を「少数」に置きかえる。
WITH previous AS (
    SELECT p.snapshot_at
    FROM demand_snapshots p
    WHERE p.snapshot_at < sqlc.arg(snapshot_at)::timestamptz
    ORDER BY abs(EXTRACT(EPOCH FROM (p.snapshot_at - (sqlc.arg(snapshot_at)::timestamptz - interval '24 hours'))))
    LIMIT 1
)
SELECT
    s.rank,
    prev.rank        AS previous_rank,
    prev.people_count AS previous_people_count, -- 前の回の人数（順位を人数順に付け直すため。外には出さない）
    s.category_code,
    c.name_ja        AS category_name,
    s.color_code,
    col.name_ja      AS color_name,
    s.height_bucket,
    s.gender_target,
    s.people_count,
    s.budget_median,
    s.condition_min_mode,
    s.material_breakdown
FROM demand_snapshots s
JOIN categories c    ON c.code = s.category_code
LEFT JOIN colors col ON col.code = s.color_code
-- 色・身長・対象は NULL（指定なし）もありうるので、NULL どうしも「同じ」とみなして比べる
LEFT JOIN demand_snapshots prev
       ON prev.snapshot_at = (SELECT snapshot_at FROM previous)
      AND prev.category_code = s.category_code
      AND prev.color_code    IS NOT DISTINCT FROM s.color_code
      AND prev.height_bucket IS NOT DISTINCT FROM s.height_bucket
      AND prev.gender_target IS NOT DISTINCT FROM s.gender_target
WHERE s.snapshot_at = sqlc.arg(snapshot_at)::timestamptz
  -- メンズ・レディースを選んでも、男女兼用（unisex）のジャンルは一緒に出す（/api/items と同じ）
  AND (sqlc.narg(gender)::text IS NULL OR s.gender_target IN (sqlc.narg(gender)::text, 'unisex'))
  -- 親カテゴリ（例: outerwear）を選んだら、その子カテゴリも含める
  AND (sqlc.narg(category)::text IS NULL
       OR s.category_code = sqlc.narg(category)::text
       OR c.parent_code = sqlc.narg(category)::text)
ORDER BY s.rank
LIMIT sqlc.arg(row_limit)::integer;

-- name: ListLiveGenres :many
-- まだ 1 回も集計していないとき用。ビューから直接計算する（重いので普段は使わない）。
-- 順位の付け方は RefreshDemandSnapshot と同じ。順位は絞り込む前の全体でつける
-- （そのため、順位をつける部分を FROM の中のサブクエリにして、絞り込みは外側で行う）。
WITH breakdown AS (
    SELECT
        b.category_code, b.color_code, b.height_bucket, b.gender_target,
        jsonb_object_agg(COALESCE(b.material_code, 'none'), b.people_count) AS material_breakdown
    FROM demand_material_breakdown_live b
    GROUP BY b.category_code, b.color_code, b.height_bucket, b.gender_target
)
SELECT
    r.rank,
    c.code          AS category_code,
    c.name_ja       AS category_name,
    r.color_code,
    col.name_ja     AS color_name,
    r.height_bucket,
    r.gender_target,
    r.people_count,
    r.budget_median,
    r.condition_min_mode,
    COALESCE(bd.material_breakdown, '{}'::jsonb)::jsonb AS material_breakdown
FROM (
    SELECT
        d.*,
        row_number() OVER (ORDER BY d.score DESC, d.people_count DESC, d.category_code)::integer AS rank
    FROM demand_scores_live d
) r
JOIN categories c    ON c.code = r.category_code
LEFT JOIN colors col ON col.code = r.color_code
LEFT JOIN breakdown bd
       ON bd.category_code = r.category_code
      AND bd.color_code    IS NOT DISTINCT FROM r.color_code
      AND bd.height_bucket IS NOT DISTINCT FROM r.height_bucket
      AND bd.gender_target IS NOT DISTINCT FROM r.gender_target
WHERE (sqlc.narg(gender)::text IS NULL OR r.gender_target IN (sqlc.narg(gender)::text, 'unisex'))
  AND (sqlc.narg(category)::text IS NULL
       OR r.category_code = sqlc.narg(category)::text
       OR c.parent_code = sqlc.narg(category)::text)
ORDER BY r.rank
LIMIT sqlc.arg(row_limit)::integer;

-- name: RefreshDemandSnapshot :execrows
-- 今の需要（ビュー）に順位をつけて demand_snapshots に書き写す（db-design.md 4.4）。
-- INSERT ... SELECT の 1 文なので、途中で失敗しても半端な回は残らない。
-- 素材の内訳は {"leather": 3, "suede": 1, "none": 2} の形（"none" = 素材の指定なし）。
WITH breakdown AS (
    SELECT
        b.category_code, b.color_code, b.height_bucket, b.gender_target,
        jsonb_object_agg(COALESCE(b.material_code, 'none'), b.people_count) AS material_breakdown
    FROM demand_material_breakdown_live b
    GROUP BY b.category_code, b.color_code, b.height_bucket, b.gender_target
)
INSERT INTO demand_snapshots
    (snapshot_at, rank, category_code, color_code, height_bucket, gender_target,
     people_count, score, budget_median, condition_min_mode, material_breakdown)
SELECT
    sqlc.arg(snapshot_at)::timestamptz,
    row_number() OVER (ORDER BY d.score DESC, d.people_count DESC, d.category_code),
    d.category_code, d.color_code, d.height_bucket, d.gender_target,
    d.people_count, d.score, d.budget_median, d.condition_min_mode,
    COALESCE(bd.material_breakdown, '{}'::jsonb)
FROM demand_scores_live d
LEFT JOIN breakdown bd
       ON bd.category_code = d.category_code
      AND bd.color_code    IS NOT DISTINCT FROM d.color_code
      AND bd.height_bucket IS NOT DISTINCT FROM d.height_bucket
      AND bd.gender_target IS NOT DISTINCT FROM d.gender_target;

-- name: DeleteSnapshotsBefore :execrows
-- 古い集計回を消す（35 日より前。db-design.md 5 章）。
DELETE FROM demand_snapshots
WHERE snapshot_at < sqlc.arg(before)::timestamptz;

-- name: ListMaterials :many
-- 素材の内訳に日本語名をつけるためのマスタ。
SELECT code, name_ja
FROM materials
ORDER BY sort_order;

-- =========================================================
-- 需要ログの記録（search_events。api-design.md 3 章）
-- =========================================================

-- name: InsertSearchEvent :exec
-- 需要ログを 1 行入れる。色・素材は配列（複数選択。重みを色の数で割るのはビュー demand_scores_live）。
INSERT INTO search_events (
    user_id, event_type, category_code, color_codes, material_codes,
    height_bucket, height_source, gender_target, condition_min, price_min, price_max,
    raw_keyword, result_count, item_id, source
) VALUES (
    sqlc.arg(user_id), sqlc.arg(event_type), sqlc.narg(category_code),
    sqlc.arg(color_codes)::text[], sqlc.arg(material_codes)::text[],
    sqlc.narg(height_bucket), sqlc.narg(height_source), sqlc.narg(gender_target),
    sqlc.narg(condition_min), sqlc.narg(price_min), sqlc.narg(price_max),
    sqlc.narg(raw_keyword), sqlc.narg(result_count), sqlc.narg(item_id), sqlc.narg(source)
);

-- name: HasGenreAffinity :one
-- フィードからのいいねを需要に数えてよいか（requirements.md 5 章「いいねの扱い」の簡単な版）：
-- 同じ人が since 以降に、同じカテゴリ・同じ色の「別の」商品に、いいね・保存・詳細の閲覧をしていれば true。
-- likes / item_saves / item_views は item の表なので、読み取り専用の JOIN の例外（architecture.md）。
SELECT (
    EXISTS (SELECT 1 FROM likes l JOIN items i ON i.id = l.item_id
            WHERE l.user_id = sqlc.arg(user_id) AND l.item_id <> sqlc.arg(item_id)
              AND l.created_at >= sqlc.arg(since)::timestamptz
              AND i.category_code = sqlc.arg(category_code)
              AND i.color_code IS NOT DISTINCT FROM sqlc.narg(color_code)::text)
    OR EXISTS (SELECT 1 FROM item_saves s JOIN items i ON i.id = s.item_id
               WHERE s.user_id = sqlc.arg(user_id) AND s.item_id <> sqlc.arg(item_id)
                 AND s.created_at >= sqlc.arg(since)::timestamptz
                 AND i.category_code = sqlc.arg(category_code)
                 AND i.color_code IS NOT DISTINCT FROM sqlc.narg(color_code)::text)
    OR EXISTS (SELECT 1 FROM item_views v JOIN items i ON i.id = v.item_id
               WHERE v.user_id = sqlc.arg(user_id) AND v.item_id <> sqlc.arg(item_id)
                 AND v.last_viewed_at >= sqlc.arg(since)::timestamptz
                 AND i.category_code = sqlc.arg(category_code)
                 AND i.color_code IS NOT DISTINCT FROM sqlc.narg(color_code)::text)
)::boolean AS has_affinity;

-- =========================================================
-- 急上昇・持っていそうな物（api-design.md 4.7）
-- =========================================================

-- name: SnapshotNear :one
-- target にいちばん近い集計回（from〜to の範囲の中だけ）。急上昇の「比べる前の回」を探す。なければ行なし。
SELECT s.snapshot_at
FROM (SELECT DISTINCT snapshot_at FROM demand_snapshots
      WHERE snapshot_at BETWEEN sqlc.arg(from_at)::timestamptz AND sqlc.arg(to_at)::timestamptz) s
ORDER BY abs(EXTRACT(EPOCH FROM (s.snapshot_at - sqlc.arg(target)::timestamptz)))
LIMIT 1;

-- name: ListStandbyItemsForGenre :many
-- 「持っていそうな物」に添える、本人のスタンバイ品（同じカテゴリ・色。色の指定がないジャンルなら色は問わない）。
-- items は item の表なので、読み取り専用の JOIN の例外（architecture.md）。
SELECT id, title
FROM items
WHERE seller_id = sqlc.arg(seller_id)
  AND status = 'standby'
  AND hidden_at IS NULL
  AND category_code = sqlc.arg(category_code)
  AND (sqlc.narg(color_code)::text IS NULL OR color_code = sqlc.narg(color_code)::text)
ORDER BY created_at DESC
LIMIT 3;

-- =========================================================
-- 探している人（需要の見える化。api-design.md 4.7 追記 2026-11-01）
-- 「探している人」＝ 過去 30 日に、その商品（または出品しようとしている条件）に当てはまる需要ログ（search_events。
-- 検索・0 件・検索条件の保存・いいね・商品の保存・公開の質問。見ただけ（閲覧 view）は「探している」と言えないので数えない。重みは使わない）を 1 回以上残した人の数（同じ人は 1 人）。
-- 当てはまる ＝ 次のすべて（SearchItems の「需要の多い順」と同じ考え方を、集計回ではなく生のログに当てたもの）：
--   カテゴリ：同じカテゴリか、その親カテゴリ（「アウター」で探した人はジャケットの商品も探している）
--   色　　　：色を指定していない、または選んだ色の中に商品の色がある
--   対象　　：指定なし・男女兼用・同じ対象（商品が男女兼用なら全部）
--   身長　　：身長がない、商品に合う身長の幅がない、または身長のまとまりが幅 ±2cm に入る
--   出品者本人の行動は数えない
-- 正確な人数を返すので、外に出す前に demand.PeopleLabel で 3 人未満を「少数」にする。
-- インデックス：search_events_category_created_idx (category_code, created_at)。
-- =========================================================

-- name: CountSeekersForItems :many
-- 一覧の商品ごとの「探している人」をまとめて数える（1 回の SQL。商品ごとに SQL を投げない）。
-- items・categories は item の表なので、読み取り専用の JOIN の例外（architecture.md）。
SELECT
    i.id AS item_id,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '30 days'
       AND e.event_type <> 'view' -- 見ただけの人は「探している人」に数えない
       AND e.category_code IN (i.category_code, c.parent_code)
       AND e.user_id <> i.seller_id
       AND e.user_id <> sqlc.arg(viewer_id)::uuid -- 見ている人も外す（誰も外さないときは nil の UUID）
       AND (i.color_code IS NULL OR cardinality(e.color_codes) = 0 OR i.color_code = ANY (e.color_codes))
       AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR i.gender_target = 'unisex'
            OR e.gender_target = i.gender_target)
       AND (e.height_bucket IS NULL OR i.fit_height_min IS NULL
            OR e.height_bucket BETWEEN i.fit_height_min - 2 AND i.fit_height_max + 2)
    )::integer AS people
FROM items i
JOIN categories c ON c.code = i.category_code
WHERE i.id = ANY (sqlc.arg(item_ids)::uuid[]);

-- name: ListSeekerIDsForItem :many
-- 「探している人」の中身（人の ID）。CountSeekersForItems と同じ当てはまり方（変えるときは 2 つ一緒に。
-- 同じ結果になることは seekers の DB テスト TestListSeekerIDsMatchesCountDB が見張る）。
-- 探している人にオファーを送る（offer の SendSeekerOffer）の受け取り手の候補。需要ログの共有をやめた人（demand_opt_out）は入れない。
-- 出品者には人数だけを見せ、この ID は外に出さない。
SELECT DISTINCT e.user_id
FROM items i
JOIN categories c ON c.code = i.category_code
JOIN search_events e
  ON e.created_at >= now() - interval '30 days'
 AND e.event_type <> 'view'
 AND e.category_code IN (i.category_code, c.parent_code)
 AND e.user_id <> i.seller_id
 AND (i.color_code IS NULL OR cardinality(e.color_codes) = 0 OR i.color_code = ANY (e.color_codes))
 AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR i.gender_target = 'unisex'
      OR e.gender_target = i.gender_target)
 AND (e.height_bucket IS NULL OR i.fit_height_min IS NULL
      OR e.height_bucket BETWEEN i.fit_height_min - 2 AND i.fit_height_max + 2)
JOIN users u ON u.id = e.user_id AND NOT u.demand_opt_out
WHERE i.id = sqlc.arg(item_id)
LIMIT 5000;

-- name: CountSeekersForItemsBefore :many
-- CountSeekersForItems と同じ数え方で、days_ago 日前の時点の「探している人」（その日から遡った 30 日間）。
-- 出品者の分析画面で「探している人は増えているか」を見るのに使う（売りどきアラートの「7 日前」と同じ考え方）。
SELECT
    i.id AS item_id,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - make_interval(days => 30 + sqlc.arg(days_ago)::integer)
       AND e.created_at < now() - make_interval(days => sqlc.arg(days_ago)::integer)
       AND e.event_type <> 'view'
       AND e.category_code IN (i.category_code, c.parent_code)
       AND e.user_id <> i.seller_id
       AND (i.color_code IS NULL OR cardinality(e.color_codes) = 0 OR i.color_code = ANY (e.color_codes))
       AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR i.gender_target = 'unisex'
            OR e.gender_target = i.gender_target)
       AND (e.height_bucket IS NULL OR i.fit_height_min IS NULL
            OR e.height_bucket BETWEEN i.fit_height_min - 2 AND i.fit_height_max + 2)
    )::integer AS people
FROM items i
JOIN categories c ON c.code = i.category_code
WHERE i.id = ANY (sqlc.arg(item_ids)::uuid[]);

-- name: CountSeekersForCondition :one
-- 出品フォームの「この条件を探している人 ○人／予算の中心 ¥○」。まだ商品がないので、条件をそのまま受け取る。
-- 予算：1 人ごとに価格帯のまん中（片方だけならその値）の平均をとり、その中央値（db-design.md 4.3 と同じ）。
WITH per_user AS (
    SELECT
        e.user_id,
        avg(CASE WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL
                 THEN (e.price_min + e.price_max) / 2.0
                 ELSE COALESCE(e.price_max, e.price_min) END) AS budget
    FROM search_events e
    WHERE e.created_at >= now() - interval '30 days'
      AND e.event_type <> 'view' -- 見ただけの人は「探している人」に数えない
      AND e.category_code IN (sqlc.arg(category_code)::text,
                              (SELECT c.parent_code FROM categories c WHERE c.code = sqlc.arg(category_code)::text))
      AND e.user_id <> sqlc.arg(exclude_user_id)::uuid
      AND (sqlc.narg(color_code)::text IS NULL OR cardinality(e.color_codes) = 0 OR sqlc.narg(color_code)::text = ANY (e.color_codes))
      AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR sqlc.arg(gender_target)::text = 'unisex'
           OR e.gender_target = sqlc.arg(gender_target)::text)
      AND (e.height_bucket IS NULL OR sqlc.narg(fit_min)::integer IS NULL OR sqlc.narg(fit_max)::integer IS NULL
           OR e.height_bucket BETWEEN sqlc.narg(fit_min)::integer - 2 AND sqlc.narg(fit_max)::integer + 2)
    GROUP BY e.user_id
)
SELECT
    count(*)::integer      AS people,
    count(budget)::integer AS budget_people,
    COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY budget)::numeric), 0)::integer AS budget_median
FROM per_user;

-- name: ListMyGenreHints :many
-- ホームの「あなた向けの需要（出品のお誘い）」で、本人に近いジャンルを選ぶ手がかり：自分が出品した・買った商品のカテゴリと色。
-- items・transactions は別のモジュールの表なので、読み取り専用の JOIN の例外（architecture.md）。
SELECT i.category_code, i.color_code
FROM items i
WHERE i.seller_id = sqlc.arg(user_id) AND i.hidden_at IS NULL
UNION
SELECT i.category_code, i.color_code
FROM transactions t
JOIN items i ON i.id = t.item_id
WHERE t.buyer_id = sqlc.arg(user_id);

-- =========================================================
-- 出品フォームの価格のグラフと 3 つの作戦（GET /api/demand/price-insight。2026-11-01）
-- 条件の合わせ方は CountSeekersForCondition と同じ（見ただけの行動は数えない・自分の行動は数えない）。
-- 数字はすべてここ（SQL）と Go で作る。Gemini は使わない。外に出す前に demand.toPriceInsight で 3 人未満を隠す。
-- インデックス：search_events_category_created_idx (category_code, created_at)、items_listed_filter_idx。
-- =========================================================

-- name: PriceInsightBudgets :one
-- 探している人の数と、1 人ごとの予算（CountSeekersForCondition と同じ「1 人 1 つ」の予算。小さい順）。
-- 予算の並びは Go で百分位・「¥X なら何人に届くか」を出すためだけに使い、そのまま外には出さない。
WITH per_user AS (
    SELECT
        e.user_id,
        avg(CASE WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL
                 THEN (e.price_min + e.price_max) / 2.0
                 ELSE COALESCE(e.price_max, e.price_min) END) AS budget
    FROM search_events e
    WHERE e.created_at >= now() - interval '30 days'
      AND e.event_type <> 'view'
      AND e.category_code IN (sqlc.arg(category_code)::text,
                              (SELECT c.parent_code FROM categories c WHERE c.code = sqlc.arg(category_code)::text))
      AND e.user_id <> sqlc.arg(exclude_user_id)::uuid
      AND e.user_id <> sqlc.arg(also_exclude_user_id)::uuid -- 商品詳細では、出品者のほかに見ている人も外す（なければ nil の UUID）
      AND (sqlc.narg(color_code)::text IS NULL OR cardinality(e.color_codes) = 0 OR sqlc.narg(color_code)::text = ANY (e.color_codes))
      AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR sqlc.arg(gender_target)::text = 'unisex'
           OR e.gender_target = sqlc.arg(gender_target)::text)
      AND (e.height_bucket IS NULL OR sqlc.narg(fit_min)::integer IS NULL OR sqlc.narg(fit_max)::integer IS NULL
           OR e.height_bucket BETWEEN sqlc.narg(fit_min)::integer - 2 AND sqlc.narg(fit_max)::integer + 2)
    GROUP BY e.user_id
)
SELECT
    count(*)::integer AS people,
    COALESCE(array_agg(round(budget)::integer ORDER BY budget) FILTER (WHERE budget IS NOT NULL),
             '{}')::integer[] AS budgets
FROM per_user;

-- name: PriceInsightDaily :many
-- 直近 14 日（日本時間の日付。今日を含む）の、日ごとの探している人（その日に 1 回以上探した人の数）。
-- 人がいない日は行がない（Go で 0 を入れる）。
SELECT
    (e.created_at AT TIME ZONE 'Asia/Tokyo')::date AS day,
    count(DISTINCT e.user_id)::integer AS people
FROM search_events e
WHERE e.created_at >= (date_trunc('day', now() AT TIME ZONE 'Asia/Tokyo') - interval '13 days') AT TIME ZONE 'Asia/Tokyo'
  AND e.event_type <> 'view'
  AND e.category_code IN (sqlc.arg(category_code)::text,
                          (SELECT c.parent_code FROM categories c WHERE c.code = sqlc.arg(category_code)::text))
  AND e.user_id <> sqlc.arg(exclude_user_id)::uuid
  AND e.user_id <> sqlc.arg(also_exclude_user_id)::uuid -- 商品詳細では、出品者のほかに見ている人も外す（なければ nil の UUID）
  AND (sqlc.narg(color_code)::text IS NULL OR cardinality(e.color_codes) = 0 OR sqlc.narg(color_code)::text = ANY (e.color_codes))
  AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR sqlc.arg(gender_target)::text = 'unisex'
       OR e.gender_target = sqlc.arg(gender_target)::text)
  AND (e.height_bucket IS NULL OR sqlc.narg(fit_min)::integer IS NULL OR sqlc.narg(fit_max)::integer IS NULL
       OR e.height_bucket BETWEEN sqlc.narg(fit_min)::integer - 2 AND sqlc.narg(fit_max)::integer + 2)
GROUP BY 1
ORDER BY 1;

-- name: PriceInsightPeopleBefore :one
-- 7 日前の時点の探している人（その日から遡った 30 日間）。「増えているか」を、見張り・出品の分析と同じ窓で比べるため。
SELECT count(DISTINCT e.user_id)::integer AS people
FROM search_events e
WHERE e.created_at >= now() - interval '37 days'
  AND e.created_at < now() - interval '7 days'
  AND e.event_type <> 'view'
  AND e.category_code IN (sqlc.arg(category_code)::text,
                          (SELECT c.parent_code FROM categories c WHERE c.code = sqlc.arg(category_code)::text))
  AND e.user_id <> sqlc.arg(exclude_user_id)::uuid
  AND e.user_id <> sqlc.arg(also_exclude_user_id)::uuid -- 商品詳細では、出品者のほかに見ている人も外す（なければ nil の UUID）
  AND (sqlc.narg(color_code)::text IS NULL OR cardinality(e.color_codes) = 0 OR sqlc.narg(color_code)::text = ANY (e.color_codes))
  AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR sqlc.arg(gender_target)::text = 'unisex'
       OR e.gender_target = sqlc.arg(gender_target)::text)
  AND (e.height_bucket IS NULL OR sqlc.narg(fit_min)::integer IS NULL OR sqlc.narg(fit_max)::integer IS NULL
       OR e.height_bucket BETWEEN sqlc.narg(fit_min)::integer - 2 AND sqlc.narg(fit_max)::integer + 2);

-- name: PriceInsightRivals :one
-- いま出品中の似た商品（ライバル）の数と価格の中央値。カテゴリ・色が同じ（色の指定がなければ色は問わない）、
-- 対象が合う、合う身長の幅が重なる（±2cm。どちらかに幅がなければ重なるとみなす）。自分の出品は数えない。
-- items は item の表なので、読み取り専用の JOIN の例外（architecture.md）。出品中の商品の価格はもともと公開の情報。
SELECT
    count(*)::integer AS items,
    COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY i.price)::numeric), 0)::integer AS price_median
FROM items i
WHERE i.status = 'listed'
  AND i.hidden_at IS NULL
  AND i.price IS NOT NULL
  AND i.category_code = sqlc.arg(category_code)::text
  AND i.seller_id <> sqlc.arg(exclude_user_id)::uuid
  AND (sqlc.narg(color_code)::text IS NULL OR i.color_code = sqlc.narg(color_code)::text)
  AND (i.gender_target = 'unisex' OR sqlc.arg(gender_target)::text = 'unisex'
       OR i.gender_target = sqlc.arg(gender_target)::text)
  AND (i.fit_height_min IS NULL OR sqlc.narg(fit_min)::integer IS NULL OR sqlc.narg(fit_max)::integer IS NULL
       OR (i.fit_height_min <= sqlc.narg(fit_max)::integer + 2 AND i.fit_height_max >= sqlc.narg(fit_min)::integer - 2));

-- =========================================================
-- 出品者向けの需要マップ（GET /api/demand/map。api-design.md 4.7 追記 2026-11-01）
-- 行 ＝ 子カテゴリ、列 ＝ 色（colors の 17 色）か身長（〜155・160・165・170・175・180〜）。
-- マスの「探している人」は、出品フォームの「この条件を探している人」（CountSeekersForCondition）と同じ当てはめ方：
--   カテゴリ：同じ子カテゴリか、その親カテゴリで探した人
--   色　　　：色を指定していない人、または選んだ色の中にその列の色がある人
--   身長　　：身長がない人、または身長のまとまりがその列（155 以下は「〜155」、180 以上は「180〜」）の人
--   対象　　：gender_target = 'unisex' なら全員。メンズ・レディースなら 指定なし・男女兼用・同じ対象
--   見ただけ（view）・自分（exclude_user_id）の行動は数えない。過去 30 日。
-- 正確な人数を返すので、外に出す前に demand.toDemandMap で 3 人未満を「少数」にする。
-- インデックス：search_events_created_idx (created_at)、items_listed_filter_idx（status = 'listed' の部分インデックス）。
-- =========================================================

-- name: DemandMapPeople :many
-- マスごとの探している人（と予算を入れていた人・予算の中心）、行（カテゴリ）全体の探している人。
-- 1 行 ＝ 1 マス（人がいるマスだけ）。行全体の人数 row_people は同じ人を 1 人と数える（マスの合計ではない）。
WITH cols AS (
    SELECT c.code AS col, c.name_ja AS col_label, c.hex AS col_hex, c.sort_order::integer AS col_order,
           NULL::integer AS bucket
    FROM colors c
    WHERE sqlc.arg(dim)::text = 'color'
    UNION ALL
    SELECT b::text,
           CASE b WHEN 155 THEN '〜155cm' WHEN 180 THEN '180cm〜' ELSE b::text || 'cm' END,
           '', b, b
    FROM generate_series(155, 180, 5) AS b
    WHERE sqlc.arg(dim)::text = 'height'
),
ev AS (
    SELECT
        e.user_id, e.category_code, e.color_codes, e.height_bucket,
        CASE WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL
             THEN (e.price_min + e.price_max) / 2.0
             ELSE COALESCE(e.price_max, e.price_min) END AS budget
    FROM search_events e
    WHERE e.created_at >= now() - interval '30 days'
      AND e.event_type <> 'view' -- 見ただけの人は「探している人」に数えない
      AND e.category_code IS NOT NULL
      AND e.user_id <> sqlc.arg(exclude_user_id)::uuid
      AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR sqlc.arg(gender_target)::text = 'unisex'
           OR e.gender_target = sqlc.arg(gender_target)::text)
),
per_user AS (
    -- 1 人 1 マス 1 行。予算は 1 人ごとの平均（CountSeekersForCondition と同じ）
    SELECT cat.code AS category_code, k.col, ev.user_id, avg(ev.budget) AS budget
    FROM ev
    JOIN categories cat
      ON cat.parent_code IS NOT NULL
     AND (cat.code = ev.category_code OR cat.parent_code = ev.category_code)
    JOIN cols k
      ON (k.bucket IS NULL AND (cardinality(ev.color_codes) = 0 OR k.col = ANY (ev.color_codes)))
      OR (k.bucket IS NOT NULL AND (ev.height_bucket IS NULL OR LEAST(GREATEST(ev.height_bucket, 155), 180) = k.bucket))
    GROUP BY cat.code, k.col, ev.user_id
),
cells AS (
    SELECT
        p.category_code, p.col,
        count(*)::integer AS people,
        count(p.budget)::integer AS budget_people,
        COALESCE(round(percentile_cont(0.5) WITHIN GROUP (ORDER BY p.budget)::numeric), 0)::integer AS budget_median
    FROM per_user p
    GROUP BY p.category_code, p.col
),
totals AS (
    SELECT p.category_code, count(DISTINCT p.user_id)::integer AS row_people
    FROM per_user p
    GROUP BY p.category_code
)
SELECT
    c.category_code,
    cat.name_ja      AS category_name,
    t.row_people,
    c.col,
    k.col_label,
    k.col_hex,
    k.col_order,
    c.people,
    c.budget_people,
    c.budget_median
FROM cells c
JOIN totals t     ON t.category_code = c.category_code
JOIN categories cat ON cat.code = c.category_code
JOIN cols k       ON k.col = c.col
ORDER BY t.row_people DESC, cat.sort_order, k.col_order;

-- name: DemandMapSupply :many
-- マスごとの、いま出品中の商品の数（品薄の判定に使う）。当てはめ方は「探している人」と向きを逆にしたもの：
--   色　：商品の色がその列の色
--   身長：合う身長の幅がない商品、または幅 ±2cm がその列に届く商品（〜155 は下に、180〜 は上に開いている）
--   対象：gender_target = 'unisex' なら全部。メンズ・レディースなら 男女兼用・同じ対象
-- 自分の出品は数えない。items は item の表なので、読み取り専用の JOIN の例外（architecture.md）。
WITH cols AS (
    SELECT c.code AS col, NULL::integer AS bucket
    FROM colors c
    WHERE sqlc.arg(dim)::text = 'color'
    UNION ALL
    SELECT b::text, b
    FROM generate_series(155, 180, 5) AS b
    WHERE sqlc.arg(dim)::text = 'height'
)
SELECT i.category_code, k.col, count(*)::integer AS listed
FROM items i
JOIN cols k
  ON (k.bucket IS NULL AND i.color_code = k.col)
  OR (k.bucket IS NOT NULL AND (i.fit_height_min IS NULL
      OR ((k.bucket = 155 OR i.fit_height_max + 2 >= k.bucket)
          AND (k.bucket = 180 OR i.fit_height_min - 2 <= k.bucket))))
WHERE i.status = 'listed'
  AND i.hidden_at IS NULL
  AND i.seller_id <> sqlc.arg(exclude_user_id)::uuid
  AND (i.gender_target = 'unisex' OR sqlc.arg(gender_target)::text = 'unisex'
       OR i.gender_target = sqlc.arg(gender_target)::text)
GROUP BY i.category_code, k.col;

-- name: CountSeekersForOwnedItems :many
-- 自分が持っている（このアプリで買った）服ごとの「探している人」。CountSeekersForItems と同じ数え方で、
-- 数えないのは出品者ではなく持ち主（owner_id）本人（マイページの「買った服」・売りどきアラート。2026-11-01）。
SELECT
    i.id AS item_id,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '30 days'
       AND e.event_type <> 'view'
       AND e.category_code IN (i.category_code, c.parent_code)
       AND e.user_id <> sqlc.arg(owner_id)::uuid
       AND (i.color_code IS NULL OR cardinality(e.color_codes) = 0 OR i.color_code = ANY (e.color_codes))
       AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR i.gender_target = 'unisex'
            OR e.gender_target = i.gender_target)
       AND (e.height_bucket IS NULL OR i.fit_height_min IS NULL
            OR e.height_bucket BETWEEN i.fit_height_min - 2 AND i.fit_height_max + 2)
    )::integer AS people
FROM items i
JOIN categories c ON c.code = i.category_code
WHERE i.id = ANY (sqlc.arg(item_ids)::uuid[]);

-- =========================================================
-- 売りどきアラート（refresh-demand のジョブの中。api-design.md 4.15。2026-11-01）
-- このアプリで買って取引が完了した服ごとに、いまの「探している人」（過去 30 日）と、7 日前の時点の「探している人」
-- （7〜37 日前の 30 日間）を、CountSeekersForOwnedItems と同じ当てはめ方で数える（持ち主本人は数えない）。
-- 集計回（demand_snapshots）はジャンルごとの行で、1 着に当てはまる行を足すと同じ人を何度も数えてしまうため、
-- 90 日残している生のログ（search_events）を 7 日ずらして数える。決めるのは Go（demand.sellTimingRise）。
-- 候補から外す：お知らせをオフにした人、その服をもう再出品して出品中・売り切れの人、14 日以内にその服で知らせた服、
--               今日（日本時間）すでに売りどきアラートを受け取った人（1 人 1 日 1 件）。
-- transactions・items・users・notifications は読み取り専用の JOIN の例外。
-- =========================================================

-- name: ListSellTimingCandidates :many
SELECT
    o.buyer_id, o.item_id, o.title,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '30 days'
       AND e.event_type <> 'view'
       AND e.category_code IN (o.category_code, o.parent_code)
       AND e.user_id <> o.buyer_id
       AND (o.color_code IS NULL OR cardinality(e.color_codes) = 0 OR o.color_code = ANY (e.color_codes))
       AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR o.gender_target = 'unisex'
            OR e.gender_target = o.gender_target)
       AND (e.height_bucket IS NULL OR o.fit_height_min IS NULL
            OR e.height_bucket BETWEEN o.fit_height_min - 2 AND o.fit_height_max + 2)
    )::integer AS people_now,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '37 days'
       AND e.created_at < now() - interval '7 days'
       AND e.event_type <> 'view'
       AND e.category_code IN (o.category_code, o.parent_code)
       AND e.user_id <> o.buyer_id
       AND (o.color_code IS NULL OR cardinality(e.color_codes) = 0 OR o.color_code = ANY (e.color_codes))
       AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR o.gender_target = 'unisex'
            OR e.gender_target = o.gender_target)
       AND (e.height_bucket IS NULL OR o.fit_height_min IS NULL
            OR e.height_bucket BETWEEN o.fit_height_min - 2 AND o.fit_height_max + 2)
    )::integer AS people_before
FROM (
    SELECT t.buyer_id, i.id AS item_id, i.title, i.category_code, c.parent_code, i.color_code, i.gender_target,
           i.fit_height_min, i.fit_height_max, t.completed_at
    FROM transactions t
    JOIN items i ON i.id = t.item_id
    JOIN categories c ON c.code = i.category_code
    JOIN users u ON u.id = t.buyer_id
    WHERE t.status = 'completed'
      AND u.notification_frequency <> 'off'
      AND NOT EXISTS (SELECT 1 FROM items r
                      WHERE r.relisted_from_item_id = i.id AND r.seller_id = t.buyer_id
                        AND r.status IN ('listed', 'sold') AND r.hidden_at IS NULL)
      -- 1 人 1 日 1 件は、売りどき・見張り・値下げ提案の 3 種類をまとめて数える（020）。14 日に 1 回は売りどき自身の通知だけを見る
      AND NOT EXISTS (SELECT 1 FROM notifications n
                      WHERE n.user_id = t.buyer_id
                        AND ((n.type IN ('sell_timing', 'closet_watch', 'price_hint') AND n.created_at >= sqlc.arg(day_start)::timestamptz)
                             OR (n.type = 'sell_timing' AND n.payload->>'itemId' = i.id::text AND n.created_at >= now() - interval '14 days')))
    ORDER BY t.completed_at DESC
    LIMIT sqlc.arg(row_limit)
) o;

-- =========================================================
-- さがすの検索候補（GET /api/search/suggest。2026-11-05）
-- 候補の材料は 60 秒に 1 回だけ読んで demand usecase のメモリに置き、入力のたびの絞り込みは Go で行う。
-- 新しいインデックスは作らない（search_events_created_idx (created_at) で過去 30 日を読む）。
-- =========================================================

-- name: ListSuggestQueries :many
-- 過去 30 日に、3 人以上の別々の人が入力した検索ワード（空白・大文字小文字をそろえて数える）。
-- 3 人未満のワードは、誰かの私的な検索が漏れないよう、ここ（SQL）の時点で捨てる（HAVING）。
-- 検索ログに残るのは「見ただけ以外の検索」。人数は同じ人を 1 人と数える（CountSeekersForItems と同じ）。
SELECT
    min(btrim(e.raw_keyword))::text AS keyword,
    count(DISTINCT e.user_id)::integer AS people
FROM search_events e
WHERE e.created_at >= now() - interval '30 days'
  AND e.event_type <> 'view'
  AND e.raw_keyword IS NOT NULL
  AND char_length(btrim(e.raw_keyword)) BETWEEN 1 AND 30
GROUP BY lower(regexp_replace(btrim(e.raw_keyword), '\s+', ' ', 'g'))
HAVING count(DISTINCT e.user_id) >= 3
ORDER BY people DESC, keyword
LIMIT 300;

-- name: ListSuggestBrands :many
-- 出品中の商品のブランド名と、その商品数（人数ではなく商品の数。item の表を読むだけ）。
SELECT btrim(i.brand)::text AS brand, count(*)::integer AS item_count
FROM items i
WHERE i.status = 'listed' AND i.hidden_at IS NULL AND i.brand IS NOT NULL AND btrim(i.brand) <> ''
GROUP BY btrim(i.brand)
ORDER BY item_count DESC, brand
LIMIT 300;

-- name: ListSuggestCategories :many
-- カテゴリ名と、出品中の商品数（親カテゴリは子の分も含める）。
SELECT
    c.code,
    c.name_ja,
    (SELECT count(*) FROM items i
     JOIN categories ic ON ic.code = i.category_code
     WHERE i.status = 'listed' AND i.hidden_at IS NULL
       AND (i.category_code = c.code OR ic.parent_code = c.code))::integer AS item_count
FROM categories c
ORDER BY c.sort_order;

-- =========================================================
-- 需要インデックス（GET /api/demand/index。2026-11-07）
-- 「いま探している人」の全体の数。新しいインデックスは作らない（search_events_created_idx (created_at) で過去 14 日を読む）。
-- 数え方は「探している人」と同じ（見ただけの view は数えない・同じ人は 1 人）。
-- 需要ログの共有をやめた人（demand_opt_out）の行動はそもそも search_events に残らない。
-- =========================================================

-- name: CountDemandIndexPeople :one
-- 直近 7 日と、その前の 7 日に、需要ログを 1 回以上残した人の数（それぞれ別々の人を 1 人と数える）。
SELECT
    (count(DISTINCT e.user_id) FILTER (WHERE e.created_at >= now() - interval '7 days'))::integer AS people,
    (count(DISTINCT e.user_id) FILTER (WHERE e.created_at < now() - interval '7 days'))::integer AS prev_people
FROM search_events e
WHERE e.created_at >= now() - interval '14 days'
  AND e.event_type <> 'view';

-- name: ListDemandIndexDaily :many
-- 直近 14 日（日本時間の日付）の、日ごとに需要ログを残した人の数。ログのない日も 0 で返す。
SELECT
    d.day::date AS day,
    count(DISTINCT e.user_id)::integer AS people
FROM generate_series(
        (now() AT TIME ZONE 'Asia/Tokyo')::date - 13,
        (now() AT TIME ZONE 'Asia/Tokyo')::date,
        interval '1 day') AS d(day)
LEFT JOIN search_events e
       ON (e.created_at AT TIME ZONE 'Asia/Tokyo')::date = d.day::date
      AND e.created_at >= now() - interval '15 days'
      AND e.event_type <> 'view'
GROUP BY d.day
ORDER BY d.day;

-- =========================================================
-- 見張り（「売りどきが来たら知らせて」。2026-11-08）と、値下げ提案（需要はあるのに売れていない出品へ）
-- closet_watches・price_hint_dismissals の持ち主は demand。items・item_media・categories・colors・users・notifications は
-- ほかのモジュールの表なので、読み取り専用の JOIN の例外（architecture.md）。
-- 数え方は CountSeekersForItems / CountSeekersForCondition と同じ（見ただけは数えない・本人の行動は数えない・過去 30 日）。
-- =========================================================

-- name: GetOwnedUploadedPhoto :one
-- 見張りに使う写真は「自分の・アップロード済みの・写真」だけ（商品に紐づく前の pending でも、紐づいたあとでもよい）。
SELECT id FROM item_media
WHERE id = sqlc.arg(id) AND owner_id = sqlc.arg(owner_id) AND media_type = 'photo' AND upload_status = 'uploaded';

-- name: UpsertClosetWatch :one
-- 見張りを 1 件入れる。1 人 max_watches 件まで（超えるときは 0 行 → usecase が 409 にする）。
-- 同じ写真（media_id）でもう一度保存したら、条件だけ新しくする（画面で条件を直して保存し直したとき）。
INSERT INTO closet_watches (user_id, category_code, color_code, gender_target, fit_height_min, fit_height_max, media_id, title, people_at_save)
SELECT sqlc.arg(user_id)::uuid, sqlc.arg(category_code)::text, sqlc.narg(color_code)::text, sqlc.arg(gender_target)::text,
       sqlc.narg(fit_height_min)::smallint, sqlc.narg(fit_height_max)::smallint, sqlc.narg(media_id)::uuid, sqlc.narg(title)::text,
       sqlc.arg(people_at_save)::integer
WHERE (SELECT count(*) FROM closet_watches w WHERE w.user_id = sqlc.arg(user_id)::uuid) < sqlc.arg(max_watches)::integer
   OR EXISTS (SELECT 1 FROM closet_watches w WHERE w.user_id = sqlc.arg(user_id)::uuid AND w.media_id = sqlc.narg(media_id)::uuid)
ON CONFLICT (user_id, media_id) WHERE media_id IS NOT NULL DO UPDATE
SET category_code = EXCLUDED.category_code, color_code = EXCLUDED.color_code, gender_target = EXCLUDED.gender_target,
    fit_height_min = EXCLUDED.fit_height_min, fit_height_max = EXCLUDED.fit_height_max,
    title = COALESCE(EXCLUDED.title, closet_watches.title), people_at_save = EXCLUDED.people_at_save,
    last_alerted_at = NULL
RETURNING id;

-- name: ListClosetWatches :many
-- 自分の見張り（新しい順）。写真は media の保存先（URL は usecase が作る）。
SELECT w.id, w.title, w.category_code, c.name_ja AS category_name, w.color_code, col.name_ja AS color_name,
       w.gender_target, w.fit_height_min, w.fit_height_max, w.media_id, m.storage_path,
       w.people_at_save, w.created_at
FROM closet_watches w
JOIN categories c ON c.code = w.category_code
LEFT JOIN colors col ON col.code = w.color_code
LEFT JOIN item_media m ON m.id = w.media_id
WHERE w.user_id = sqlc.arg(user_id)
ORDER BY w.created_at DESC, w.id
LIMIT sqlc.arg(row_limit);

-- name: GetClosetWatch :one
SELECT w.id, w.title, w.category_code, c.name_ja AS category_name, w.color_code, col.name_ja AS color_name,
       w.gender_target, w.fit_height_min, w.fit_height_max, w.media_id, m.storage_path,
       w.people_at_save, w.created_at
FROM closet_watches w
JOIN categories c ON c.code = w.category_code
LEFT JOIN colors col ON col.code = w.color_code
LEFT JOIN item_media m ON m.id = w.media_id
WHERE w.id = sqlc.arg(id) AND w.user_id = sqlc.arg(user_id);

-- name: DeleteClosetWatch :execrows
DELETE FROM closet_watches WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: ListWatchSeekerCounts :many
-- 見張りごとの「探している人」。いま（過去 30 日）と 7 日前（その日から遡った 30 日間）。見張りの持ち主は数えない。
-- 色・対象・身長の当てはめは CountSeekersForCondition（出品フォーム・需要チェックの数え方）と同じ。
SELECT
    w.id AS watch_id,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '30 days'
       AND e.event_type <> 'view'
       AND e.category_code IN (w.category_code, c.parent_code)
       AND e.user_id <> w.user_id
       AND (w.color_code IS NULL OR cardinality(e.color_codes) = 0 OR w.color_code = ANY (e.color_codes))
       AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR w.gender_target = 'unisex'
            OR e.gender_target = w.gender_target)
       AND (e.height_bucket IS NULL OR w.fit_height_min IS NULL
            OR e.height_bucket BETWEEN w.fit_height_min - 2 AND w.fit_height_max + 2)
    )::integer AS people_now,
    (SELECT count(DISTINCT e.user_id)
     FROM search_events e
     WHERE e.created_at >= now() - interval '37 days'
       AND e.created_at < now() - interval '7 days'
       AND e.event_type <> 'view'
       AND e.category_code IN (w.category_code, c.parent_code)
       AND e.user_id <> w.user_id
       AND (w.color_code IS NULL OR cardinality(e.color_codes) = 0 OR w.color_code = ANY (e.color_codes))
       AND (e.gender_target IS NULL OR e.gender_target = 'unisex' OR w.gender_target = 'unisex'
            OR e.gender_target = w.gender_target)
       AND (e.height_bucket IS NULL OR w.fit_height_min IS NULL
            OR e.height_bucket BETWEEN w.fit_height_min - 2 AND w.fit_height_max + 2)
    )::integer AS people_before
FROM closet_watches w
JOIN categories c ON c.code = w.category_code
WHERE w.id = ANY (sqlc.arg(watch_ids)::uuid[]);

-- name: ListWatchAlertCandidates :many
-- 15 分ごとのジョブが見る見張り（人数の増えは ListWatchSeekerCounts で別に数える）。
-- お知らせをオフにした人・14 日以内に知らせた見張り・きょう（日本時間）すでに売りどき / 見張り / 値下げ提案が届いた人は除く。
-- 知らせた時刻の古い（まだ知らせていない）見張りから、row_limit 件まで。
SELECT w.id, w.user_id, w.category_code, c.name_ja AS category_name, w.color_code, col.name_ja AS color_name
FROM closet_watches w
JOIN users u ON u.id = w.user_id
JOIN categories c ON c.code = w.category_code
LEFT JOIN colors col ON col.code = w.color_code
WHERE u.notification_frequency <> 'off'
  AND (w.last_alerted_at IS NULL OR w.last_alerted_at < now() - interval '14 days')
  AND NOT EXISTS (SELECT 1 FROM notifications n
                  WHERE n.user_id = w.user_id AND n.type IN ('sell_timing', 'closet_watch', 'price_hint')
                    AND n.created_at >= sqlc.arg(day_start)::timestamptz)
ORDER BY w.last_alerted_at NULLS FIRST, w.created_at
LIMIT sqlc.arg(row_limit);

-- name: MarkWatchesAlerted :exec
UPDATE closet_watches SET last_alerted_at = now() WHERE id = ANY (sqlc.arg(watch_ids)::uuid[]);

-- name: ListPriceHintCandidates :many
-- 値下げ提案の候補（出品中・出品して 5 日以上・価格あり）。「探している人が 3 人以上」などは Go で決める。
-- 除くもの：お知らせをオフにした出品者、14 日以内に「このままにする」を押した商品、14 日以内に同じ商品へ値下げ提案を送った商品、
-- きょう（日本時間）すでに売りどき / 見張り / 値下げ提案が届いた出品者。
-- 1 回に row_limit 件まで。毎日ちがう順（md5）で選ぶので、候補が多くても同じ商品ばかりにならない。
SELECT i.id, i.seller_id, i.title, i.price, i.price_negotiation_min,
       i.category_code, c.name_ja AS category_name, i.color_code, i.gender_target, i.fit_height_min, i.fit_height_max
FROM items i
JOIN categories c ON c.code = i.category_code
JOIN users u ON u.id = i.seller_id
WHERE i.status = 'listed' AND i.hidden_at IS NULL AND i.price IS NOT NULL
  AND i.listed_at <= now() - interval '5 days'
  AND u.notification_frequency <> 'off'
  AND NOT EXISTS (SELECT 1 FROM price_hint_dismissals d
                  WHERE d.item_id = i.id AND d.dismissed_at >= now() - interval '14 days')
  AND NOT EXISTS (SELECT 1 FROM notifications n
                  WHERE n.user_id = i.seller_id AND n.type = 'price_hint'
                    AND n.payload->>'itemId' = i.id::text AND n.created_at >= now() - interval '14 days')
  AND NOT EXISTS (SELECT 1 FROM notifications n
                  WHERE n.user_id = i.seller_id AND n.type IN ('sell_timing', 'closet_watch', 'price_hint')
                    AND n.created_at >= sqlc.arg(day_start)::timestamptz)
ORDER BY md5(i.id::text || sqlc.arg(day_key)::text)
LIMIT sqlc.arg(row_limit);

-- name: GetOwnPriceHintItem :one
-- 出品者本人が商品ページを開いたとき、カードを出せる商品か（出品中・5 日以上・14 日以内に「このままにする」を押していない）。
-- 値下げ提案の通知の頻度（14 日 1 回・1 日 1 件）はここでは見ない（カードは通知がなくても出す）。
SELECT i.id, i.seller_id, i.title, i.price, i.price_negotiation_min,
       i.category_code, c.name_ja AS category_name, i.color_code, i.gender_target, i.fit_height_min, i.fit_height_max
FROM items i
JOIN categories c ON c.code = i.category_code
WHERE i.id = sqlc.arg(item_id) AND i.seller_id = sqlc.arg(seller_id)
  AND i.status = 'listed' AND i.hidden_at IS NULL AND i.price IS NOT NULL
  AND i.listed_at <= now() - interval '5 days'
  AND NOT EXISTS (SELECT 1 FROM price_hint_dismissals d
                  WHERE d.item_id = i.id AND d.dismissed_at >= now() - interval '14 days');

-- name: DismissPriceHint :execrows
-- 「このままにする」：自分の商品だけ。14 日は提案を出さない・知らせない。
INSERT INTO price_hint_dismissals (item_id)
SELECT i.id FROM items i WHERE i.id = sqlc.arg(item_id) AND i.seller_id = sqlc.arg(seller_id)
ON CONFLICT (item_id) DO UPDATE SET dismissed_at = now();

-- name: ListItemGenreWeekCounts :many
-- 商品の条件（カテゴリ・色・身長のまとまり・対象）にぴったり合うジャンル（ランキングの 1 行）の、
-- いまの集計回と 7 日前ごろの集計回の人数。ホット・ホームのランキングと「1 週間前」の数字をそろえるため、
-- 出品の分析画面もここから同じ数字をもらう（正確な人数。外に出す前に 3 人未満を「少数」にするのは呼び出し側）。
-- いまの回にその行がない商品は返さない（呼び出し側が、その場の数え方にもどす）。前の回にその行がなければ 0 人。
SELECT
    i.id AS item_id,
    cur.people_count AS people_now,
    COALESCE(prev.people_count, 0)::integer AS people_before
FROM items i
JOIN demand_snapshots cur
  ON cur.snapshot_at = sqlc.arg(latest_at)::timestamptz
 AND cur.category_code = i.category_code
 AND cur.color_code    IS NOT DISTINCT FROM i.color_code
 AND cur.gender_target IS NOT DISTINCT FROM i.gender_target
 AND cur.height_bucket IS NOT DISTINCT FROM
     CASE WHEN i.fit_height_min IS NULL THEN NULL
          ELSE height_bucket(((i.fit_height_min + i.fit_height_max) / 2)::integer) END
LEFT JOIN demand_snapshots prev
  ON prev.snapshot_at = sqlc.arg(base_at)::timestamptz
 AND prev.category_code = cur.category_code
 AND prev.color_code    IS NOT DISTINCT FROM cur.color_code
 AND prev.height_bucket IS NOT DISTINCT FROM cur.height_bucket
 AND prev.gender_target IS NOT DISTINCT FROM cur.gender_target
WHERE i.id = ANY (sqlc.arg(item_ids)::uuid[]);

-- name: ItemSellerID :one
-- 商品の出品者。商品ごとの「探している人」（CountSeekersForItems）は出品者の行動だけを数えないので、
-- 商品詳細の価格の目安（price-insight の itemId）も、見ている人ではなく出品者を外して数えて、同じ人数にする。
-- items は別のモジュールの表なので、読み取り専用の JOIN の例外（architecture.md）。
SELECT seller_id FROM items WHERE id = sqlc.arg(item_id);
