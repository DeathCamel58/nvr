-- Откат pgvector-колонки.
--
-- Само расширение не удаляем: его могли начать использовать другие
-- установки в этой же базе, а DROP EXTENSION снёс бы и их данные.
DROP INDEX IF EXISTS idx_event_embeddings_vec_hnsw;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_type WHERE typname = 'vector') THEN
        EXECUTE 'ALTER TABLE event_embeddings DROP COLUMN IF EXISTS vec';
    END IF;
END $$;
