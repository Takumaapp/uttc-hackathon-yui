-- notification モジュールの SQL（通知）。いまは「入れる」だけ（一覧・既読の API はまだ）。

-- name: CreateNotification :exec
-- 通知を 1 件入れる。同じ (user_id, type, dedupe_key) がすでにあれば何もしない（同じ通知を 2 回送らない）。
INSERT INTO notifications (user_id, type, title, body, link_path, payload, dedupe_key)
VALUES (sqlc.arg(user_id), sqlc.arg(type), sqlc.arg(title), sqlc.arg(body), sqlc.narg(link_path),
        sqlc.arg(payload), sqlc.narg(dedupe_key))
ON CONFLICT (user_id, type, dedupe_key) DO NOTHING;
