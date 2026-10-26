-- 001_init.down.sql
-- 001_init.up.sql で作ったものを、作ったのと逆の順番で消す。

BEGIN;

DROP TABLE IF EXISTS dm_messages;
DROP TABLE IF EXISTS dm_threads;
DROP TABLE IF EXISTS reviews;
DROP TABLE IF EXISTS transactions;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS demand_snapshots;
DROP VIEW  IF EXISTS demand_material_breakdown_live;
DROP VIEW  IF EXISTS demand_scores_live;
DROP TABLE IF EXISTS search_keyword_normalizations;
DROP TABLE IF EXISTS search_events;
DROP TABLE IF EXISTS demand_event_weights;
DROP TABLE IF EXISTS saved_searches;
DROP TABLE IF EXISTS likes;
DROP TABLE IF EXISTS item_media;
DROP TABLE IF EXISTS items;
DROP TABLE IF EXISTS ai_jobs;
DROP TABLE IF EXISTS materials;
DROP TABLE IF EXISTS colors;
DROP TABLE IF EXISTS categories;
DROP TABLE IF EXISTS users;

DROP FUNCTION IF EXISTS height_bucket(integer);
DROP FUNCTION IF EXISTS set_updated_at();

DROP EXTENSION IF EXISTS pg_trgm;

COMMIT;
