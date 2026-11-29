-- Откат смысловых полей сохранённого поиска.
ALTER TABLE saved_searches
    DROP COLUMN IF EXISTS semantic,
    DROP COLUMN IF EXISTS min_score;
