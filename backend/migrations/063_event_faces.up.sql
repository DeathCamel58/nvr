-- Эмбеддинги лиц по событиям.
--
-- Зачем отдельная таблица. До сих пор эмбеддинг лица жил только внутри
-- события: детектор присылал его вместе с кадром, бэкенд сравнивал со
-- справочником и выбрасывал. Из-за этого нельзя было ни показать
-- «неопознанные» лица, ни назвать человека задним числом: без вектора
-- не с чем сравнивать.
--
-- Здесь вектор сохраняется при записи события, а для старых событий
-- досчитывается из снимка через детектор (тема NATS ai.face.embed) и
-- кэшируется здесь же.
CREATE TABLE IF NOT EXISTS event_faces (
    event_id  uuid PRIMARY KEY REFERENCES detection_events(id) ON DELETE CASCADE,
    camera_id uuid NOT NULL,
    timestamp timestamptz NOT NULL,
    -- Вектор ArcFace (512 чисел). Массив, а не pgvector: сравнение идёт
    -- в памяти, объём маленький, а расширение тогда не обязательно.
    embedding real[] NOT NULL
);

-- Свежие лица ищут чаще старых: «кто это был вчера».
CREATE INDEX IF NOT EXISTS idx_event_faces_time ON event_faces (timestamp DESC);
