-- 010_item_comments.up.sql
-- 公開の「質問・コメント」（requirements.md「試作レビューからの追加」・api-design.md 4.13）で足すもの。
--
-- 1. item_comments：商品ページと動画フィードに出る公開のコメント。返信は 1 段だけ（parent_id は親のコメント。
--    親の親は作らない）。AI の回答は author_kind = 'ai'・author_id = NULL の返信として入れる。
--    消したコメントは行を残して deleted_at を入れる（返信が残っていれば「削除されたコメント」と出すため）。
-- 2. item_comment_reports：通報（1 人 1 コメント 1 回）。運営の画面はまだない。
--    item_comment_likes：コメントへのいいね（1 人 1 コメント 1 回。自分のコメント・AI の回答・消したコメントには付けられない：
--    usecase で守る）。需要ログ（search_events）には書かない（コメントへの共感で、商品を探した合図ではないため）。
-- 3. ai_jobs.job_type に comment_answer（買い手の質問のチェック ＋ AI の回答を 1 回で）と
--    comment_moderation（出品者・返信のチェックだけ）を足す。
-- 4. notifications.type に item_comment（出品者へ：新しい質問）と comment_reply（質問した人へ：出品者が返信）を足す。
-- 5. 需要の行動に comment（商品への公開の質問、重み 2 ＝ いいねと同じ）を足す。
--    search_events.event_type は demand_event_weights への外部キーなので、行を足すだけで記録できる（004 と同じ）。

BEGIN;

CREATE TABLE item_comments (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id     uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    parent_id   uuid        REFERENCES item_comments (id) ON DELETE CASCADE,
    author_kind text        NOT NULL DEFAULT 'user' CHECK (author_kind IN ('user', 'ai')),
    author_id   uuid        REFERENCES users (id) ON DELETE CASCADE,
    body        text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 300),
    ai_job_id   uuid        REFERENCES ai_jobs (id) ON DELETE SET NULL,
    deleted_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    -- 人が書いたものには書いた人がいる。AI の回答には人がいない・いつも返信
    CONSTRAINT item_comments_author_pair CHECK (
        (author_kind = 'user' AND author_id IS NOT NULL)
        OR (author_kind = 'ai' AND author_id IS NULL AND parent_id IS NOT NULL))
);

-- 商品ごとの一覧（新しい順・keyset）と、親ごとの返信
CREATE INDEX item_comments_item_top_idx ON item_comments (item_id, created_at DESC, id DESC) WHERE parent_id IS NULL;
CREATE INDEX item_comments_parent_idx   ON item_comments (parent_id, created_at) WHERE parent_id IS NOT NULL;
-- 1 人 1 時間の投稿の回数（使いすぎ防止）
CREATE INDEX item_comments_author_created_idx ON item_comments (author_id, created_at DESC) WHERE author_id IS NOT NULL;

CREATE TABLE item_comment_reports (
    comment_id  uuid        NOT NULL REFERENCES item_comments (id) ON DELETE CASCADE,
    reporter_id uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    reason      text        CHECK (char_length(reason) <= 200),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, reporter_id)
);

CREATE TABLE item_comment_likes (
    comment_id uuid        NOT NULL REFERENCES item_comments (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, user_id)
);

ALTER TABLE ai_jobs DROP CONSTRAINT ai_jobs_job_type_check;
ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_job_type_check CHECK (job_type IN (
    'listing_draft_photo', 'listing_draft_video', 'search_normalize', 'price_suggestion', 'dm_auto_answer',
    'official_info', 'comment_answer', 'comment_moderation'));

ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation',
    'item_comment', 'comment_reply'));

INSERT INTO demand_event_weights (event_type, weight, description_ja) VALUES
    ('comment', 2, '商品への公開の質問')
ON CONFLICT (event_type) DO NOTHING;

COMMIT;
