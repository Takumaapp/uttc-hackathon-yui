-- 013_reference_price.up.sql
-- 新品参考価格（requirements.md「新品参考価格の決定事項」、api-design.md 4.16、db-design.md 1.3）。
--
-- 1. items に参考価格の 3 列を足す。値は出品のときに「新品の参考価格を調べる」（POST /api/ai/reference-price、
--    Gemini ＋ Google 検索）で得た目安で、出品者が出品と一緒に保存する。調べられなかった・自信がないときは全部 NULL。
--    価格・出典・調べた時刻は「3 つともある」か「3 つともない」（出典の題名だけは空のこともあるので、価格と時刻で組にする）。
-- 2. ai_jobs.job_type に reference_price を足す。呼んだ記録を残し、1 人・全員の回数もこの行で数える。
--    出品の保存では、この ai_jobs の ID（referencePriceJobId）から値を読む（画面から送られた値をそのまま信じない）。

BEGIN;

ALTER TABLE items
    ADD COLUMN reference_price        integer     CHECK (reference_price BETWEEN 500 AND 2000000),
    ADD COLUMN reference_price_source text        CHECK (char_length(reference_price_source) <= 200),
    ADD COLUMN reference_price_url    text        CHECK (char_length(reference_price_url) <= 2000),
    ADD COLUMN reference_price_at     timestamptz,
    ADD CONSTRAINT items_reference_price_pair CHECK ((reference_price IS NULL) = (reference_price_at IS NULL));

ALTER TABLE ai_jobs DROP CONSTRAINT ai_jobs_job_type_check;
ALTER TABLE ai_jobs ADD CONSTRAINT ai_jobs_job_type_check CHECK (job_type IN (
    'listing_draft_photo', 'listing_draft_video', 'search_normalize', 'price_suggestion', 'dm_auto_answer',
    'official_info', 'comment_answer', 'comment_moderation', 'reference_price'));

COMMIT;
