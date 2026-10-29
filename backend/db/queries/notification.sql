-- notification モジュールの SQL（通知）。いまは「入れる」と「まとめて既読にする」だけ（一覧・既読の API はまだ）。

-- name: CreateNotification :exec
-- 通知を 1 件入れる。同じ (user_id, type, dedupe_key) がすでにあれば何もしない（同じ通知を 2 回送らない）。
INSERT INTO notifications (user_id, type, title, body, link_path, payload, dedupe_key)
VALUES (sqlc.arg(user_id), sqlc.arg(type), sqlc.arg(title), sqlc.arg(body), sqlc.narg(link_path),
        sqlc.arg(payload), sqlc.narg(dedupe_key))
ON CONFLICT (user_id, type, dedupe_key) DO NOTHING;

-- name: MarkReadByLink :exec
-- user_id の、種類が type で link_path が同じ未読の通知を既読にする（例：DM のスレッドを開いたら、そのスレッドの DM 通知を既読に）。
UPDATE notifications
SET read_at = now()
WHERE user_id = sqlc.arg(user_id) AND type = sqlc.arg(type) AND link_path = sqlc.arg(link_path) AND read_at IS NULL;
