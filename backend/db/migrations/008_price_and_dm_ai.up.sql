-- 008_price_and_dm_ai.up.sql
-- 価格提案と DM の AI 自動回答（段階 2）で足すもの。
--
-- 1. items.price_negotiation / price_negotiation_min：出品時の「値下げ交渉」の設定（インタビュー：
--    「値下げ不可と書いても値下げを頼まれる」）。'ok' = 受け付ける（min があれば「〇円まで」）、'none' = 受け付けない。
--    受け付けない商品への値下げのお願いは、DM で AI がていねいに断る。
-- 2. dm_messages.sender_kind / escalated_at：AI の自動回答（sender_kind = 'ai'）。sender_id には出品者を入れる
--    （出品者の代わりに説明文から答えたもの。出品者の未読には数えない：未読は「sender_id が自分以外」なので自然に外れる）。
--    escalated_at は、買い手が「出品者本人にも聞く」を押した時刻（AI のメッセージにだけ入る）。
-- 3. ai_jobs.job_type に price_suggestion（価格提案の説明文）と dm_auto_answer（DM の自動回答）を足す。
-- 4. notifications.type に price_drop（保存・いいねした商品の値下げ）と dm_escalation（本人にも聞く）を足す。

BEGIN;

ALTER TABLE items
    ADD COLUMN price_negotiation     text    NOT NULL DEFAULT 'ok' CHECK (price_negotiation IN ('none', 'ok')),
    ADD COLUMN price_negotiation_min integer CHECK (price_negotiation_min BETWEEN 300 AND 9999999),
    ADD CONSTRAINT items_negotiation_min_only_ok CHECK (price_negotiation = 'ok' OR price_negotiation_min IS NULL);

ALTER TABLE dm_messages
    ADD COLUMN sender_kind  text NOT NULL DEFAULT 'user' CHECK (sender_kind IN ('user', 'ai')),
    ADD COLUMN escalated_at timestamptz,
    ADD CONSTRAINT dm_messages_escalated_ai_only CHECK (escalated_at IS NULL OR sender_kind = 'ai');

ALTER TABLE ai_jobs DROP CONSTRAINT ai_jobs_job_type_check;
ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_job_type_check CHECK (job_type IN (
    'listing_draft_photo', 'listing_draft_video', 'search_normalize', 'price_suggestion', 'dm_auto_answer'));

-- 価格提案の説明文のキャッシュを探すため（同じ商品・同じ根拠なら 1 日 1 回だけ Gemini を呼ぶ）
CREATE INDEX ai_jobs_cache_key_idx ON ai_jobs ((input ->> 'cacheKey'), created_at DESC)
    WHERE job_type = 'price_suggestion';

ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN (
    'likely_item', 'standby_demand', 'saved_search_match',
    'transaction', 'dm_message', 'review', 'price_drop', 'dm_escalation'));

COMMIT;
