-- name: GetUserByFirebaseUID :one
-- ログイン中の本人を探す（ほぼ全部の「自分」の API で使う）。なければ行なし（pgx.ErrNoRows）。
-- 4 つの SQL とも列は users の全部（*）にして、sqlc が同じ Go の型（userdb.User）を使うようにしている。
SELECT *
FROM users
WHERE firebase_uid = $1;

-- name: CreateUser :one
-- 初回登録（POST /api/auth/register）。同じ uid の行がすでにあれば何もせず、行なし（pgx.ErrNoRows）を返す。
-- 「探してからなければ作る」だと、同時に 2 回呼ばれたときに片方が UNIQUE 違反で失敗するので、
-- ON CONFLICT で 1 本の SQL にしている。
INSERT INTO users (firebase_uid, display_name)
VALUES ($1, $2)
ON CONFLICT (firebase_uid) DO NOTHING
RETURNING *;

-- name: UpdateUserProfile :one
-- プロフィールを直す（PATCH /api/users/me）。NULL の項目は「送られていない＝変えない」。
-- mark_onboarded が true なら、まだ入っていない onboarded_at に今の時刻を入れる（判断は user usecase）。
UPDATE users
SET display_name = COALESCE(sqlc.narg(display_name), display_name),
    bio          = COALESCE(sqlc.narg(bio), bio),
    height_cm    = COALESCE(sqlc.narg(height_cm), height_cm),
    gender       = COALESCE(sqlc.narg(gender), gender),
    -- 都道府県だけは空文字 '' で「未設定に戻す」（NULL は「変えない」）
    prefecture   = CASE WHEN sqlc.narg(prefecture)::text IS NULL THEN prefecture
                        WHEN sqlc.narg(prefecture)::text = '' THEN NULL
                        ELSE sqlc.narg(prefecture)::text END,
    onboarded_at = CASE
                       WHEN sqlc.arg(mark_onboarded)::boolean AND onboarded_at IS NULL THEN now()
                       ELSE onboarded_at
                   END
WHERE firebase_uid = sqlc.arg(firebase_uid)
RETURNING *;

-- name: UpdateUserSettings :one
-- 通知の頻度・需要に含めない設定を変える（PATCH /api/users/me/settings）。NULL の項目は変えない。
UPDATE users
SET notification_frequency = COALESCE(sqlc.narg(notification_frequency), notification_frequency),
    demand_opt_out         = COALESCE(sqlc.narg(demand_opt_out), demand_opt_out)
WHERE firebase_uid = sqlc.arg(firebase_uid)
RETURNING *;

-- name: GetUserByID :one
-- ほかのモジュール（demand・item）が、需要の記録・おすすめ順のために本人の身長・性別・オプトアウトを読む。
SELECT *
FROM users
WHERE id = $1;
